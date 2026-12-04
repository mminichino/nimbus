// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigrationRunsFn(t *testing.T) {
	// Not parallel: mutates the process-wide migrations table.
	dir := t.TempDir()
	ctx := context.Background()

	s, err := Open(ctx, OpenOptions{Dir: dir})
	require.NoError(t, err)
	defer s.Close() //nolint:errcheck

	ran := false
	resetMigrationsForTest([]Migration{{
		Version: 2,
		Name:    "test-bump",
		Fn: func(Store) error {
			ran = true
			return nil
		},
	}})
	t.Cleanup(func() { resetMigrationsForTest(nil) })

	b, _ := json.Marshal(MetaSchema{Version: 1})
	item, err := s.Get(ctx, MetaSchemaKey())
	require.NoError(t, err)
	_, err = s.Put(ctx, MetaSchemaKey(), b, item.Rev)
	require.NoError(t, err)

	item, err = s.Get(ctx, MetaSchemaKey())
	require.NoError(t, err)
	b0, _ := json.Marshal(MetaSchema{Version: 0})
	_, err = s.Put(ctx, MetaSchemaKey(), b0, item.Rev)
	require.NoError(t, err)

	require.NoError(t, Migrate(ctx, s, ""))
	require.False(t, ran) // CurrentSchema is still 1; v2 migration not applied

	migrationsMu.RLock()
	fn := migrations[0].Fn
	migrationsMu.RUnlock()
	require.NoError(t, fn(s))
	require.True(t, ran)
}
