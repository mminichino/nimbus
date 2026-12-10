// SPDX-License-Identifier: GPL-3.0-only
package plan

import (
	"fmt"
	"net/netip"
	"sort"

	"github.com/mminichino/nimbus/internal/netcalc"
	"github.com/mminichino/nimbus/internal/spec"
)

func Build(set *spec.ResourceSet, groupFilter string) ([]Resource, error) {
	if set == nil {
		return nil, fmt.Errorf("nil ResourceSet")
	}
	var out []Resource
	add := func(r Resource) { out = append(out, r) }
	add(Resource{LogicalID: "container", Kind: KindContainer, Attrs: map[string]any{"region": set.Region}})
	add(Resource{LogicalID: "network", Kind: KindNetwork, DependsOn: []string{"container"}, Attrs: map[string]any{"cidr": set.CIDR, "region": set.Region}})
	add(Resource{LogicalID: "gateway", Kind: KindGateway, DependsOn: []string{"network"}})
	add(Resource{LogicalID: "fw.set", Kind: KindFWSet, DependsOn: []string{"network"}, Attrs: map[string]any{"cidr": set.CIDR, "allowCIDRs": set.AllowCIDRs}})
	add(Resource{LogicalID: "sshkey", Kind: KindSSHKey, DependsOn: []string{"container"}, Attrs: map[string]any{"name": set.SSHKey.Name, "publicKey": set.SSHKey.PublicKey}})
	cidr, err := netip.ParsePrefix(set.CIDR)
	if err != nil {
		return nil, err
	}
	prefixes, err := netcalc.SplitForZones(cidr, 8)
	if err != nil {
		return nil, err
	}
	zoneSet := map[string]struct{}{}
	subnetCIDR := map[string]string{}
	for _, g := range set.InstanceGroups {
		if groupFilter != "" && g.Name != groupFilter {
			continue
		}
		if g.Resolved == nil {
			return nil, fmt.Errorf("group %q not resolved", g.Name)
		}
		zones := g.Resolved.Zones
		for i, z := range zones {
			zoneSet[z] = struct{}{}
			if i < len(prefixes) {
				subnetCIDR[z] = prefixes[i].String()
			}
		}
		add(Resource{LogicalID: FWGroupLogicalID(g.Name), Kind: KindFWGroup, Group: g.Name, DependsOn: []string{"fw.set", "network"}, Attrs: groupAttrs(g, set)})
		for n := 1; n <= g.Count; n++ {
			zone := zones[(n-1)%len(zones)]
			lid := NodeLogicalID(g.Name, n)
			attrs := groupAttrs(g, set)
			attrs["zone"] = zone
			attrs["index"] = n
			attrs["machineType"] = g.Resolved.MachineType
			attrs["imageId"] = g.Resolved.ImageRef.ID
			if g.Resolved.ImageRef.Project != "" {
				attrs["imageProject"] = g.Resolved.ImageRef.Project
			}
			if g.Resolved.ImageRef.Family != "" {
				attrs["imageFamily"] = g.Resolved.ImageRef.Family
			}
			if g.Resolved.ImageRef.Publisher != "" {
				attrs["imagePublisher"] = g.Resolved.ImageRef.Publisher
			}
			if g.Resolved.ImageRef.Offer != "" {
				attrs["imageOffer"] = g.Resolved.ImageRef.Offer
			}
			if g.Resolved.ImageRef.SKU != "" {
				attrs["imageSku"] = g.Resolved.ImageRef.SKU
			}
			if g.Resolved.ImageRef.SSHUser != "" {
				attrs["sshUser"] = g.Resolved.ImageRef.SSHUser
			}
			rootGiB := g.Storage.RootGiB
			if rootGiB <= 0 {
				rootGiB = 128
			}
			attrs["rootGiB"] = rootGiB
			if g.Resolved.RootDisk.Type != "" {
				attrs["rootDiskType"] = g.Resolved.RootDisk.Type
			}
			if g.Resolved.RootDisk.IOPS > 0 {
				attrs["rootIOPS"] = g.Resolved.RootDisk.IOPS
			}
			if g.Resolved.RootDisk.Throughput > 0 {
				attrs["rootThroughput"] = g.Resolved.RootDisk.Throughput
			}
			if g.Storage.DataDisks.Count > 0 {
				attrs["dataDiskCount"] = g.Storage.DataDisks.Count
				attrs["dataDiskSizeGiB"] = g.Storage.DataDisks.SizeGiB
				if g.Resolved.DataDisk != nil {
					attrs["dataDiskType"] = g.Resolved.DataDisk.Type
					if g.Resolved.DataDisk.IOPS > 0 {
						attrs["dataDiskIOPS"] = g.Resolved.DataDisk.IOPS
					}
					if g.Resolved.DataDisk.Throughput > 0 {
						attrs["dataDiskThroughput"] = g.Resolved.DataDisk.Throughput
					}
				}
			}
			attrs["sshPublicKey"] = set.SSHKey.PublicKey
			attrs["sshKeyName"] = set.SSHKey.Name
			add(Resource{LogicalID: lid, Kind: KindNode, Group: g.Name, DependsOn: []string{"network", "routes", SubnetLogicalID(zone), FWGroupLogicalID(g.Name), "sshkey"}, Attrs: attrs})
		}
	}
	zones := make([]string, 0, len(zoneSet))
	for z := range zoneSet {
		zones = append(zones, z)
	}
	sort.Strings(zones)
	routeDeps := []string{"gateway", "network"}
	for _, z := range zones {
		attrs := map[string]any{"zone": z}
		if c, ok := subnetCIDR[z]; ok {
			attrs["cidr"] = c
		}
		subID := SubnetLogicalID(z)
		add(Resource{LogicalID: subID, Kind: KindSubnet, DependsOn: []string{"network"}, Attrs: attrs})
		routeDeps = append(routeDeps, subID)
	}
	add(Resource{LogicalID: "routes", Kind: KindRoutes, DependsOn: routeDeps})
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind == out[j].Kind {
			return out[i].LogicalID < out[j].LogicalID
		}
		return kindOrder(out[i].Kind) < kindOrder(out[j].Kind)
	})
	return out, nil
}

func groupAttrs(g spec.InstanceGroup, set *spec.ResourceSet) map[string]any {
	return map[string]any{"group": g.Name, "set": set.Name, "cidr": set.CIDR, "ports": g.Ports, "allowCIDRs": set.AllowCIDRs}
}

func kindOrder(k string) int {
	order := []string{KindContainer, KindNetwork, KindGateway, KindRoutes, KindSubnet, KindFWSet, KindFWGroup, KindSSHKey, KindNode, KindDisk}
	for i, kind := range order {
		if k == kind {
			return i
		}
	}
	return len(order)
}
