// SPDX-License-Identifier: GPL-3.0-only

package bootstrap

import (
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

// SetSnapshot holds the full cluster context built from a ResourceSet and its NodeRecords.
type SetSnapshot struct {
	Set    recipe.SetContext
	Nodes  []recipe.NodeContext
	Groups map[string]recipe.GroupContext
	ByName map[string]recipe.NodeContext
}

// BuildSetSnapshot builds the ordered cluster-wide NodeContext list and Groups map.
// Nodes are ordered by group order in set.InstanceGroups, then by node index within the group.
func BuildSetSnapshot(set *spec.ResourceSet, records []state.NodeRecord) SetSnapshot {
	setCtx := recipe.SetContext{
		Name:   set.Name,
		ID:     set.ID,
		Cloud:  string(set.Cloud),
		Region: set.Region,
		CIDR:   set.CIDR,
		Tags:   set.Tags,
		Vars:   set.Vars,
	}

	byGroup := map[string][]state.NodeRecord{}
	for _, rec := range records {
		g := rec.Group
		if g == "" {
			g = guessGroup(set, rec.Name)
		}
		byGroup[g] = append(byGroup[g], rec)
	}

	groups := make(map[string]recipe.GroupContext, len(set.InstanceGroups))
	byName := make(map[string]recipe.NodeContext, len(records))
	var allNodes []recipe.NodeContext

	globalIdx := 0
	for _, g := range set.InstanceGroups {
		recs := byGroup[g.Name]
		sortNodesInGroup(recs, g.Name)

		mergedVars := mergedGroupVars(set, g)
		prof := g.Profile
		if prof == "" {
			prof = set.Profile
		}
		if prof == "" {
			prof = "base"
		}

		groupNodes := make([]recipe.NodeContext, 0, len(recs))
		for idx, rec := range recs {
			nc := recipe.NodeContext{
				SetName:     set.Name,
				Group:       g.Name,
				Name:        rec.Name,
				Index:       idx,
				GlobalIndex: globalIdx,
				InstanceID:  rec.InstanceID,
				PrivateIP:   rec.PrivateIP,
				PublicIP:    rec.PublicIP,
				Zone:        rec.Zone,
				Shape: recipe.NodeShape{
					CPU:       g.Shape.CPU,
					MemoryGiB: g.Shape.MemoryGiB,
				},
				Vars:  mergedVars,
				Disks: diskManifest(set, g.Name, rec.Name),
				Facts: rec.Facts,
			}
			groupNodes = append(groupNodes, nc)
			allNodes = append(allNodes, nc)
			byName[nc.Name] = nc
			globalIdx++
		}

		var first *recipe.NodeContext
		if len(groupNodes) > 0 {
			cp := groupNodes[0]
			first = &cp
		}
		groups[g.Name] = recipe.GroupContext{
			Name:    g.Name,
			Count:   g.Count,
			Profile: prof,
			Vars:    mergedVars,
			Nodes:   groupNodes,
			First:   first,
		}
	}

	return SetSnapshot{
		Set:    setCtx,
		Nodes:  allNodes,
		Groups: groups,
		ByName: byName,
	}
}

func sortNodesInGroup(recs []state.NodeRecord, groupName string) {
	sort.Slice(recs, func(i, j int) bool {
		ni, oki := trailingNodeIndex(recs[i].Name, groupName)
		nj, okj := trailingNodeIndex(recs[j].Name, groupName)
		if oki && okj && ni != nj {
			return ni < nj
		}
		return recs[i].Name < recs[j].Name
	})
}

func trailingNodeIndex(nodeName, groupName string) (int, bool) {
	trimmed := strings.TrimPrefix(nodeName, groupName+"-")
	if idx := strings.LastIndex(trimmed, "-"); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	n, err := strconv.Atoi(trimmed)
	return n, err == nil
}

func mergedGroupVars(set *spec.ResourceSet, g spec.InstanceGroup) map[string]any {
	out := map[string]any{}
	maps.Copy(out, set.Vars)
	maps.Copy(out, g.Vars)
	return out
}
