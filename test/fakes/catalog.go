// SPDX-License-Identifier: GPL-3.0-only

package fakes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

// Cloud is an in-memory provider for tests and accessible wizard runs.
type Cloud struct {
	CloudName string
	Identity  provider.Identity
	Regs      []provider.Region
	Zns       map[string][]provider.Zone
	Images    map[string]provider.ImageRef // key: distro/version/arch
	Machines  []provider.MachineType
	Quota     provider.QuotaView
	Ctx       provider.CloudContext
}

func init() {
	provider.Register("fake", func(ctx provider.CloudContext) (provider.Cloud, error) {
		return DefaultFake(ctx), nil
	})
}

// DefaultFake returns a rich fixture covering the shape grid in two zones.
func DefaultFake(ctx provider.CloudContext) *Cloud {
	zones := []string{"fake-1a", "fake-1b", "fake-1c"}
	var machines []provider.MachineType
	families := []struct {
		prefix string
		ratio  int
		vendor string
	}{
		{"m7i", 4, "intel"},
		{"m7a", 4, "amd"},
		{"c7i", 2, "intel"},
		{"r7i", 8, "intel"},
	}
	cpus := []int{4, 8, 16, 32, 48, 64}
	for _, fam := range families {
		for _, cpu := range cpus {
			memGiB := cpu * fam.ratio
			if fam.ratio == 2 && cpu == 4 {
				continue // 4x8 only for 1:2 at 4 vCPU isn't in grid; skip odd cells
			}
			machines = append(machines, provider.MachineType{
				Name:   fmt.Sprintf("%s.%dx%d", fam.prefix, cpu, memGiB),
				Family: fam.prefix,
				CPU:    cpu,
				MemMiB: memGiB * 1024,
				Arch:   "amd64",
				CPUGen: "x86-64-v3",
				Zones:  zones,
				Vendor: fam.vendor,
				Capabilities: provider.MachineCapabilities{
					PremiumIO:        true,
					MaxDataDisks:     16,
					EBSBandwidthMbps: 10000,
					NVMe:             true,
				},
			})
		}
	}
	// Also add 4 vCPU × 16 and × 32 for m7i (ratios 4 and 8).
	for _, mem := range []int{16, 32} {
		machines = append(machines, provider.MachineType{
			Name:   fmt.Sprintf("m7i.4x%d", mem),
			Family: "m7i",
			CPU:    4,
			MemMiB: mem * 1024,
			Arch:   "amd64",
			CPUGen: "x86-64-v3",
			Zones:  zones,
			Vendor: "intel",
			Capabilities: provider.MachineCapabilities{
				PremiumIO: true, MaxDataDisks: 8, EBSBandwidthMbps: 5000, NVMe: true,
			},
		})
	}

	images := map[string]provider.ImageRef{}
	entries, _ := catalog.OSEntries()
	for _, e := range entries {
		key := e.Distro + "/" + e.Version + "/" + e.Arch
		images[key] = provider.ImageRef{
			ID:        "ami-fake-" + e.Distro + e.Version,
			Name:      e.Distro + "-" + e.Version,
			CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			SSHUser:   e.SSHUser["aws"],
			Arch:      e.Arch,
		}
	}

	return &Cloud{
		CloudName: "fake",
		Identity: provider.Identity{
			Cloud: "fake", Account: "000000000000", Principal: "arn:fake:user/nimbus-dev",
		},
		Regs: []provider.Region{{Name: "fake-1", DisplayName: "Fake One", HasZones: true}},
		Zns: map[string][]provider.Zone{
			"fake-1": {
				{Name: "fake-1a", Available: true},
				{Name: "fake-1b", Available: true},
				{Name: "fake-1c", Available: true},
			},
		},
		Images:   images,
		Machines: machines,
		Quota:    provider.QuotaView{VCPUOnDemand: 256, VCPUUsed: 0, PublicIPs: 64, VPCs: 5},
		Ctx:      ctx,
	}
}

func (c *Cloud) Name() string              { return c.CloudName }
func (c *Cloud) Catalog() provider.Catalog { return c }
func (c *Cloud) Foundation() provider.FoundationDriver {
	return provider.UnsupportedFoundation{Cloud: c.CloudName, Kind: "foundation"}
}

func (c *Cloud) Compute() provider.ComputeDriver {
	return provider.UnsupportedCompute{Cloud: c.CloudName, Kind: "compute"}
}

func (c *Cloud) Inventory() provider.Inventory {
	return provider.UnsupportedInventory{Cloud: c.CloudName, Kind: "inventory"}
}

func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) {
	return c.Identity, nil
}

func (c *Cloud) Regions(ctx context.Context) ([]provider.Region, error) {
	return append([]provider.Region(nil), c.Regs...), nil
}

func (c *Cloud) Zones(ctx context.Context, region string) ([]provider.Zone, error) {
	z, ok := c.Zns[region]
	if !ok {
		return nil, fmt.Errorf("unknown region %s", region)
	}
	return append([]provider.Zone(nil), z...), nil
}

func (c *Cloud) ResolveImage(ctx context.Context, _ string, os provider.OSSpec) (provider.ImageRef, error) {
	arch := string(os.Arch)
	if arch == "" {
		arch = "amd64"
	}
	key := strings.ToLower(os.Distro) + "/" + os.Version + "/" + arch
	img, ok := c.Images[key]
	if !ok {
		return provider.ImageRef{}, fmt.Errorf("no image for %s", key)
	}
	return img, nil
}

func (c *Cloud) Shapes(ctx context.Context, _ string, zones []string, req provider.ShapeQuery) ([]provider.ShapeOption, error) {
	multi := len(zones) != 1
	return catalog.FilterShapeGrid(c.Machines, zones, multi, req)
}

func (c *Cloud) SelectMachine(ctx context.Context, _ string, zones []string, shape provider.Shape, os provider.OSSpec) (provider.MachineSelection, error) {
	entry, err := catalog.LookupOS(string(os.Distro), os.Version, string(os.Arch))
	if err != nil {
		// Distro may be typed loosely in tests.
		entry, err = catalog.LookupOS(strings.ToLower(string(os.Distro)), os.Version, string(os.Arch))
	}
	requireV3 := false
	if err == nil {
		requireV3 = entry.RequiresX86v3
	}
	cloud := c.CloudName
	if cloud == "fake" {
		cloud = "aws" // use aws family prefs for ranking in fixtures
	}
	return catalog.SelectMachine(c.Machines, shape, zones, catalog.SelectOptions{
		Cloud:     cloud,
		CPUVendor: "any",
		MultiAZ:   len(zones) != 1,
		RequireV3: requireV3,
	})
}

func (c *Cloud) StoragePlan(ctx context.Context, _ string, _ []string, mt provider.MachineType, st provider.StorageSpec) (provider.StoragePlan, error) {
	cloud := c.CloudName
	if cloud == "fake" {
		cloud = "aws"
	}
	return catalog.PlanStorage(cloud, mt, st)
}

func (c *Cloud) Quotas(ctx context.Context, _ string) (provider.QuotaView, error) {
	return c.Quota, nil
}

// Ensure OS distro constants work with LookupOS — alias helper for tests.
func OS(distro, version string) spec.OS {
	return spec.OS{Distro: distro, Version: version, Arch: spec.ArchAMD64}
}
