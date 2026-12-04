// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/dgraph-io/badger/v4"

	"github.com/mminichino/nimbus/internal/errs"
)

const (
	revSuffix = "#rev"
)

// OpenOptions configures the Badger-backed store.
type OpenOptions struct {
	Dir      string
	ReadOnly bool
	Logger   *slog.Logger
}

type badgerStore struct {
	db     *badger.DB
	dir    string
	logger *slog.Logger
}

// Open opens (or creates) a BadgerDB state store and runs migrations.
func Open(ctx context.Context, opts OpenOptions) (Store, error) {
	dir := opts.Dir
	if dir == "" {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	bopts := badger.DefaultOptions(dir).
		WithLoggingLevel(badger.WARNING).
		WithNumVersionsToKeep(1).
		WithValueLogFileSize(16 << 20). // 16 MiB — small CLI DB
		WithLogger(badgerSlog{logger: logger, min: slog.LevelWarn})
	if opts.ReadOnly {
		bopts = bopts.WithReadOnly(true)
	}

	db, err := badger.Open(bopts)
	if err != nil {
		if isLockError(err) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("open state db: %w", err)
	}
	s := &badgerStore{db: db, dir: dir, logger: logger}
	if !opts.ReadOnly {
		if err := Migrate(ctx, s, dir); err != nil {
			_ = s.Close()
			return nil, err
		}
	}
	return s, nil
}

func isLockError(err error) bool {
	return errors.Is(err, badger.ErrConflict) ||
		contains(err.Error(), "Cannot acquire directory lock") ||
		contains(err.Error(), "Another process is using this Badger")
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}

func (s *badgerStore) Close() error {
	if s.db == nil {
		return nil
	}
	_ = s.db.RunValueLogGC(0.5)
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *badgerStore) Get(ctx context.Context, key Key) (Item, error) {
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	var item Item
	err := s.db.View(func(txn *badger.Txn) error {
		it, err := s.getTxn(txn, key)
		if err != nil {
			return err
		}
		item = it
		return nil
	})
	return item, err
}

func (s *badgerStore) List(ctx context.Context, prefix Key) ([]Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []Item
	pre := []byte(prefix)
	err := s.db.View(func(txn *badger.Txn) error {
		opts := badger.DefaultIteratorOptions
		opts.PrefetchValues = true
		it := txn.NewIterator(opts)
		defer it.Close()
		for it.Seek(pre); it.ValidForPrefix(pre); it.Next() {
			k := string(it.Item().Key())
			if len(k) >= len(revSuffix) && k[len(k)-len(revSuffix):] == revSuffix {
				continue
			}
			item, err := s.getTxn(txn, Key(k))
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return nil
	})
	return out, err
}

func (s *badgerStore) Put(ctx context.Context, key Key, val []byte, expectRev uint64) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var newRev uint64
	err := s.db.Update(func(txn *badger.Txn) error {
		rev, err := s.putTxn(txn, key, val, expectRev)
		newRev = rev
		return err
	})
	return newRev, err
}

func (s *badgerStore) Delete(ctx context.Context, key Key, expectRev uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.Update(func(txn *badger.Txn) error {
		return s.deleteTxn(txn, key, expectRev)
	})
}

func (s *badgerStore) Txn(ctx context.Context, fn func(Txn) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.db.Update(func(txn *badger.Txn) error {
		return fn(&badgerTxn{store: s, txn: txn})
	})
}

func (s *badgerStore) getTxn(txn *badger.Txn, key Key) (Item, error) {
	it, err := txn.Get([]byte(key))
	if errors.Is(err, badger.ErrKeyNotFound) {
		return Item{}, errs.E(ErrNotFound, "key %s", key)
	}
	if err != nil {
		return Item{}, err
	}
	val, err := it.ValueCopy(nil)
	if err != nil {
		return Item{}, err
	}
	rev, err := s.readRev(txn, key)
	if err != nil {
		return Item{}, err
	}
	return Item{Key: key, Value: val, Rev: rev}, nil
}

func (s *badgerStore) readRev(txn *badger.Txn, key Key) (uint64, error) {
	it, err := txn.Get([]byte(string(key) + revSuffix))
	if errors.Is(err, badger.ErrKeyNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	b, err := it.ValueCopy(nil)
	if err != nil {
		return 0, err
	}
	if len(b) != 8 {
		return 0, fmt.Errorf("corrupt rev for %s", key)
	}
	return binary.BigEndian.Uint64(b), nil
}

func (s *badgerStore) putTxn(txn *badger.Txn, key Key, val []byte, expectRev uint64) (uint64, error) {
	cur, err := s.readRev(txn, key)
	if err != nil {
		return 0, err
	}
	_, getErr := txn.Get([]byte(key))
	exists := getErr == nil
	if errors.Is(getErr, badger.ErrKeyNotFound) {
		exists = false
	} else if getErr != nil {
		return 0, getErr
	}

	if expectRev == 0 {
		if exists {
			return 0, errs.E(ErrConflict, "key %s already exists (rev %d)", key, cur)
		}
	} else if !exists || cur != expectRev {
		return 0, errs.E(ErrConflict, "key %s: expected rev %d, have %d", key, expectRev, cur)
	}
	newRev := cur + 1
	if err := txn.Set([]byte(key), val); err != nil {
		return 0, err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], newRev)
	if err := txn.Set([]byte(string(key)+revSuffix), buf[:]); err != nil {
		return 0, err
	}
	return newRev, nil
}

func (s *badgerStore) deleteTxn(txn *badger.Txn, key Key, expectRev uint64) error {
	cur, err := s.readRev(txn, key)
	if err != nil {
		return err
	}
	_, getErr := txn.Get([]byte(key))
	if errors.Is(getErr, badger.ErrKeyNotFound) {
		return errs.E(ErrNotFound, "key %s", key)
	}
	if getErr != nil {
		return getErr
	}
	if expectRev != 0 && cur != expectRev {
		return errs.E(ErrConflict, "key %s: expected rev %d, have %d", key, expectRev, cur)
	}
	if err := txn.Delete([]byte(key)); err != nil {
		return err
	}
	return txn.Delete([]byte(string(key) + revSuffix))
}

type badgerTxn struct {
	store *badgerStore
	txn   *badger.Txn
}

func (t *badgerTxn) Get(ctx context.Context, key Key) (Item, error) {
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	return t.store.getTxn(t.txn, key)
}

func (t *badgerTxn) Put(ctx context.Context, key Key, val []byte, expectRev uint64) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return t.store.putTxn(t.txn, key, val, expectRev)
}

func (t *badgerTxn) Delete(ctx context.Context, key Key, expectRev uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.store.deleteTxn(t.txn, key, expectRev)
}

// --- locks ---

type badgerLease struct {
	store  *badgerStore
	set    string
	info   LockInfo
	mu     sync.Mutex
	closed bool
}

func (s *badgerStore) Lock(_ context.Context, set string, holder LockInfo, ttl time.Duration) (Lease, error) {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	key := SetLockKey(set)
	now := time.Now().UTC()
	holder.Acquired = now
	holder.ExpiresAt = now.Add(ttl)

	err := s.db.Update(func(txn *badger.Txn) error {
		it, err := txn.Get([]byte(key))
		if err == nil {
			val, err := it.ValueCopy(nil)
			if err != nil {
				return err
			}
			var existing LockInfo
			if err := json.Unmarshal(val, &existing); err != nil {
				return err
			}
			if existing.ExpiresAt.After(now) {
				return errs.E(ErrConflict, "set %q locked by %s until %s", set, existing.Holder, existing.ExpiresAt)
			}
			// Expired — overwrite with expectRev from current.
			rev, err := s.readRev(txn, key)
			if err != nil {
				return err
			}
			b, err := json.Marshal(holder)
			if err != nil {
				return err
			}
			_, err = s.putTxn(txn, key, b, rev)
			return err
		}
		if !errors.Is(err, badger.ErrKeyNotFound) {
			return err
		}
		b, err := json.Marshal(holder)
		if err != nil {
			return err
		}
		_, err = s.putTxn(txn, key, b, 0)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &badgerLease{store: s, set: set, info: holder}, nil
}

func (l *badgerLease) Info() LockInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.info
}

func (l *badgerLease) Renew(_ context.Context, ttl time.Duration) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return errs.E(ErrConflict, "lease released")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	key := SetLockKey(l.set)
	return l.store.db.Update(func(txn *badger.Txn) error {
		item, err := l.store.getTxn(txn, key)
		if err != nil {
			return err
		}
		var cur LockInfo
		if err := json.Unmarshal(item.Value, &cur); err != nil {
			return err
		}
		if cur.Holder != l.info.Holder || cur.PID != l.info.PID {
			return errs.E(ErrConflict, "lease stolen")
		}
		cur.ExpiresAt = time.Now().UTC().Add(ttl)
		b, err := json.Marshal(cur)
		if err != nil {
			return err
		}
		if _, err := l.store.putTxn(txn, key, b, item.Rev); err != nil {
			return err
		}
		l.info = cur
		return nil
	})
}

func (l *badgerLease) Release(_ context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	key := SetLockKey(l.set)
	err := l.store.db.Update(func(txn *badger.Txn) error {
		item, err := l.store.getTxn(txn, key)
		if IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		var cur LockInfo
		if err := json.Unmarshal(item.Value, &cur); err != nil {
			return err
		}
		if cur.Holder != l.info.Holder || cur.PID != l.info.PID {
			return nil // not ours
		}
		return l.store.deleteTxn(txn, key, item.Rev)
	})
	l.closed = true
	return err
}

// badgerSlog adapts slog to badger.Logger.
type badgerSlog struct {
	logger *slog.Logger
	min    slog.Level
}

func (b badgerSlog) Errorf(f string, args ...any) {
	if b.min <= slog.LevelError {
		b.logger.Error(fmt.Sprintf(f, args...))
	}
}

func (b badgerSlog) Warningf(f string, args ...any) {
	if b.min <= slog.LevelWarn {
		b.logger.Warn(fmt.Sprintf(f, args...))
	}
}

func (b badgerSlog) Infof(f string, args ...any) {
	if b.min <= slog.LevelInfo {
		b.logger.Info(fmt.Sprintf(f, args...))
	}
}

func (b badgerSlog) Debugf(f string, args ...any) {
	if b.min <= slog.LevelDebug {
		b.logger.Debug(fmt.Sprintf(f, args...))
	}
}

// DirOf returns the on-disk path (tests / export).
func DirOf(s Store) string {
	if b, ok := s.(*badgerStore); ok {
		return b.dir
	}
	return ""
}
