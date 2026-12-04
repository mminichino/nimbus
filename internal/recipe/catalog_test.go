// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/profile"
	"github.com/mminichino/nimbus/internal/state"
)

func TestResolveBundleFromBuiltinProfile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	cat := NewCatalog(s)
	p, err := profile.LoadBuiltin("base")
	require.NoError(t, err)
	b, hash, err := cat.ResolveBundle(ctx, ResolveInput{
		RunID: "test-run", Profile: p,
		Node: NodeContext{SetName: "demo", Name: "app-1"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, hash)
	require.NoError(t, ValidateBundle(b))
	require.Len(t, b.Recipes, 1)
	require.Equal(t, "base", b.Recipes[0].Metadata.Name)
}
