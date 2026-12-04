// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadBuiltinBase(t *testing.T) {
	r, err := LoadBuiltin("base")
	require.NoError(t, err)
	require.NoError(t, ValidateRecipe(r))
	require.Equal(t, "base", r.Metadata.Name)
}

func TestEvalConditionOSFamily(t *testing.T) {
	env := map[string]any{
		"os": map[string]any{"family": "debian", "major": 12},
	}
	ok, err := EvalCondition(`os.family == "debian" && os.major >= 12`, env)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestAllBuiltinRecipesValid(t *testing.T) {
	names, err := ListBuiltinNames()
	require.NoError(t, err)
	for _, want := range []string{"base", "swappiness-low", "thp-off", "host-firewall-off", "data-disks", "swap-disk"} {
		require.Contains(t, names, want)
	}
	for _, n := range names {
		r, err := LoadBuiltin(n)
		require.NoError(t, err)
		require.NoError(t, ValidateRecipe(r))
	}
}
