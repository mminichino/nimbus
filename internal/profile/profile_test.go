// SPDX-License-Identifier: GPL-3.0-only

package profile

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/state"
)

func TestBuiltinProfilesValid(t *testing.T) {
	names, err := ListBuiltinNames()
	require.NoError(t, err)
	require.Contains(t, names, "base")
	require.Contains(t, names, "general-app")
	for _, n := range names {
		p, err := LoadBuiltin(n)
		require.NoError(t, err)
		require.NoError(t, ValidateProfile(p))
	}
}

func TestImportExportProfile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	st := NewStore(s)
	raw := []byte(`apiVersion: nimbus.dev/v1alpha1
kind: Profile
metadata:
  name: app-node
  description: test
spec:
  recipes:
    - base
    - name: swappiness-low
  vars:
    mountRoot: /data
`)
	p, err := st.Import(ctx, raw, false)
	require.NoError(t, err)
	require.Equal(t, "app-node", p.Metadata.Name)

	out, err := st.Export(ctx, "app-node")
	require.NoError(t, err)
	require.Contains(t, string(out), "app-node")

	_, err = st.Import(ctx, raw, false)
	require.Error(t, err)
	_, err = st.Import(ctx, raw, true)
	require.NoError(t, err)
}
