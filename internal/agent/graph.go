// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"fmt"
	"sort"

	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// BuildGraph merges explicit requires and auto-edges, then topo-sorts.
func BuildGraph(resources []Resource) ([]Resource, error) {
	if len(resources) == 0 {
		return nil, nil
	}
	byKey := map[string]Resource{}
	for _, r := range resources {
		k := refKeyString(r.Recipe(), r.ID())
		if _, dup := byKey[k]; dup {
			return nil, fmt.Errorf("duplicate resource %s", k)
		}
		byKey[k] = r
	}

	// prereqs[node] = resources that must run before node.
	prereqs := map[string]map[string]struct{}{}
	for k := range byKey {
		prereqs[k] = map[string]struct{}{}
	}

	addPrereq := func(node, pre string) error {
		if node == pre {
			return fmt.Errorf("cycle: resource %q depends on itself", node)
		}
		prereqs[node][pre] = struct{}{}
		return nil
	}

	peers := make([]peer.Info, len(resources))
	for i, r := range resources {
		peers[i] = peer.Info{Kind: r.Kind(), ID: r.ID(), Recipe: r.Recipe()}
	}
	for _, r := range resources {
		self := refKeyString(r.Recipe(), r.ID())
		refs := append([]recipe.Ref{}, r.Requires()...)
		for _, ref := range r.AutoEdges(peers) {
			refs = append(refs, ref)
		}
		for _, ref := range refs {
			target := refKeyString(ref.Recipe, ref.ID)
			if ref.Recipe == "" {
				target = refKeyString(r.Recipe(), ref.ID)
			}
			if _, ok := byKey[target]; !ok {
				return nil, fmt.Errorf("resource %q requires unknown %q", self, target)
			}
			if err := addPrereq(self, target); err != nil {
				return nil, err
			}
		}
	}

	// Build reverse adjacency: pre -> dependents.
	dependents := map[string][]string{}
	indeg := map[string]int{}
	for k := range byKey {
		indeg[k] = len(prereqs[k])
	}
	for node, pres := range prereqs {
		for pre := range pres {
			dependents[pre] = append(dependents[pre], node)
		}
	}

	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	queue := []string{}
	for _, k := range keys {
		if indeg[k] == 0 {
			queue = append(queue, k)
		}
	}
	sort.Strings(queue)

	order := []string{}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		order = append(order, n)
		for _, dep := range dependents[n] {
			indeg[dep]--
			if indeg[dep] == 0 {
				queue = append(queue, dep)
			}
		}
		sort.Strings(queue)
	}
	if len(order) != len(byKey) {
		return nil, fmt.Errorf("dependency cycle detected among resources")
	}

	out := make([]Resource, len(order))
	for i, k := range order {
		out[i] = byKey[k]
	}
	return out, nil
}

func refKeyString(recipeName, id string) string {
	if recipeName == "" {
		return id
	}
	return recipeName + "/" + id
}

// ResolveRef finds a ref target within the same recipe when recipe is empty.
func ResolveRef(r recipe.Ref, defaultRecipe string) recipe.Ref {
	if r.Recipe == "" {
		r.Recipe = defaultRecipe
	}
	return r
}