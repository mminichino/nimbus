// SPDX-License-Identifier: GPL-3.0-only

package bootstrap

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

func TestBuildSetSnapshot_ThreePlusFourNodes(t *testing.T) {
	set := &spec.ResourceSet{
		Name:   "shop",
		ID:     "set-123",
		Cloud:  spec.CloudAWS,
		Region: "us-east-2",
		CIDR:   "10.0.0.0/16",
		Vars:   map[string]any{"dataPath": "/data", "shared": "from-set"},
		InstanceGroups: []spec.InstanceGroup{
			{
				Name:    "db",
				Count:   3,
				Profile: "base",
				Shape:   spec.Shape{CPU: 8, MemoryGiB: 32},
				Vars:    map[string]any{"services": []string{"data", "index"}, "shared": "from-db"},
			},
			{
				Name:    "app",
				Count:   4,
				Profile: "general-app",
				Shape:   spec.Shape{CPU: 4, MemoryGiB: 16},
				Vars:    map[string]any{"port": 8080},
			},
		},
	}

	// Deliberately provide records out of order to test sorting by set group order + index.
	records := []state.NodeRecord{
		{Name: "app-2", Group: "app", PrivateIP: "10.0.2.12", Zone: "us-east-2c"},
		{Name: "db-2", Group: "db", PrivateIP: "10.0.1.12", Zone: "us-east-2c"},
		{Name: "app-0", Group: "app", PrivateIP: "10.0.2.10", Zone: "us-east-2a"},
		{Name: "db-0", Group: "db", PrivateIP: "10.0.1.10", Zone: "us-east-2a", InstanceID: "i-db0"},
		{Name: "app-3", Group: "app", PrivateIP: "10.0.2.13", Zone: "us-east-2a"},
		{Name: "db-1", Group: "db", PrivateIP: "10.0.1.11", Zone: "us-east-2b"},
		{Name: "app-1", Group: "app", PrivateIP: "10.0.2.11", Zone: "us-east-2b"},
	}

	snap := BuildSetSnapshot(set, records)
	require.Len(t, snap.Nodes, 7)

	wantOrder := []string{"db-0", "db-1", "db-2", "app-0", "app-1", "app-2", "app-3"}
	for i, wantName := range wantOrder {
		require.Equal(t, wantName, snap.Nodes[i].Name)
		require.Equal(t, i, snap.Nodes[i].GlobalIndex)
	}
	require.Equal(t, 0, snap.ByName["db-0"].Index)
	require.Equal(t, 2, snap.ByName["db-2"].Index)
	require.Equal(t, 0, snap.ByName["app-0"].Index)
	require.Equal(t, 3, snap.ByName["app-3"].Index)

	// Group vars override set vars.
	require.Equal(t, "from-db", snap.ByName["db-0"].Vars["shared"])
	require.Equal(t, "/data", snap.ByName["db-0"].Vars["dataPath"])
	require.Equal(t, "from-set", snap.ByName["app-0"].Vars["shared"])
	require.Equal(t, 8080, snap.ByName["app-0"].Vars["port"])

	// Groups map has first node.
	require.NotNil(t, snap.Groups["db"].First)
	require.Equal(t, "db-0", snap.Groups["db"].First.Name)
	require.NotNil(t, snap.Groups["app"].First)
	require.Equal(t, "app-0", snap.Groups["app"].First.Name)
	require.Equal(t, 8, snap.ByName["db-0"].Shape.CPU)
	require.Equal(t, "i-db0", snap.ByName["db-0"].InstanceID)

	// groupVars returns group-level vars.
	gv := groupVars(set, "app")
	require.Equal(t, 8080, gv["port"])
}
