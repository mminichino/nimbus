// SPDX-License-Identifier: GPL-3.0-only
package exec

import (
	"fmt"
	"sort"

	"github.com/mminichino/nimbus/internal/plan"
)

func topoOrder(resources []plan.Resource, reverse bool) ([]plan.Resource, error) {
	byID := map[string]plan.Resource{}
	for _, r := range resources {
		byID[r.LogicalID] = r
	}
	inDeg := map[string]int{}
	children := map[string][]string{}
	for id := range byID {
		inDeg[id] = 0
	}
	for _, r := range resources {
		for _, dep := range r.DependsOn {
			if _, ok := byID[dep]; !ok {
				continue
			}
			children[dep] = append(children[dep], r.LogicalID)
			inDeg[r.LogicalID]++
		}
	}
	var queue []string
	for id, d := range inDeg {
		if d == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	var order []string
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		nxt := children[id]
		sort.Strings(nxt)
		for _, c := range nxt {
			inDeg[c]--
			if inDeg[c] == 0 {
				queue = append(queue, c)
			}
		}
		sort.Strings(queue)
	}
	if len(order) != len(resources) {
		return nil, fmt.Errorf("dependency cycle")
	}
	if reverse {
		for i, j := 0, len(order)-1; i < j; i, j = i+1, j-1 {
			order[i], order[j] = order[j], order[i]
		}
	}
	out := make([]plan.Resource, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, nil
}
