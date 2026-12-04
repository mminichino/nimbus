// SPDX-License-Identifier: GPL-3.0-only

package mutation_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/mutation"
)

func TestStorePersistRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.json")

	a := mutation.NewStore("fake")
	a.SetPersistPath(path)
	_, err := a.Foundation().Create(context.Background(), provider.FoundationCreateRequest{
		LogicalID: "network", Kind: plan.KindNetwork,
		Tags: map[string]string{"nimbus-set-id": "set-1"},
	})
	require.NoError(t, err)

	b := mutation.NewStore("fake")
	require.NoError(t, b.LoadFromFile(path))
	items, err := b.Inventory().FindByTag(context.Background(), "nimbus-set-id", "set-1")
	require.NoError(t, err)
	require.Len(t, items, 1)
}
