// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/provider"
)

type azureCatalog struct {
	c *Cloud

	mu       sync.Mutex
	regions  []provider.Region
	machines map[string][]provider.MachineType
}

func newAzureCatalog(c *Cloud) *azureCatalog {
	return &azureCatalog{
		c:        c,
		machines: map[string][]provider.MachineType{},
	}
}

func (cat *azureCatalog) Regions(ctx context.Context) ([]provider.Region, error) {
	cat.mu.Lock()
	if len(cat.regions) > 0 {
		out := append([]provider.Region(nil), cat.regions...)
		cat.mu.Unlock()
		return out, nil
	}
	cat.mu.Unlock()

	var resp struct {
		Value []struct {
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
			Metadata    struct {
				RegionType string `json:"regionType"`
			} `json:"metadata"`
			AvailabilityZoneMappings []any `json:"availabilityZoneMappings"`
		} `json:"value"`
	}
	path := fmt.Sprintf("/subscriptions/%s/locations?api-version=2022-12-01", cat.c.subscriptionID)
	if _, _, err := cat.c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, mapAzureError(err)
	}
	var out []provider.Region
	for _, r := range resp.Value {
		if r.Metadata.RegionType != "" && !strings.EqualFold(r.Metadata.RegionType, "Physical") {
			continue
		}
		out = append(out, provider.Region{
			Name:        r.Name,
			DisplayName: r.DisplayName,
			HasZones:    len(r.AvailabilityZoneMappings) > 0,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	cat.mu.Lock()
	cat.regions = out
	cat.mu.Unlock()
	return out, nil
}

func (cat *azureCatalog) Zones(ctx context.Context, region string) ([]provider.Zone, error) {
	if region == "" {
		region = cat.c.region
	}
	ms, err := cat.machinesFor(ctx, region)
	if err != nil {
		return nil, err
	}
	zoneSet := map[string]struct{}{}
	for _, m := range ms {
		for _, z := range m.Zones {
			zoneSet[z] = struct{}{}
		}
	}
	if len(zoneSet) == 0 {
		return []provider.Zone{
			{Name: "1", Available: true},
			{Name: "2", Available: true},
			{Name: "3", Available: true},
		}, nil
	}
	var out []provider.Zone
	for z := range zoneSet {
		out = append(out, provider.Zone{Name: z, Available: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (cat *azureCatalog) machinesFor(ctx context.Context, region string) ([]provider.MachineType, error) {
	if region == "" {
		region = cat.c.region
	}
	cat.mu.Lock()
	if ms, ok := cat.machines[region]; ok {
		out := append([]provider.MachineType(nil), ms...)
		cat.mu.Unlock()
		return out, nil
	}
	cat.mu.Unlock()

	filter := url.QueryEscape(fmt.Sprintf("location eq '%s'", region))
	nextURL := fmt.Sprintf("/subscriptions/%s/providers/Microsoft.Compute/skus?api-version=2021-07-01&$filter=%s", cat.c.subscriptionID, filter)

	var out []provider.MachineType
	for nextURL != "" {
		var resp struct {
			Value []struct {
				ResourceType string `json:"resourceType"`
				Name         string `json:"name"`
				Family       string `json:"family"`
				LocationInfo []struct {
					Location string   `json:"location"`
					Zones    []string `json:"zones"`
				} `json:"locationInfo"`
				Capabilities []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"capabilities"`
				Restrictions []struct {
					Type            string `json:"type"`
					ReasonCode      string `json:"reasonCode"`
					RestrictionInfo struct {
						Locations []string `json:"locations"`
						Zones     []string `json:"zones"`
					} `json:"restrictionInfo"`
				} `json:"restrictions"`
			} `json:"value"`
			NextLink string `json:"nextLink"`
		}
		if _, _, err := cat.c.doJSON(ctx, http.MethodGet, nextURL, nil, &resp); err != nil {
			return nil, mapAzureError(err)
		}
		for _, sku := range resp.Value {
			if !strings.EqualFold(sku.ResourceType, "virtualMachines") {
				continue
			}
			// Check location-wide and per-zone restrictions.
			locBlocked := false
			blockedZones := map[string]struct{}{}
			for _, r := range sku.Restrictions {
				if strings.EqualFold(r.Type, "Location") {
					locBlocked = true
					break
				}
				if strings.EqualFold(r.Type, "Zone") {
					for _, z := range r.RestrictionInfo.Zones {
						blockedZones[z] = struct{}{}
					}
				}
			}
			if locBlocked {
				continue
			}

			var availZones []string
			for _, li := range sku.LocationInfo {
				if !strings.EqualFold(li.Location, region) {
					continue
				}
				for _, z := range li.Zones {
					if _, blocked := blockedZones[z]; !blocked {
						availZones = append(availZones, z)
					}
				}
			}
			if len(availZones) == 0 {
				continue
			}
			sort.Strings(availZones)

			var vcpus int
			var memGB float64
			arch := "amd64"
			premiumIO := false
			maxDataDisks := 0
			diskControllers := ""
			for _, cap := range sku.Capabilities {
				switch cap.Name {
				case "vCPUs":
					vcpus, _ = strconv.Atoi(cap.Value)
				case "MemoryGB":
					memGB, _ = strconv.ParseFloat(cap.Value, 64)
				case "CpuArchitectureType":
					if strings.EqualFold(cap.Value, "Arm64") {
						arch = "arm64"
					}
				case "PremiumIO":
					premiumIO = strings.EqualFold(cap.Value, "True")
				case "MaxDataDiskCount":
					maxDataDisks, _ = strconv.Atoi(cap.Value)
				case "DiskControllerTypes":
					diskControllers = cap.Value
				}
			}
			if vcpus <= 0 || memGB < 1 {
				continue
			}
			nvmeOnly := diskControllers != "" && !strings.Contains(strings.ToUpper(diskControllers), "SCSI")
			fam := parseAzureFamily(sku.Name)
			vendor := "intel"
			if strings.Contains(strings.ToLower(fam), "a") {
				vendor = "amd"
			}
			out = append(out, provider.MachineType{
				Name:   sku.Name,
				Family: fam,
				CPU:    vcpus,
				MemMiB: int(memGB * 1024),
				Arch:   arch,
				CPUGen: "x86-64-v3",
				Zones:  availZones,
				Vendor: vendor,
				Capabilities: provider.MachineCapabilities{
					PremiumIO:    premiumIO,
					NVMe:         nvmeOnly,
					MaxDataDisks: maxDataDisks,
				},
			})
		}
		nextURL = resp.NextLink
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	cat.mu.Lock()
	cat.machines[region] = out
	cat.mu.Unlock()
	return out, nil
}

// parseAzureFamily converts "Standard_D4s_v5" -> "Dsv5", "Standard_D4as_v5" -> "Dasv5".
func parseAzureFamily(skuName string) string {
	s := strings.TrimPrefix(skuName, "Standard_")
	var b strings.Builder
	parts := strings.Split(s, "_")
	if len(parts) == 0 {
		return s
	}
	// Strip digits from the first token (e.g. D4as -> Das).
	for _, r := range parts[0] {
		if r < '0' || r > '9' {
			b.WriteRune(r)
		}
	}
	for _, p := range parts[1:] {
		b.WriteString(p)
	}
	return b.String()
}

func (cat *azureCatalog) Shapes(ctx context.Context, region string, zones []string, req provider.ShapeQuery) ([]provider.ShapeOption, error) {
	ms, err := cat.machinesFor(ctx, region)
	if err != nil {
		return nil, err
	}
	return catalog.FilterShapeGrid(ms, zones, len(zones) != 1, req)
}

func (cat *azureCatalog) SelectMachine(ctx context.Context, region string, zones []string, shape provider.Shape, osSpec provider.OSSpec) (provider.MachineSelection, error) {
	ms, err := cat.machinesFor(ctx, region)
	if err != nil {
		return provider.MachineSelection{}, err
	}
	// Prefer SCSI-capable SKUs so standard Premium_LRS disks attach cleanly without requiring NVMe-only diskControllerType.
	var scsi []provider.MachineType
	for _, m := range ms {
		if !m.Capabilities.NVMe {
			scsi = append(scsi, m)
		}
	}
	if len(scsi) > 0 {
		ms = scsi
	}
	arch := string(osSpec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(osSpec.Distro), osSpec.Version, arch)
	requireV3 := err == nil && entry.RequiresX86v3
	return catalog.SelectMachine(ms, shape, zones, catalog.SelectOptions{
		Cloud:     "azure",
		CPUVendor: "any",
		MultiAZ:   len(zones) != 1,
		RequireV3: requireV3,
	})
}

func (cat *azureCatalog) ResolveImage(_ context.Context, _ string, osSpec provider.OSSpec) (provider.ImageRef, error) {
	arch := string(osSpec.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(osSpec.Distro), osSpec.Version, arch)
	if err != nil {
		return provider.ImageRef{}, err
	}
	pub, offer, sku := entry.Azure.Publisher, entry.Azure.Offer, entry.Azure.SKU
	if pub == "" || offer == "" || sku == "" {
		return provider.ImageRef{}, fmt.Errorf("azure: no image mapping for %s %s (%s)", osSpec.Distro, osSpec.Version, arch)
	}
	sshUser := entry.SSHUser["azure"]
	if sshUser == "" {
		sshUser = "nimbus"
	}
	return provider.ImageRef{
		ID:        fmt.Sprintf("%s:%s:%s:latest", pub, offer, sku),
		Name:      fmt.Sprintf("%s:%s:%s:latest", pub, offer, sku),
		Publisher: pub,
		Offer:     offer,
		SKU:       sku,
		SSHUser:   sshUser,
		Arch:      arch,
	}, nil
}

func (cat *azureCatalog) StoragePlan(_ context.Context, _ string, _ []string, mt provider.MachineType, st provider.StorageSpec) (provider.StoragePlan, error) {
	return catalog.PlanStorage("azure", mt, st)
}

func (cat *azureCatalog) Quotas(ctx context.Context, region string) (provider.QuotaView, error) {
	if region == "" {
		region = cat.c.region
	}
	qv := provider.QuotaView{Raw: map[string]int{}}
	type azureUsage struct {
		CurrentValue int64 `json:"currentValue"`
		Limit        int64 `json:"limit"`
		Name         struct {
			Value string `json:"value"`
		} `json:"name"`
	}
	var compResp struct {
		Value []azureUsage `json:"value"`
	}
	compPath := fmt.Sprintf("/subscriptions/%s/providers/Microsoft.Compute/locations/%s/usages?api-version=2023-03-01", cat.c.subscriptionID, region)
	if _, _, err := cat.c.doJSON(ctx, http.MethodGet, compPath, nil, &compResp); err != nil {
		qv.Partial = true
	} else {
		for _, u := range compResp.Value {
			if strings.EqualFold(u.Name.Value, "cores") {
				qv.VCPUOnDemand = int(u.Limit)
				qv.VCPUUsed = int(u.CurrentValue)
			}
			qv.Raw[u.Name.Value] = int(u.Limit)
		}
	}
	var netResp struct {
		Value []azureUsage `json:"value"`
	}
	netPath := fmt.Sprintf("/subscriptions/%s/providers/Microsoft.Network/locations/%s/usages?api-version=2023-05-01", cat.c.subscriptionID, region)
	if _, _, err := cat.c.doJSON(ctx, http.MethodGet, netPath, nil, &netResp); err != nil {
		qv.Partial = true
	} else {
		for _, u := range netResp.Value {
			switch strings.ToLower(u.Name.Value) {
			case "virtualnetworks":
				qv.VPCs = int(u.Limit)
				qv.VPCsUsed = int(u.CurrentValue)
			case "publicipaddresses":
				qv.PublicIPs = int(u.Limit)
				qv.PublicIPsUsed = int(u.CurrentValue)
			}
			qv.Raw[u.Name.Value] = int(u.Limit)
		}
	}
	return qv, nil
}
