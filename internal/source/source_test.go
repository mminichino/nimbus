// SPDX-License-Identifier: GPL-3.0-only

package source

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/state"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v failed: %s", args, string(out))
}

func TestSourcesBareRepoConstraintsAmbiguityImmutabilityOffline(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	// Create a working repo with two versions of a recipe, then push to a bare repo.
	work := filepath.Join(tmp, "work")
	bare := filepath.Join(tmp, "bare.git")
	require.NoError(t, os.MkdirAll(work, 0o755))
	require.NoError(t, os.MkdirAll(bare, 0o755))
	runGit(t, bare, "init", "--bare", "--template=")
	runGit(t, work, "init", "-b", "main", "--template=")

	writeRecipe := func(root, name, ver, desc string) {
		p := filepath.Join(root, "recipes", name, ver, "recipe.yaml")
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		body := "apiVersion: nimbus.dev/v1alpha2\nkind: NodeRecipe\nmetadata:\n  name: " + name + "\n  version: " + ver + "\n  description: " + desc + "\nspec:\n  resources:\n    - id: ok\n      type: assert\n      with:\n        that: eq 1 1\n"
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}

	writeRecipe(work, "db-prep", "1.0.0", "v1.0.0")
	writeRecipe(work, "db-prep", "1.2.0", "v1.2.0")
	writeRecipe(work, "db-prep", "2.0.0", "v2.0.0")

	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-m", "initial")
	runGit(t, work, "tag", "v1")
	runGit(t, work, "remote", "add", "origin", bare)
	runGit(t, work, "push", "origin", "main")

	// ValidateDir succeeds cleanly.
	require.NoError(t, ValidateDir(work, "v1"))

	// Open state and register bare repo as source "ops".
	st, err := state.Open(ctx, state.OpenOptions{Dir: filepath.Join(tmp, "state")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	mgr := NewManager(st)
	mgr.CacheRoot = filepath.Join(tmp, "cache")

	rec, err := mgr.Add(ctx, "ops", "file://"+bare, "main", "", nil)
	require.NoError(t, err)
	require.Len(t, rec.PinnedSHA, 40)

	// Constraint ^1.0 resolves to 1.2.0 (not 2.0.0).
	item, err := mgr.Resolve(ctx, ParseRef("ops:db-prep@^1.0"), KindItemRecipe)
	require.NoError(t, err)
	require.Equal(t, "1.2.0", item.Version)
	require.Equal(t, rec.PinnedSHA, item.SourceSHA)

	// Unpinned warns and resolves to highest (2.0.0).
	itemUnpinned, err := mgr.Resolve(ctx, ParseRef("ops:db-prep"), KindItemRecipe)
	require.NoError(t, err)
	require.Equal(t, "2.0.0", itemUnpinned.Version)
	require.NotEmpty(t, itemUnpinned.Warning)

	// Offline cache fallback: delete bare repo, Update uses cached SHA and warns.
	require.NoError(t, os.RemoveAll(bare))
	_, warn, err := mgr.Update(ctx, "ops", "")
	require.NoError(t, err)
	require.Contains(t, warn, "using cached SHA")

	// Ambiguity: add a second local source with the same item name.
	local2 := filepath.Join(tmp, "local2")
	writeRecipe(local2, "db-prep", "1.0.0", "dup")
	_, err = mgr.Add(ctx, "dev", local2, "", "", nil)
	require.NoError(t, err)
	_, err = mgr.Resolve(ctx, ParseRef("db-prep@^1.0"), KindItemRecipe)
	require.ErrorContains(t, err, "ambiguous")
	require.ErrorContains(t, err, "ops")
	require.ErrorContains(t, err, "dev")

	// Immutability check fails if an existing version is modified after base ref.
	writeRecipe(work, "db-prep", "1.0.0", "tampered")
	err = ValidateDir(work, "v1")
	require.ErrorContains(t, err, "immutable")
	require.ErrorContains(t, err, "recipes/db-prep/1.0.0")
}

func TestValidateExamplesSourceRepo(t *testing.T) {
	require.NoError(t, ValidateDir(filepath.Join("..", "..", "examples", "nimbus-recipes"), ""))
}
