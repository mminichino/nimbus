// SPDX-License-Identifier: GPL-3.0-only

package set

import (
	"context"
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/network"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

// ResolveSelfCIDRs replaces any "self" entry in rs.AllowCIDRs or group Ports[].CIDR
// with the host's detected public CIDR (<ipv4>/32 or <ipv6>/128) and deduplicates allowCIDRs.
// Returns the detected CIDR if "self" was present, or empty string if unused.
func ResolveSelfCIDRs(ctx context.Context, rs *spec.ResourceSet, echoURLs []string) (string, error) {
	if rs == nil {
		return "", nil
	}
	need := false
	for _, c := range rs.AllowCIDRs {
		if strings.EqualFold(strings.TrimSpace(c), "self") {
			need = true
			break
		}
	}
	if !need {
		for _, g := range rs.InstanceGroups {
			for _, p := range g.Ports {
				if p.Source == spec.PortSourceCIDR && strings.EqualFold(strings.TrimSpace(p.CIDR), "self") {
					need = true
					break
				}
			}
			if need {
				break
			}
		}
	}
	if !need {
		return "", nil
	}
	selfCIDR, err := network.DetectSelfCIDR(ctx, echoURLs)
	if err != nil {
		return "", errs.E(errs.ErrUserInput, "resolve self public IP failed (%v); pass --allow-cidr <ip>/32 or configure network.ipEchoURLs", err)
	}
	seen := map[string]struct{}{}
	dedup := make([]string, 0, len(rs.AllowCIDRs))
	for _, c := range rs.AllowCIDRs {
		val := strings.TrimSpace(c)
		if strings.EqualFold(val, "self") {
			val = selfCIDR
		}
		if _, ok := seen[val]; ok {
			continue
		}
		seen[val] = struct{}{}
		dedup = append(dedup, val)
	}
	rs.AllowCIDRs = dedup
	for i := range rs.InstanceGroups {
		for j := range rs.InstanceGroups[i].Ports {
			p := &rs.InstanceGroups[i].Ports[j]
			if p.Source == spec.PortSourceCIDR && strings.EqualFold(strings.TrimSpace(p.CIDR), "self") {
				p.CIDR = selfCIDR
			}
		}
	}
	return selfCIDR, nil
}

// MachineOverrides maps group name → explicit machine type.
type MachineOverrides map[string]string

// Resolve fills Resolved fields on each instance group using the provider catalog.
func Resolve(ctx context.Context, c provider.Cloud, rs *spec.ResourceSet, overrides MachineOverrides, cpuVendor string) error {
	if overrides == nil {
		overrides = MachineOverrides{}
	}
	cat := c.Catalog()
	cloudName := string(rs.Cloud)
	if cloudName == "fake" {
		cloudName = "aws"
	}
	for i := range rs.InstanceGroups {
		g := &rs.InstanceGroups[i]
		machine := overrides[g.Name]
		if machine == "" && g.Resolved != nil {
			machine = g.Resolved.MachineType
		}
		zones, err := groupZones(ctx, cat, rs.Region, g)
		if err != nil {
			return errs.E(errs.ErrUserInput, "group %q: %v", g.Name, err)
		}
		osSpec := provider.OSSpec(g.OS)
		img, err := cat.ResolveImage(ctx, rs.Region, osSpec)
		if err != nil {
			return errs.E(errs.ErrUserInput, "group %q image: %v", g.Name, err)
		}
		var mt provider.MachineType
		var sel provider.MachineSelection
		if machine != "" {
			mt, err = pickMachine(ctx, c, rs.Region, zones, machine, g.Shape, osSpec, cpuVendor)
			if err != nil {
				return errs.E(errs.ErrUserInput, "group %q machine: %v", g.Name, err)
			}
		} else {
			sel, err = cat.SelectMachine(ctx, rs.Region, zones, g.Shape, osSpec)
			if err != nil {
				return errs.E(errs.ErrUserInput, "group %q machine: %v", g.Name, err)
			}
			mt = sel.Selected
		}
		stPlan, err := cat.StoragePlan(ctx, rs.Region, zones, mt, g.Storage)
		if err != nil {
			return errs.E(errs.ErrUserInput, "group %q storage: %v", g.Name, err)
		}
		rg := &spec.ResolvedGroup{
			ImageRef:    imageRefToSpec(img),
			MachineType: mt.Name,
			RootDisk:    diskToSpec(stPlan.Root),
			Zones:       zones,
		}
		if len(stPlan.Data) > 0 {
			d := diskToSpec(stPlan.Data[0])
			rg.DataDisk = &d
		}
		_ = cloudName
		g.Resolved = rg
	}
	return nil
}

func groupZones(ctx context.Context, cat provider.Catalog, region string, g *spec.InstanceGroup) ([]string, error) {
	switch g.Placement.Mode {
	case spec.PlacementSingle:
		if g.Placement.Zone == "" {
			return nil, fmt.Errorf("single-AZ placement requires zone")
		}
		return []string{g.Placement.Zone}, nil
	case spec.PlacementMulti:
		zs, err := cat.Zones(ctx, region)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, z := range zs {
			if z.Available {
				names = append(names, z.Name)
			}
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("no available zones in %s", region)
		}
		return names, nil
	default:
		return nil, fmt.Errorf("unknown placement mode %q", g.Placement.Mode)
	}
}

func pickMachine(ctx context.Context, c provider.Cloud, region string, zones []string, name string, shape spec.Shape, osSpec provider.OSSpec, _ string) (provider.MachineType, error) {
	shapes, err := c.Catalog().Shapes(ctx, region, zones, provider.ShapeQuery{CPU: shape.CPU, MemGiB: shape.MemoryGiB})
	if err != nil {
		return provider.MachineType{}, err
	}
	for _, opt := range shapes {
		for _, m := range opt.Machines {
			if m == name {
				// Re-select to get full MachineType with capabilities.
				sel, err := c.Catalog().SelectMachine(ctx, region, zones, shape, osSpec)
				if err != nil {
					return provider.MachineType{}, err
				}
				if sel.Selected.Name == name {
					return sel.Selected, nil
				}
				for _, alt := range sel.Alternates {
					if alt.Name == name {
						return alt, nil
					}
				}
				return provider.MachineType{Name: name, CPU: shape.CPU, MemMiB: shape.MemoryGiB * 1024}, nil
			}
		}
	}
	// Search all shape options for the name.
	all, err := c.Catalog().Shapes(ctx, region, zones, provider.ShapeQuery{})
	if err != nil {
		return provider.MachineType{}, err
	}
	for _, opt := range all {
		for _, m := range opt.Machines {
			if m == name {
				wantMiB := shape.MemoryGiB * 1024
				if opt.CPU != shape.CPU || abs(opt.MemoryGiB*1024-wantMiB) > wantMiB/100 {
					return provider.MachineType{}, fmt.Errorf("machine %q does not match shape %dx%d", name, shape.CPU, shape.MemoryGiB)
				}
				return provider.MachineType{
					Name:   name,
					Family: catalogGuessFamily(name),
					CPU:    shape.CPU,
					MemMiB: wantMiB,
					Capabilities: provider.MachineCapabilities{
						PremiumIO: true, MaxDataDisks: 16, EBSBandwidthMbps: 10000, NVMe: true,
					},
				}, nil
			}
		}
	}
	return provider.MachineType{}, fmt.Errorf("machine type %q not found for zones %v", name, zones)
}

func imageRefToSpec(img provider.ImageRef) spec.ImageRef {
	return spec.ImageRef{
		ID: img.ID, Name: img.Name, Family: img.Family, Project: img.Project,
		Offer: img.Offer, Publisher: img.Publisher, SKU: img.SKU, SSHUser: img.SSHUser,
	}
}

func diskToSpec(d provider.DiskPlan) spec.DiskSpec {
	return spec.DiskSpec{Type: d.Type, IOPS: d.IOPS, Throughput: d.ThroughputMBps}
}

func catalogGuessFamily(machine string) string {
	m := strings.ToLower(machine)
	if i := strings.IndexByte(m, '.'); i > 0 {
		return m[:i]
	}
	return machine
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
