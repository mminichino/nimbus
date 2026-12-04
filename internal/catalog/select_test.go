// SPDX-License-Identifier: GPL-3.0-only

package catalog_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
	"github.com/mminichino/nimbus/internal/spec"
)

func TestShapeGridAndOS(t *testing.T) {
	t.Parallel()
	grid, err := catalog.ShapeGrid()
	require.NoError(t, err)
	require.NotEmpty(t, grid)

	e, err := catalog.LookupOS("ubuntu", "26.04", "amd64")
	require.NoError(t, err)
	require.True(t, e.RequiresX86v3)

	entries, err := catalog.OSEntries()
	require.NoError(t, err)
	require.Len(t, entries, 6)
}

func TestSelectMachineAWSFixture(t *testing.T) {
	t.Parallel()
	c, err := fixture.New("aws", provider.CloudContext{})
	require.NoError(t, err)
	ctx := t.Context()

	sel, err := c.Catalog().SelectMachine(ctx, "us-east-2", []string{"us-east-2a", "us-east-2b"}, spec.Shape{CPU: 8, MemoryGiB: 32}, spec.OS{Distro: "ubuntu", Version: "24.04", Arch: spec.ArchAMD64})
	require.NoError(t, err)
	require.Equal(t, 8, sel.Selected.CPU)
	require.NotEmpty(t, sel.Selected.Name)
	require.Contains(t, sel.Selected.Family, "m") // general purpose 1:4
}

func TestShapesAllCloudsTwoRegions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cloud  string
		region string
	}{
		{"aws", "us-east-1"},
		{"aws", "us-east-2"},
		{"gcp", "us-central1"},
		{"gcp", "us-east1"},
		{"azure", "eastus"},
		{"azure", "westus2"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.cloud+"/"+tc.region, func(t *testing.T) {
			t.Parallel()
			c, err := fixture.New(tc.cloud, provider.CloudContext{GCPProject: "p", AzureSubscriptionID: "s"})
			require.NoError(t, err)
			zones, err := c.Catalog().Zones(t.Context(), tc.region)
			require.NoError(t, err)
			var names []string
			for _, z := range zones {
				names = append(names, z.Name)
			}
			shapes, err := c.Catalog().Shapes(t.Context(), tc.region, names, provider.ShapeQuery{})
			require.NoError(t, err)
			require.NotEmpty(t, shapes)
			available := 0
			for _, s := range shapes {
				if s.Available {
					available++
					_, err := c.Catalog().SelectMachine(t.Context(), tc.region, names, spec.Shape{CPU: s.CPU, MemoryGiB: s.MemoryGiB}, spec.OS{Distro: "ubuntu", Version: "24.04"})
					require.NoError(t, err, "shape %dx%d", s.CPU, s.MemoryGiB)
				}
			}
			require.Greater(t, available, 0)
		})
	}
}

func TestResolveAllOSImages(t *testing.T) {
	t.Parallel()
	entries, err := catalog.OSEntries()
	require.NoError(t, err)
	for _, cloud := range []string{"aws", "gcp", "azure"} {
		c, err := fixture.New(cloud, provider.CloudContext{GCPProject: "p", AzureSubscriptionID: "s"})
		require.NoError(t, err)
		regs, err := c.Catalog().Regions(t.Context())
		require.NoError(t, err)
		require.NotEmpty(t, regs)
		for _, e := range entries {
			img, err := c.Catalog().ResolveImage(t.Context(), regs[0].Name, spec.OS{Distro: e.Distro, Version: e.Version, Arch: spec.Arch(e.Arch)})
			require.NoError(t, err, "%s %s/%s", cloud, e.Distro, e.Version)
			require.NotEmpty(t, img.ID)
			require.NotEmpty(t, img.SSHUser)
		}
	}
}

func TestStoragePlans(t *testing.T) {
	t.Parallel()
	mt := provider.MachineType{
		Name: "m7i.8x32", Family: "m7i",
		Capabilities: provider.MachineCapabilities{PremiumIO: true, MaxDataDisks: 8, EBSBandwidthMbps: 10000, NVMe: true},
	}
	for _, cloud := range []string{"aws", "gcp", "azure"} {
		plan, err := catalog.PlanStorage(cloud, mt, spec.Storage{RootGiB: 128, DataDisks: spec.DataDisks{Count: 2, SizeGiB: 512}})
		require.NoError(t, err, cloud)
		require.Equal(t, 128, plan.Root.SizeGiB)
		require.Len(t, plan.Data, 2)
		require.Equal(t, "data-01", plan.Data[0].LogicalName)
	}
}
