// SPDX-License-Identifier: GPL-3.0-only

//go:build e2e

package e2e

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/set"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/internal/tags"

	_ "github.com/mminichino/nimbus/test/fakes"
)

// AssertInventoryMatchesState checks cloud inventory vs ready state records (F1 hook).
func AssertInventoryMatchesState(t *testing.T, stateDir, fakeStore, setName string) {
	t.Helper()
	ctx := context.Background()
	t.Setenv("NIMBUS_FAKE_STORE", fakeStore)

	store, err := state.Open(ctx, state.OpenOptions{Dir: stateDir, ReadOnly: true})
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	rs, _, err := set.Load(ctx, store, setName)
	require.NoError(t, err)

	records, err := state.ListResourceRecords(ctx, store, setName)
	require.NoError(t, err)

	stateIDs := map[string]struct{}{}
	for _, rec := range records {
		if rec.Status != state.StatusReady || rec.CloudID == "" {
			continue
		}
		stateIDs[rec.CloudID] = struct{}{}
	}

	cloud, err := provider.Get("fake", provider.CloudContext{Region: rs.Region})
	require.NoError(t, err)

	items, err := cloud.Inventory().FindByTag(ctx, tags.KeySetID, rs.ID)
	require.NoError(t, err)

	invIDs := map[string]struct{}{}
	for _, it := range items {
		invIDs[it.CloudID] = struct{}{}
	}

	require.Equal(t, stateIDs, invIDs, "inventory must match ready state cloud IDs")
}
