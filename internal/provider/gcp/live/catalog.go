// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/provider"
)

type gcpCatalog struct {
	c *Cloud

	mu       sync.Mutex
	regions  []provider.Region
	zones    map[string][]provider.Zone
	machines map[string][]provider.MachineType
}

func newGCPCatalog(c *Cloud) *gcpCatalog {
	return &gcpCatalog{
		c:        c,
		zones:    map[string][]provider.Zone{},
		machines: map[string][]provider.MachineType{},
	}
}

func (cat *gcpCatalog) Regions(ctx context.Context) ([]provider.Region, error) {
	cat.mu.Lock()
	if len(cat.regions) > 0 {
		out := append([]provider.Region(nil), cat.regions...)
		cat.mu.Unlock()
		return out, nil
	}
	cat.mu.Unlock()

	var resp struct {
		Items []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"items"`
	}
	if err := cat.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/regions", cat.c.project), nil, &resp); err != nil {
		return nil, mapGCPError(err)
	}
	var out []provider.Region
	for _, r := range resp.Items {
		if r.Status != "" && r.Status != "UP" {
			continue
		}
		out = append(out, provider.Region{Name: r.Name, DisplayName: r.Name, HasZones: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	cat.mu.Lock()
	cat.regions = out
	cat.mu.Unlock()
	return out, nil
}

func (cat *gcpCatalog) Zones(ctx context.Context, region string) ([]provider.Zone, error) {
	if region == "" {
		region = cat.c.region
	}
	cat.mu.Lock()
	if zs, ok := cat.zones[region]; ok {
		out := append([]provider.Zone(nil), zs...)
		cat.mu.Unlock()
		return out, nil
	}
	cat.mu.Unlock()

	var resp struct {
		Items []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"items"`
	}
	filter := url.QueryEscape(fmt.Sprintf(`region eq ".*/regions/%s"`, region))
	path := fmt.Sprintf("/projects/%s/zones?filter=%s", cat.c.project, filter)
	if err := cat.c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, mapGCPError(err)
	}
	var out []provider.Zone
	for _, z := range resp.Items {
		out = append(out, provider.Zone{Name: z.Name, Available: z.Status == "" || z.Status == "UP"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	cat.mu.Lock()
	cat.zones[region] = out
	cat.mu.Unlock()
	return out, nil
}

func (cat *gcpCatalog) machinesFor(ctx context.Context, region string, zones []string) ([]provider.MachineType, error) {
	if region == "" {
		region = cat.c.region
	}
	if len(zones) == 0 {
		zs, err := cat.Zones(ctx, region)
		if err != nil {
			return nil, err
		}
		for _, z := range zs {
			if z.Available {
				zones = append(zones, z.Name)
			}
		}
		if len(zones) > 3 {
			zones = zones[:3]
		}
	}
	key := region + "|" + strings.Join(zones, ",")
	cat.mu.Lock()
	if ms, ok := cat.machines[key]; ok {
		out := append([]provider.MachineType(nil), ms...)
		cat.mu.Unlock()
		return out, nil
	}
	cat.mu.Unlock()

	byName := map[string]*provider.MachineType{}
	for _, z := range zones {
		var resp struct {
			Items []struct {
				Name       string `json:"name"`
				GuestCPUs  int    `json:"guestCpus"`
				MemoryMB   int    `json:"memoryMb"`
				Deprecated *struct {
					State string `json:"state"`
				} `json:"deprecated,omitempty"`
			} `json:"items"`
		}
		path := fmt.Sprintf("/projects/%s/zones/%s/machineTypes?maxResults=500", cat.c.project, z)
		if err := cat.c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, mapGCPError(err)
		}
		for _, mt := range resp.Items {
			if mt.Deprecated != nil && mt.Deprecated.State == "DEPRECATED" {
				continue
			}
			if mt.GuestCPUs <= 0 || mt.MemoryMB < 1024 {
				continue
			}
			// Skip hyperdisk-only families unless explicitly requested so standard pd-ssd/pd-balanced work cleanly.
			series := mt.Name
			if idx := strings.IndexByte(mt.Name, '-'); idx > 0 {
				series = mt.Name[:idx]
			}
			family := series
			if idx := strings.LastIndexByte(mt.Name, '-'); idx > 0 {
				family = mt.Name[:idx]
			}
			hyperdiskOnly := series == "n4" || series == "c4" || series == "c4a" || series == "c4d" || series == "m4"
			arch := "amd64"
			if series == "t2a" || series == "c4a" {
				arch = "arm64"
			}
			vendor := "intel"
			if series == "n2d" || series == "t2d" || series == "c2d" || series == "c3d" {
				vendor = "amd"
			}
			cpuGen := "x86-64-v3"
			if series == "n1" || series == "f1" || series == "g1" {
				cpuGen = "x86-64-v2"
			}
			if cur, ok := byName[mt.Name]; ok {
				cur.Zones = append(cur.Zones, z)
			} else {
				byName[mt.Name] = &provider.MachineType{
					Name:   mt.Name,
					Family: family,
					CPU:    mt.GuestCPUs,
					MemMiB: mt.MemoryMB,
					Arch:   arch,
					CPUGen: cpuGen,
					Zones:  []string{z},
					Vendor: vendor,
					Capabilities: provider.MachineCapabilities{
						PremiumIO:     true,
						HyperdiskOnly: hyperdiskOnly,
						MaxDataDisks:  16,
					},
				}
			}
		}
	}

	out := make([]provider.MachineType, 0, len(byName))
	for _, mt := range byName {
		out = append(out, *mt)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	cat.mu.Lock()
	cat.machines[key] = out
	cat.mu.Unlock()
	return out, nil
}

func (cat *gcpCatalog) Shapes(ctx context.Context, region string, zones []string, req provider.ShapeQuery) ([]provider.ShapeOption, error) {
	ms, err := cat.machinesFor(ctx, region, zones)
	if err != nil {
		return nil, err
	}
	return catalog.FilterShapeGrid(ms, zones, len(zones) != 1, req)
}

func (cat *gcpCatalog) SelectMachine(ctx context.Context, region string, zones []string, shape provider.Shape, osSpec provider.OSSpec) (provider.MachineSelection, error) {
	ms, err := cat.machinesFor(ctx, region, zones)
	if err != nil {
		return provider.MachineSelection{}, err
	}
	// Filter out HyperdiskOnly families so standard pd-balanced / pd-ssd work universally.
	var filtered []provider.MachineType
	for _, m := range ms {
		if !m.Capabilities.HyperdiskOnly {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) > 0 {
		ms = filtered
	}
	arch := string(osSpec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(osSpec.Distro), osSpec.Version, arch)
	requireV3 := err == nil && entry.RequiresX86v3
	return catalog.SelectMachine(ms, shape, zones, catalog.SelectOptions{
		Cloud:     "gcp",
		CPUVendor: "any",
		MultiAZ:   len(zones) != 1,
		RequireV3: requireV3,
	})
}

func (cat *gcpCatalog) ResolveImage(ctx context.Context, _ string, osSpec provider.OSSpec) (provider.ImageRef, error) {
	arch := string(osSpec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(osSpec.Distro), osSpec.Version, arch)
	if err != nil {
		return provider.ImageRef{}, err
	}
	imgProject := entry.GCP.Project
	family := entry.GCP.Family
	if imgProject == "" || family == "" {
		return provider.ImageRef{}, fmt.Errorf("gcp: no image mapping for %s %s (%s)", osSpec.Distro, osSpec.Version, arch)
	}
	var resp struct {
		Name     string `json:"name"`
		SelfLink string `json:"selfLink"`
	}
	path := fmt.Sprintf("/projects/%s/global/images/family/%s", imgProject, family)
	if err := cat.c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return provider.ImageRef{}, mapGCPError(fmt.Errorf("gcp resolve image %s/%s: %w", imgProject, family, err))
	}
	sshUser := entry.SSHUser["gcp"]
	if sshUser == "" {
		sshUser = "nimbus"
	}
	return provider.ImageRef{
		ID:      resp.SelfLink,
		Name:    resp.Name,
		Project: imgProject,
		Family:  family,
		SSHUser: sshUser,
		Arch:    arch,
	}, nil
}

func (cat *gcpCatalog) StoragePlan(_ context.Context, _ string, _ []string, mt provider.MachineType, st provider.StorageSpec) (provider.StoragePlan, error) {
	return catalog.PlanStorage("gcp", mt, st)
}

func (cat *gcpCatalog) Quotas(ctx context.Context, region string) (provider.QuotaView, error) {
	if region == "" {
		region = cat.c.region
	}
	qv := provider.QuotaView{Raw: map[string]int{}}
	type gcpQuota struct {
		Metric string  `json:"metric"`
		Limit  float64 `json:"limit"`
		Usage  float64 `json:"usage"`
	}
	var regResp struct {
		Quotas []gcpQuota `json:"quotas"`
	}
	if err := cat.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/regions/%s", cat.c.project, region), nil, &regResp); err != nil {
		qv.Partial = true
	} else {
		for _, q := range regResp.Quotas {
			switch q.Metric {
			case "CPUS":
				qv.VCPUOnDemand = int(q.Limit)
				qv.VCPUUsed = int(q.Usage)
			case "IN_USE_ADDRESSES":
				qv.PublicIPs = int(q.Limit)
				qv.PublicIPsUsed = int(q.Usage)
			case "DISKS_TOTAL_GB":
				qv.DiskGB = int(q.Limit)
				qv.DiskGBUsed = int(q.Usage)
			}
			qv.Raw[q.Metric] = int(q.Limit)
		}
	}
	var projResp struct {
		Quotas []gcpQuota `json:"quotas"`
	}
	if err := cat.c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s", cat.c.project), nil, &projResp); err != nil {
		qv.Partial = true
	} else {
		for _, q := range projResp.Quotas {
			if q.Metric == "NETWORKS" {
				qv.VPCs = int(q.Limit)
				qv.VPCsUsed = int(q.Usage)
				qv.Raw["NETWORKS"] = int(q.Limit)
			}
		}
	}
	return qv, nil
}
