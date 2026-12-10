// SPDX-License-Identifier: GPL-3.0-only

package exec

import (
	"fmt"
	"sort"

	"github.com/mminichino/nimbus/internal/plan"
)

type execDAG struct {
	byID     map[string]plan.Resource
	children map[string][]string
	inDeg    map[string]int
}

func buildExecDAG(resources []plan.Resource, reverse bool) (*execDAG, error) {
	byID := make(map[string]plan.Resource, len(resources))
	for _, r := range resources {
		byID[r.LogicalID] = r
	}

	// Build normalized forward edges (prereq -> dependent).
	fwdDeps := make(map[string]map[string]struct{}, len(resources))
	for _, r := range resources {
		if fwdDeps[r.LogicalID] == nil {
			fwdDeps[r.LogicalID] = map[string]struct{}{}
		}
		for _, dep := range r.DependsOn {
			if _, ok := byID[dep]; ok && dep != r.LogicalID {
				fwdDeps[r.LogicalID][dep] = struct{}{}
			}
		}
	}

	// When deleting resources that lack explicit DependsOn (for example,
	// adopted orphans or deleted scale-in nodes), add implicit kind-layer edges
	// so higher-layer resources (nodes/disks) always delete before networking/container.
	if reverse {
		for _, r := range resources {
			if len(fwdDeps[r.LogicalID]) > 0 {
				continue
			}
			rk := destroyKindRank(r.Kind)
			for _, other := range resources {
				if other.LogicalID == r.LogicalID {
					continue
				}
				if destroyKindRank(other.Kind) < rk {
					fwdDeps[r.LogicalID][other.LogicalID] = struct{}{}
				}
			}
		}
	}

	children := make(map[string][]string, len(resources))
	inDeg := make(map[string]int, len(resources))
	for id := range byID {
		inDeg[id] = 0
	}

	for id, deps := range fwdDeps {
		for dep := range deps {
			if reverse {
				// Dependent (id) must finish before prereq (dep).
				children[id] = append(children[id], dep)
				inDeg[dep]++
			} else {
				// Prereq (dep) must finish before dependent (id).
				children[dep] = append(children[dep], id)
				inDeg[id]++
			}
		}
	}
	for id := range children {
		sort.Strings(children[id])
	}

	// Cycle check using Kahn's algorithm on a copy of inDeg.
	checkIn := make(map[string]int, len(inDeg))
	var queue []string
	for id, d := range inDeg {
		checkIn[id] = d
		if d == 0 {
			queue = append(queue, id)
		}
	}
	visited := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		visited++
		for _, c := range children[id] {
			checkIn[c]--
			if checkIn[c] == 0 {
				queue = append(queue, c)
			}
		}
	}
	if visited != len(byID) {
		return nil, fmt.Errorf("dependency cycle")
	}

	return &execDAG{byID: byID, children: children, inDeg: inDeg}, nil
}

func destroyKindRank(kind string) int {
	switch kind {
	case plan.KindContainer:
		return 0
	case plan.KindNetwork:
		return 1
	case plan.KindGateway, plan.KindSubnet, plan.KindFWSet, plan.KindSSHKey:
		return 2
	case plan.KindRoutes, plan.KindFWGroup:
		return 3
	case plan.KindNode:
		return 4
	case plan.KindDisk:
		return 5
	default:
		return 4
	}
}
