// SPDX-License-Identifier: GPL-3.0-only

// Package conformance exercises Foundation/Compute/Inventory against a mutable cloud.
package conformance

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/tags"
)

// Run exercises create/describe/inventory/delete for foundation and compute.
func Run(t *testing.T, cloud provider.Cloud) {
	t.Helper()
	ctx := context.Background()
	setID := "conformance-set-id"
	setTags := tags.Identity("demo", setID, "web", "")

	net, err := cloud.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "network", Kind: plan.KindNetwork, CloudName: "nb-demo-vpc",
		Region: "us-east-1", Tags: setTags, Attrs: map[string]any{"cidr": "10.0.0.0/16"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, net.CloudID)
	t.Cleanup(func() { _ = cloud.Foundation().Delete(context.Background(), net.CloudID, plan.KindNetwork) })

	sub, err := cloud.Foundation().Create(ctx, provider.FoundationCreateRequest{
		LogicalID: "subnet/us-east-1a", Kind: plan.KindSubnet, CloudName: "nb-demo-sub-a",
		Region: "us-east-1", Tags: setTags, Attrs: map[string]any{"zone": "us-east-1a", "cidr": "10.0.1.0/24"},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = cloud.Foundation().Delete(context.Background(), sub.CloudID, plan.KindSubnet) })

	_, err = cloud.Foundation().Describe(ctx, net.CloudID, plan.KindNetwork)
	require.NoError(t, err)

	node, err := cloud.Compute().Create(ctx, provider.ComputeCreateRequest{
		LogicalID: "node/web-01", Kind: plan.KindNode, CloudName: "nb-demo-web-01",
		Region: "us-east-1", Zone: "us-east-1a", Tags: setTags,
		Attrs: map[string]any{"group": "web", "zone": "us-east-1a"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, node.PublicIP)
	t.Cleanup(func() { _ = cloud.Compute().Delete(context.Background(), node.CloudID) })

	items, err := cloud.Inventory().FindByTag(ctx, tags.KeySetID, setID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(items), 3)

	require.NoError(t, cloud.Compute().Delete(ctx, node.CloudID))
	require.NoError(t, cloud.Foundation().Delete(ctx, sub.CloudID, plan.KindSubnet))
	require.NoError(t, cloud.Foundation().Delete(ctx, net.CloudID, plan.KindNetwork))

	items, err = cloud.Inventory().FindByTag(ctx, tags.KeySetID, setID)
	require.NoError(t, err)
	require.Empty(t, items)
}
