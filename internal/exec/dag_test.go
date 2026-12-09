// SPDX-License-Identifier: GPL-3.0-only

package exec

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/plan"
)

func topoOrder(t *testing.T, d *execDAG) map[string]int {
	t.Helper()
	order := map[string]int{}
	inDeg := make(map[string]int, len(d.inDeg))
	var ready []string
	for id, deg := range d.inDeg {
		inDeg[id] = deg
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	seq := 0
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		seq++
		order[id] = seq
		for _, ch := range d.children[id] {
			inDeg[ch]--
			if inDeg[ch] == 0 {
				ready = append(ready, ch)
			}
		}
	}
	require.Equal(t, len(d.byID), len(order))
	return order
}

func TestBuildExecDAGCreateOrder(t *testing.T) {
	resources := []plan.Resource{
		{LogicalID: "node/cb-01", Kind: plan.KindNode, DependsOn: []string{"routes", "subnet/a"}},
		{LogicalID: "routes", Kind: plan.KindRoutes, DependsOn: []string{"gateway", "subnet/a"}},
		{LogicalID: "subnet/a", Kind: plan.KindSubnet, DependsOn: []string{"network"}},
		{LogicalID: "gateway", Kind: plan.KindGateway, DependsOn: []string{"network"}},
		{LogicalID: "network", Kind: plan.KindNetwork},
	}

	d, err := buildExecDAG(resources, false)
	require.NoError(t, err)
	order := topoOrder(t, d)
	require.Less(t, order["network"], order["subnet/a"])
	require.Less(t, order["network"], order["gateway"])
	require.Less(t, order["subnet/a"], order["routes"])
	require.Less(t, order["gateway"], order["routes"])
	require.Less(t, order["routes"], order["node/cb-01"])
}

func TestBuildExecDAGDestroyOrder(t *testing.T) {
	resources := []plan.Resource{
		{LogicalID: "network", Kind: plan.KindNetwork},
		{LogicalID: "subnet/a", Kind: plan.KindSubnet},
		{LogicalID: "fw.group/cb", Kind: plan.KindFWGroup},
		{LogicalID: "node/cb-01", Kind: plan.KindNode},
	}

	d, err := buildExecDAG(resources, true)
	require.NoError(t, err)
	order := topoOrder(t, d)
	require.Less(t, order["node/cb-01"], order["fw.group/cb"])
	require.Less(t, order["node/cb-01"], order["subnet/a"])
	require.Less(t, order["subnet/a"], order["network"])
}
