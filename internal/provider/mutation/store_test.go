// SPDX-License-Identifier: GPL-3.0-only

package mutation_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/mutation"
)

func TestStoreConcurrentCreate(t *testing.T) {
	s := mutation.NewStore("test")
	const n = 32
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			_, err := s.Compute().Create(context.Background(), provider.ComputeCreateRequest{
				LogicalID: "node/x", Kind: plan.KindNode, Zone: "z1",
				Tags: map[string]string{"nimbus-set-id": "id"},
			})
			require.NoError(t, err)
		}()
	}
	wg.Wait()
	items, err := s.Inventory().FindByTag(context.Background(), "nimbus-set-id", "id")
	require.NoError(t, err)
	require.Len(t, items, n)
}
