// SPDX-License-Identifier: GPL-3.0-only

package plan

import (
	"context"
	"fmt"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

func Prepare(ctx context.Context, set *spec.ResourceSet, cat provider.Catalog) error {
	for i := range set.InstanceGroups {
		g := &set.InstanceGroups[i]
		if g.Resolved != nil && g.Resolved.MachineType != "" {
			continue
		}
		zones, err := zonesForGroup(ctx, set, g, cat)
		if err != nil {
			return err
		}
		sel, err := cat.SelectMachine(ctx, set.Region, zones, g.Shape, g.OS)
		if err != nil {
			return fmt.Errorf("group %q: %w", g.Name, err)
		}
		img, err := cat.ResolveImage(ctx, set.Region, g.OS)
		if err != nil {
			return fmt.Errorf("group %q image: %w", g.Name, err)
		}
		st, err := cat.StoragePlan(ctx, set.Region, zones, sel.Selected, g.Storage)
		if err != nil {
			return fmt.Errorf("group %q storage: %w", g.Name, err)
		}
		g.Resolved = &spec.ResolvedGroup{
			ImageRef: spec.ImageRef{
				ID: img.ID, Name: img.Name, Family: img.Family, Project: img.Project,
				Publisher: img.Publisher, Offer: img.Offer, SKU: img.SKU, SSHUser: img.SSHUser,
			},
			MachineType: sel.Selected.Name,
			RootDisk:    spec.DiskSpec{Type: st.Root.Type, IOPS: st.Root.IOPS, Throughput: st.Root.ThroughputMBps},
			Zones:       zones,
		}
		if len(st.Data) > 0 {
			d := spec.DiskSpec{Type: st.Data[0].Type, IOPS: st.Data[0].IOPS, Throughput: st.Data[0].ThroughputMBps}
			g.Resolved.DataDisk = &d
		}
	}
	return nil
}

func zonesForGroup(ctx context.Context, set *spec.ResourceSet, g *spec.InstanceGroup, cat provider.Catalog) ([]string, error) {
	switch g.Placement.Mode {
	case spec.PlacementSingle:
		if g.Placement.Zone == "" {
			return nil, fmt.Errorf("single placement requires zone")
		}
		return []string{g.Placement.Zone}, nil
	case spec.PlacementMulti:
		zs, err := cat.Zones(ctx, set.Region)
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
			return nil, fmt.Errorf("no zones in %s", set.Region)
		}
		return names, nil
	default:
		return nil, fmt.Errorf("placement mode %q", g.Placement.Mode)
	}
}
