// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CurrentSchema is the latest state schema version.
const CurrentSchema = 1

// Migration upgrades the store from version-1 to version.
type Migration struct {
	Version int
	Name    string
	Fn      func(Store) error
}

var (
	migrationsMu sync.RWMutex
	migrations   = []Migration{
		// v1 is the initial schema; no-op beyond writing meta/schema.
	}
)

// RegisterMigration appends a migration (for tests / future phases).
func RegisterMigration(m Migration) {
	migrationsMu.Lock()
	defer migrationsMu.Unlock()
	migrations = append(migrations, m)
}

// resetMigrationsForTest clears migrations (tests only).
func resetMigrationsForTest(ms []Migration) {
	migrationsMu.Lock()
	defer migrationsMu.Unlock()
	migrations = ms
}

// Migrate runs pending migrations after optionally backing up dir.
func Migrate(ctx context.Context, s Store, dir string) error {
	cur, err := readSchemaVersion(ctx, s)
	if err != nil {
		return err
	}
	if cur > CurrentSchema {
		return fmt.Errorf("state schema %d is newer than this nimbus binary (%d)", cur, CurrentSchema)
	}
	if cur == CurrentSchema {
		return nil
	}
	if dir != "" && cur > 0 {
		if err := backupDir(dir); err != nil {
			return fmt.Errorf("backup before migrate: %w", err)
		}
	}
	migrationsMu.RLock()
	ms := append([]Migration(nil), migrations...)
	migrationsMu.RUnlock()
	for _, m := range ms {
		if m.Version <= cur {
			continue
		}
		if m.Version > CurrentSchema {
			break
		}
		if m.Fn != nil {
			if err := m.Fn(s); err != nil {
				return fmt.Errorf("migration %d (%s): %w", m.Version, m.Name, err)
			}
		}
		if err := writeSchemaVersion(ctx, s, m.Version); err != nil {
			return err
		}
		cur = m.Version
	}
	if cur < CurrentSchema {
		if err := writeSchemaVersion(ctx, s, CurrentSchema); err != nil {
			return err
		}
	}
	return nil
}

func readSchemaVersion(ctx context.Context, s Store) (int, error) {
	item, err := s.Get(ctx, MetaSchemaKey())
	if err != nil {
		if IsNotFound(err) {
			return 0, nil
		}
		return 0, err
	}
	var meta MetaSchema
	if err := json.Unmarshal(item.Value, &meta); err != nil {
		return 0, err
	}
	return meta.Version, nil
}

func writeSchemaVersion(ctx context.Context, s Store, v int) error {
	item, err := s.Get(ctx, MetaSchemaKey())
	rev := uint64(0)
	if err == nil {
		rev = item.Rev
	} else if !IsNotFound(err) {
		return err
	}
	b, err := json.Marshal(MetaSchema{Version: v})
	if err != nil {
		return err
	}
	_, err = s.Put(ctx, MetaSchemaKey(), b, rev)
	return err
}

func backupDir(dir string) error {
	ts := time.Now().UTC().Format("20060102-150405")
	dst := dir + ".bak-" + ts
	return copyDir(dir, dst)
}

func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		return copyFile(path, target, info.Mode())
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close() //nolint:errcheck
	_, err = io.Copy(out, in)
	return err
}
