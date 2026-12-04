// SPDX-License-Identifier: GPL-3.0-only

// Package fixture provides recorded catalog data for CI and offline use.
package fixture

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/mutation"
)

// Cloud is a fixture-backed Catalog implementation for one cloud name.
type Cloud struct {
	name     string
	ctx      provider.CloudContext
	identity provider.Identity
	regions  []provider.Region
	zones    map[string][]provider.Zone
	machines []provider.MachineType
	mut      *mutation.Store
}

// New returns a fixture cloud for aws|gcp|azure.
func New(name string, ctx provider.CloudContext) (*Cloud, error) {
	c := &Cloud{name: name, ctx: ctx}
	switch name {
	case "aws":
		c.identity = provider.Identity{Cloud: "aws", Account: "123456789012", Principal: "arn:aws:iam::123456789012:user/nimbus"}
		c.regions = []provider.Region{
			{Name: "us-east-1", DisplayName: "US East (N. Virginia)", HasZones: true},
			{Name: "us-east-2", DisplayName: "US East (Ohio)", HasZones: true},
		}
		c.zones = map[string][]provider.Zone{
			"us-east-1": {{Name: "us-east-1a", Available: true}, {Name: "us-east-1b", Available: true}, {Name: "us-east-1c", Available: true}},
			"us-east-2": {{Name: "us-east-2a", Available: true}, {Name: "us-east-2b", Available: true}, {Name: "us-east-2c", Available: true}},
		}
		c.machines = awsMachines([]string{"us-east-1a", "us-east-1b", "us-east-1c", "us-east-2a", "us-east-2b", "us-east-2c"})
	case "gcp":
		if ctx.GCPProject == "" {
			ctx.GCPProject = "demo-project"
			c.ctx = ctx
		}
		c.identity = provider.Identity{Cloud: "gcp", Account: ctx.GCPProject, Principal: "nimbus@demo-project.iam.gserviceaccount.com"}
		c.regions = []provider.Region{
			{Name: "us-central1", DisplayName: "Iowa", HasZones: true},
			{Name: "us-east1", DisplayName: "South Carolina", HasZones: true},
		}
		c.zones = map[string][]provider.Zone{
			"us-central1": {{Name: "us-central1-a", Available: true}, {Name: "us-central1-b", Available: true}, {Name: "us-central1-c", Available: true}},
			"us-east1":    {{Name: "us-east1-b", Available: true}, {Name: "us-east1-c", Available: true}, {Name: "us-east1-d", Available: true}},
		}
		c.machines = gcpMachines([]string{"us-central1-a", "us-central1-b", "us-central1-c", "us-east1-b", "us-east1-c", "us-east1-d"})
	case "azure":
		if ctx.AzureSubscriptionID == "" {
			ctx.AzureSubscriptionID = "00000000-0000-0000-0000-000000000000"
			c.ctx = ctx
		}
		c.identity = provider.Identity{Cloud: "azure", Account: ctx.AzureSubscriptionID, Principal: "user@example.com", Tenant: "tenant"}
		c.regions = []provider.Region{
			{Name: "eastus", DisplayName: "East US", HasZones: true},
			{Name: "westus2", DisplayName: "West US 2", HasZones: true},
		}
		c.zones = map[string][]provider.Zone{
			"eastus":  {{Name: "1", Available: true}, {Name: "2", Available: true}, {Name: "3", Available: true}},
			"westus2": {{Name: "1", Available: true}, {Name: "2", Available: true}, {Name: "3", Available: true}},
		}
		c.machines = azureMachines([]string{"1", "2", "3"})
	default:
		return nil, fmt.Errorf("unknown fixture cloud %s", name)
	}
	c.mut = mutation.NewStore("fix-" + name)
	return c, nil
}

func (c *Cloud) Name() string                                        { return c.name }
func (c *Cloud) Catalog() provider.Catalog                           { return c }
func (c *Cloud) Foundation() provider.FoundationDriver               { return c.mut.Foundation() }
func (c *Cloud) Compute() provider.ComputeDriver                     { return c.mut.Compute() }
func (c *Cloud) Inventory() provider.Inventory                       { return c.mut.Inventory() }
func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) { return c.identity, nil }

func (c *Cloud) Regions(ctx context.Context) ([]provider.Region, error) {
	return append([]provider.Region(nil), c.regions...), nil
}

func (c *Cloud) Zones(ctx context.Context, region string) ([]provider.Zone, error) {
	z, ok := c.zones[region]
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
	entry, err := catalog.LookupOS(strings.ToLower(os.Distro), os.Version, arch)
	if err != nil {
		return provider.ImageRef{}, err
	}
	img := provider.ImageRef{
		ID:        fmt.Sprintf("%s-image-%s-%s", c.name, entry.Distro, entry.Version),
		Name:      entry.Distro + "-" + entry.Version,
		CreatedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		SSHUser:   entry.SSHUser[c.name],
		Arch:      arch,
	}
	switch c.name {
	case "gcp":
		img.Project = entry.GCP.Project
		img.Family = entry.GCP.Family
	case "azure":
		img.Publisher = entry.Azure.Publisher
		img.Offer = entry.Azure.Offer
		img.SKU = entry.Azure.SKU
		if img.SKU == "" {
			img.SKU = "10-gen2"
		}
	}
	return img, nil
}

func (c *Cloud) Shapes(ctx context.Context, region string, zones []string, req provider.ShapeQuery) ([]provider.ShapeOption, error) {
	ms := c.machinesForRegion(region)
	multi := len(zones) != 1
	return catalog.FilterShapeGrid(ms, zones, multi, req)
}

func (c *Cloud) SelectMachine(ctx context.Context, region string, zones []string, shape provider.Shape, os provider.OSSpec) (provider.MachineSelection, error) {
	arch := string(os.Arch)
	if arch == "" {
		arch = "amd64"
	}
	entry, err := catalog.LookupOS(strings.ToLower(os.Distro), os.Version, arch)
	requireV3 := err == nil && entry.RequiresX86v3
	return catalog.SelectMachine(c.machinesForRegion(region), shape, zones, catalog.SelectOptions{
		Cloud:     c.name,
		CPUVendor: "any",
		MultiAZ:   len(zones) != 1,
		RequireV3: requireV3,
	})
}

func (c *Cloud) StoragePlan(ctx context.Context, _ string, _ []string, mt provider.MachineType, st provider.StorageSpec) (provider.StoragePlan, error) {
	return catalog.PlanStorage(c.name, mt, st)
}

func (c *Cloud) Quotas(ctx context.Context, _ string) (provider.QuotaView, error) {
	return provider.QuotaView{VCPUOnDemand: 128, VCPUUsed: 8, PublicIPs: 32, VPCs: 5}, nil
}

func (c *Cloud) machinesForRegion(region string) []provider.MachineType {
	z := c.zones[region]
	var names []string
	for _, zz := range z {
		names = append(names, zz.Name)
	}
	out := make([]provider.MachineType, len(c.machines))
	copy(out, c.machines)
	for i := range out {
		// Restrict each machine to this region's zones for realistic intersection.
		out[i].Zones = names
	}
	return out
}

func awsMachines(zones []string) []provider.MachineType {
	return gridMachines([]familySpec{
		{prefix: "m8i", ratio: 4, vendor: "intel"},
		{prefix: "m7i", ratio: 4, vendor: "intel"},
		{prefix: "m7a", ratio: 4, vendor: "amd"},
		{prefix: "c8i", ratio: 2, vendor: "intel"},
		{prefix: "c7i", ratio: 2, vendor: "intel"},
		{prefix: "r8i", ratio: 8, vendor: "intel"},
		{prefix: "r7i", ratio: 8, vendor: "intel"},
	}, zones, false)
}

func gcpMachines(zones []string) []provider.MachineType {
	return gridMachines([]familySpec{
		{prefix: "n4-standard", ratio: 4, vendor: "intel", hyper: true},
		{prefix: "c4-standard", ratio: 4, vendor: "intel", hyper: true},
		{prefix: "n2-standard", ratio: 4, vendor: "intel"},
		{prefix: "n2d-standard", ratio: 4, vendor: "amd"},
		{prefix: "c4-highcpu", ratio: 2, vendor: "intel", hyper: true},
		{prefix: "n4-highmem", ratio: 8, vendor: "intel", hyper: true},
		{prefix: "n2-highmem", ratio: 8, vendor: "intel"},
	}, zones, true)
}

func azureMachines(zones []string) []provider.MachineType {
	return gridMachines([]familySpec{
		{prefix: "Dsv6", ratio: 4, vendor: "intel", azure: true},
		{prefix: "Dsv5", ratio: 4, vendor: "intel", azure: true},
		{prefix: "Dasv6", ratio: 4, vendor: "amd", azure: true},
		{prefix: "Fasv6", ratio: 2, vendor: "amd", azure: true},
		{prefix: "Esv6", ratio: 8, vendor: "intel", azure: true},
		{prefix: "Easv6", ratio: 8, vendor: "amd", azure: true},
	}, zones, false)
}

type familySpec struct {
	prefix string
	ratio  int
	vendor string
	hyper  bool
	azure  bool
}

func gridMachines(fams []familySpec, zones []string, gcpStyle bool) []provider.MachineType {
	cpus := []int{4, 8, 16, 32, 48, 64}
	var out []provider.MachineType
	for _, fam := range fams {
		for _, cpu := range cpus {
			mem := cpu * fam.ratio
			if cpu == 4 && fam.ratio == 2 {
				// Grid at 4 vCPU only offers 4 and 8 GiB/vCPU → skip 1:2.
				continue
			}
			var name string
			switch {
			case gcpStyle:
				name = fmt.Sprintf("%s-%d", fam.prefix, cpu)
			case fam.azure:
				if strings.HasSuffix(fam.prefix, "v6") {
					name = fmt.Sprintf("Standard_%s%d_v6", familyAzureBase(fam.prefix), cpu)
				} else if strings.HasSuffix(fam.prefix, "v5") {
					name = fmt.Sprintf("Standard_%s%d_v5", familyAzureBase(fam.prefix), cpu)
				} else {
					name = fmt.Sprintf("Standard_%s%d", fam.prefix, cpu)
				}
			default:
				name = fmt.Sprintf("%s.%dx%d", fam.prefix, cpu, mem)
			}
			out = append(out, provider.MachineType{
				Name:   name,
				Family: fam.prefix,
				CPU:    cpu,
				MemMiB: mem * 1024,
				Arch:   "amd64",
				CPUGen: "x86-64-v3",
				Zones:  zones,
				Vendor: fam.vendor,
				Capabilities: provider.MachineCapabilities{
					PremiumIO: true, MaxDataDisks: 16, EBSBandwidthMbps: 10000,
					HyperdiskOnly: fam.hyper, NVMe: true,
				},
			})
		}
	}
	return out
}

func familyAzureBase(prefix string) string {
	p := strings.TrimSuffix(prefix, "v6")
	p = strings.TrimSuffix(p, "v5")
	return p
}
