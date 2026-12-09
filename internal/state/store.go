// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"context"
	"time"
)

// Key is a hierarchical state key (e.g. "set/demo/spec").
type Key string

// Item is a stored value with its compare-and-swap revision.
type Item struct {
	Key   Key
	Value []byte
	Rev   uint64
}

// LockInfo identifies the holder of a set lease.
type LockInfo struct {
	Holder    string    `json:"holder"`
	PID       int       `json:"pid"`
	Hostname  string    `json:"hostname"`
	Acquired  time.Time `json:"acquired"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Lease is a held lock that can be renewed or released.
type Lease interface {
	Info() LockInfo
	Renew(ctx context.Context, ttl time.Duration) error
	Release(ctx context.Context) error
}

// Txn is a multi-key atomic transaction where the backend allows it.
type Txn interface {
	Get(ctx context.Context, key Key) (Item, error)
	Put(ctx context.Context, key Key, val []byte, expectRev uint64) (newRev uint64, err error)
	Delete(ctx context.Context, key Key, expectRev uint64) error
}

// Store is the backend-neutral state interface.
type Store interface {
	Get(ctx context.Context, key Key) (Item, error)
	List(ctx context.Context, prefix Key) ([]Item, error)
	Put(ctx context.Context, key Key, val []byte, expectRev uint64) (newRev uint64, err error)
	Delete(ctx context.Context, key Key, expectRev uint64) error
	Txn(ctx context.Context, fn func(Txn) error) error
	Lock(ctx context.Context, set string, holder LockInfo, ttl time.Duration) (Lease, error)
	Close() error
}

// Well-known key helpers.
func MetaSchemaKey() Key           { return "meta/schema" }
func ConfigGlobalKey() Key         { return "config/global" }
func SetSpecKey(name string) Key   { return Key("set/" + name + "/spec") }
func SetStatusKey(name string) Key { return Key("set/" + name + "/status") }
func SetLockKey(name string) Key   { return Key("set/" + name + "/lock") }
func SetResKey(name, kind, logicalID string) Key {
	return Key("set/" + name + "/res/" + kind + "/" + logicalID)
}
func SetNodeKey(name, node string) Key   { return Key("set/" + name + "/node/" + node) }
func SetOpKey(name, opID string) Key     { return Key("set/" + name + "/op/" + opID) }
func RecipeKey(name, version string) Key { return Key("recipe/" + name + "/" + version) }
func ProfileKey(name string) Key         { return Key("profile/" + name) }
func ActionKey(set, name string) Key     { return Key("action/" + set + "/" + name) }
func ActionCatalogKey(name, version string) Key {
	return Key("action-catalog/" + name + "/" + version)
}

func SourceKey(name string) Key { return Key("source/" + name) }

func SecretKey(scope, name string) Key {
	if scope == "" {
		return Key("secret/global/" + name)
	}
	return Key("secret/set/" + scope + "/" + name)
}

func CatalogCacheKey(cloud, region, kind string) Key {
	return Key("cache/catalog/" + cloud + "/" + region + "/" + kind)
}
