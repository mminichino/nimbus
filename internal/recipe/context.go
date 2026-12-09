// SPDX-License-Identifier: GPL-3.0-only

package recipe

import "maps"

// TemplateContext builds the full v1alpha2 template context map for an agent run.
func TemplateContext(
	b Bundle,
	liveFacts map[string]any,
	secrets map[string]string,
	results map[string]ResourceResult,
	changed map[string]bool,
) map[string]any {
	params := map[string]any{}
	maps.Copy(params, b.Vars)
	maps.Copy(params, b.Params)

	vars := map[string]any{}
	maps.Copy(vars, params)

	secMap := map[string]any{}
	for k, v := range secrets {
		secMap[k] = v
	}

	resMap := map[string]any{}
	for k, r := range results {
		resMap[k] = resourceResultToMap(r)
	}

	chgMap := map[string]bool{}
	maps.Copy(chgMap, changed)

	nodeMap := NodeContextToMap(b.Node)
	if liveFacts != nil && len(b.Node.Facts) == 0 {
		nodeMap["facts"] = liveFacts
	}

	nodesList := make([]map[string]any, 0, len(b.Nodes))
	for _, n := range b.Nodes {
		nodesList = append(nodesList, NodeContextToMap(n))
	}

	groupsMap := make(map[string]any, len(b.Groups))
	for name, g := range b.Groups {
		groupsMap[name] = groupContextToMap(g)
	}

	targetsList := make([]map[string]any, 0, len(b.Targets))
	for _, n := range b.Targets {
		targetsList = append(targetsList, NodeContextToMap(n))
	}

	othersList := make([]map[string]any, 0, len(b.Others))
	for _, n := range b.Others {
		othersList = append(othersList, NodeContextToMap(n))
	}

	removedList := make([]map[string]any, 0, len(b.Removed))
	for _, n := range b.Removed {
		removedList = append(removedList, NodeContextToMap(n))
	}

	var primaryMap map[string]any
	if b.Primary != nil {
		primaryMap = NodeContextToMap(*b.Primary)
	} else {
		primaryMap = map[string]any{}
	}

	stepsMap := make(map[string]any, len(b.Steps))
	for stepID, so := range b.Steps {
		sNodes := make([]map[string]any, 0, len(so.Nodes))
		for _, sn := range so.Nodes {
			sRes := make(map[string]any, len(sn.Results))
			for rk, rv := range sn.Results {
				sRes[rk] = resourceResultToMap(rv)
			}
			sNodes = append(sNodes, map[string]any{
				"node":    NodeContextToMap(sn.Node),
				"results": sRes,
			})
		}
		stepsMap[stepID] = map[string]any{
			"nodes": sNodes,
		}
	}

	factsMap := liveFacts
	if factsMap == nil {
		factsMap = map[string]any{}
	}

	setMap := map[string]any{
		"name":   b.Set.Name,
		"id":     b.Set.ID,
		"cloud":  b.Set.Cloud,
		"region": b.Set.Region,
		"cidr":   b.Set.CIDR,
		"tags":   nonNilStringMap(b.Set.Tags),
		"vars":   nonNilAnyMap(b.Set.Vars),
	}

	runMap := map[string]any{
		"id":     b.Run.ID,
		"kind":   b.Run.Kind,
		"recipe": b.Run.Recipe,
		"action": b.Run.Action,
		"step":   b.Run.Step,
	}
	if runMap["id"] == "" {
		runMap["id"] = b.RunID
	}

	return map[string]any{
		"node":    nodeMap,
		"nodes":   nodesList,
		"groups":  groupsMap,
		"targets": targetsList,
		"primary": primaryMap,
		"others":  othersList,
		"removed": removedList,
		"set":     setMap,
		"params":  params,
		"vars":    vars,
		"secrets": secMap,
		"facts":   factsMap,
		"results": resMap,
		"changed": chgMap,
		"steps":   stepsMap,
		"run":     runMap,
		"os":      nestedGet(factsMap, "os"),
	}
}

// NodeContextToMap converts a NodeContext to its template map representation.
func NodeContextToMap(n NodeContext) map[string]any {
	return map[string]any{
		"setName":     n.SetName,
		"group":       n.Group,
		"name":        n.Name,
		"index":       n.Index,
		"globalIndex": n.GlobalIndex,
		"instanceID":  n.InstanceID,
		"privateIP":   n.PrivateIP,
		"publicIP":    n.PublicIP,
		"zone":        n.Zone,
		"shape": map[string]any{
			"cpu":       n.Shape.CPU,
			"memoryGiB": n.Shape.MemoryGiB,
		},
		"vars":    nonNilAnyMap(n.Vars),
		"disks":   nonNilStringMap(n.Disks),
		"facts":   nonNilAnyMap(n.Facts),
		"primary": n.Primary,
	}
}

func groupContextToMap(g GroupContext) map[string]any {
	nodes := make([]map[string]any, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		nodes = append(nodes, NodeContextToMap(n))
	}
	var first map[string]any
	if g.First != nil {
		first = NodeContextToMap(*g.First)
	} else if len(g.Nodes) > 0 {
		first = NodeContextToMap(g.Nodes[0])
	}
	return map[string]any{
		"name":    g.Name,
		"count":   g.Count,
		"profile": g.Profile,
		"vars":    nonNilAnyMap(g.Vars),
		"nodes":   nodes,
		"first":   first,
	}
}

func resourceResultToMap(r ResourceResult) map[string]any {
	return map[string]any{
		"rc":      r.RC,
		"stdout":  r.Stdout,
		"stderr":  r.Stderr,
		"changed": r.Changed,
	}
}

func nonNilAnyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func nonNilStringMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
