// SPDX-License-Identifier: GPL-3.0-only

package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecipeProfileListSmoke(t *testing.T) {
	dir := t.TempDir()
	require.Equal(t, 0, runRoot(t, []string{"nimbus", "--state-dir", dir, "-o", "json", "recipe", "list"}))
	require.Equal(t, 0, runRoot(t, []string{"nimbus", "--state-dir", dir, "-o", "json", "profile", "list"}))
	require.Equal(t, 0, runRoot(t, []string{"nimbus", "--state-dir", dir, "profile", "show", "general-db", "--yaml"}))
}
