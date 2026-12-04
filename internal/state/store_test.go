// SPDX-License-Identifier: GPL-3.0-only

package state_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/state"
)

func openTestStore(t *testing.T) state.Store {
	t.Helper()
	dir := t.TempDir()
	s, err := state.Open(context.Background(), state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestCASConflict(t *testing.T) {
	t.Parallel()
	s := openTestStore(t)
	ctx := context.Background()

	rev, err := s.Put(ctx, "set/demo/spec", []byte(`{"name":"demo"}`), 0)
	require.NoError(t, err)
	require.Equal(t, uint64(1), rev)

	_, err = s.Put(ctx, "set/demo/spec", []byte(`{"name":"demo"}`), 0)
	require.True(t, state.IsConflict(err))

	_, err = s.Put(ctx, "set/demo/spec", []byte(`{"name":"demo2"}`), 99)
	require.True(t, state.IsConflict(err))

	rev2, err := s.Put(ctx, "set/demo/spec", []byte(`{"name":"demo2"}`), rev)
	require.NoError(t, err)
	require.Equal(t, uint64(2), rev2)

	item, err := s.Get(ctx, "set/demo/spec")
	require.NoError(t, err)
	require.Equal(t, uint64(2), item.Rev)
	require.JSONEq(t, `{"name":"demo2"}`, string(item.Value))
}

func TestTxnAtomic(t *testing.T) {
	t.Parallel()
	s := openTestStore(t)
	ctx := context.Background()

	err := s.Txn(ctx, func(tx state.Txn) error {
		if _, err := tx.Put(ctx, "a", []byte("1"), 0); err != nil {
			return err
		}
		if _, err := tx.Put(ctx, "b", []byte("2"), 0); err != nil {
			return err
		}
		return nil
	})
	require.NoError(t, err)

	_, err = s.Get(ctx, "a")
	require.NoError(t, err)
	_, err = s.Get(ctx, "b")
	require.NoError(t, err)
}

func TestConcurrentPuts(t *testing.T) {
	t.Parallel()
	s := openTestStore(t)
	ctx := context.Background()

	const n = 32
	var wg sync.WaitGroup
	wg.Add(n)
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		i := i
		go func() {
			defer wg.Done()
			key := state.Key(fmt.Sprintf("item/%d", i))
			_, err := s.Put(ctx, key, []byte{byte(i % 256)}, 0)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
}

func TestLeaseExpiry(t *testing.T) {
	t.Parallel()
	s := openTestStore(t)
	ctx := context.Background()

	lease, err := s.Lock(ctx, "demo", state.LockInfo{Holder: "a", PID: 1, Hostname: "h"}, 50*time.Millisecond)
	require.NoError(t, err)

	_, err = s.Lock(ctx, "demo", state.LockInfo{Holder: "b", PID: 2}, time.Second)
	require.True(t, state.IsConflict(err))

	require.NoError(t, lease.Release(ctx))

	lease2, err := s.Lock(ctx, "demo", state.LockInfo{Holder: "b", PID: 2}, time.Second)
	require.NoError(t, err)
	require.NoError(t, lease2.Release(ctx))

	lease3, err := s.Lock(ctx, "demo", state.LockInfo{Holder: "c", PID: 3}, 30*time.Millisecond)
	require.NoError(t, err)
	_ = lease3
	time.Sleep(60 * time.Millisecond)
	lease4, err := s.Lock(ctx, "demo", state.LockInfo{Holder: "d", PID: 4}, time.Second)
	require.NoError(t, err)
	require.NoError(t, lease4.Release(ctx))
}

func TestCrashMidTxnConsistency(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()

	s1, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	_, err = s1.Put(ctx, "keep", []byte("yes"), 0)
	require.NoError(t, err)
	require.NoError(t, s1.Close())

	s2, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s2.Close() })

	item, err := s2.Get(ctx, "keep")
	require.NoError(t, err)
	require.Equal(t, "yes", string(item.Value))

	err = s2.Txn(ctx, func(tx state.Txn) error {
		if _, err := tx.Put(ctx, "partial-a", []byte("1"), 0); err != nil {
			return err
		}
		return os.ErrInvalid
	})
	require.Error(t, err)
	_, err = s2.Get(ctx, "partial-a")
	require.True(t, state.IsNotFound(err))
}

func TestMigrationUp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()

	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	item, err := s.Get(ctx, state.MetaSchemaKey())
	require.NoError(t, err)
	require.JSONEq(t, `{"version":1}`, string(item.Value))
	require.NoError(t, s.Close())
}

func TestExportImport(t *testing.T) {
	t.Parallel()
	s := openTestStore(t)
	ctx := context.Background()
	_, err := s.Put(ctx, "config/global", []byte(`{"ui":{"color":true}}`), 0)
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "state.tgz")
	require.NoError(t, state.Export(ctx, s, path))

	s2 := openTestStore(t)
	require.NoError(t, state.Import(ctx, s2, path))
	item, err := s2.Get(ctx, "config/global")
	require.NoError(t, err)
	require.JSONEq(t, `{"ui":{"color":true}}`, string(item.Value))
}

func TestListPrefix(t *testing.T) {
	t.Parallel()
	s := openTestStore(t)
	ctx := context.Background()
	_, err := s.Put(ctx, "set/a/spec", []byte(`{}`), 0)
	require.NoError(t, err)
	_, err = s.Put(ctx, "set/a/status", []byte(`{}`), 0)
	require.NoError(t, err)
	_, err = s.Put(ctx, "set/b/spec", []byte(`{}`), 0)
	require.NoError(t, err)

	items, err := s.List(ctx, "set/a/")
	require.NoError(t, err)
	require.Len(t, items, 2)
}
