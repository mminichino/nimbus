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

func TestResolveBundlePreservesIncludedRecipeAPIVersion(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	v2Recipe := `apiVersion: nimbus.dev/v1alpha2
kind: NodeRecipe
metadata:
  name: custom-v2
  version: 1.0.0
spec:
  include:
    - base@^0.1
  resources:
    - id: check-linux
      type: assert
      with:
        that: eq .facts.os.family "debian"
`
	cat := NewCatalog(s).WithSourceResolver(func(_ context.Context, ref string) ([]byte, error) {
		if ref == "sandbox:custom-v2@^1.0" {
			return []byte(v2Recipe), nil
		}
		return nil, nil
	})

	p, err := profile.LoadProfile([]byte(`apiVersion: nimbus.dev/v1alpha2
kind: Profile
metadata:
  name: test-prof
  version: 1.0.0
spec:
  recipes:
    - name: sandbox:custom-v2
      version: ^1.0
`))
	require.NoError(t, err)
	b, _, err := cat.ResolveBundle(ctx, ResolveInput{
		RunID: "test-mixed", Profile: p,
		Node: NodeContext{SetName: "demo", Name: "cb-01"},
	})
	require.NoError(t, err)
	require.NoError(t, ValidateBundle(b))
	require.Len(t, b.Recipes, 2)
	require.Equal(t, "base", b.Recipes[0].Metadata.Name)
	require.Equal(t, APIVersionV1Alpha1, b.Recipes[0].APIVersion)
	require.Equal(t, "custom-v2", b.Recipes[1].Metadata.Name)
	require.Equal(t, APIVersionV1Alpha2, b.Recipes[1].APIVersion)
}
