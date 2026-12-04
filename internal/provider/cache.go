// SPDX-License-Identifier: GPL-3.0-only

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mminichino/nimbus/internal/state"
)

// CacheTTLs for catalog entries.
const (
	TTLRegions = 7 * 24 * time.Hour
	TTLZones   = 7 * 24 * time.Hour
	TTLShapes  = 24 * time.Hour
	TTLImages  = 6 * time.Hour
)

type cacheEnvelope struct {
	ExpiresAt time.Time       `json:"expiresAt"`
	Payload   json.RawMessage `json:"payload"`
}

// CatalogCache stores catalog payloads in the state store.
type CatalogCache struct {
	Store  state.Store
	Cloud  string
	Bypass bool
}

func (c *CatalogCache) get(ctx context.Context, region, kind string, dest any) (bool, error) {
	if c == nil || c.Store == nil || c.Bypass {
		return false, nil
	}
	item, err := c.Store.Get(ctx, state.CatalogCacheKey(c.Cloud, region, kind))
	if state.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var env cacheEnvelope
	if err := json.Unmarshal(item.Value, &env); err != nil {
		return false, err
	}
	if time.Now().UTC().After(env.ExpiresAt) {
		return false, nil
	}
	if err := json.Unmarshal(env.Payload, dest); err != nil {
		return false, err
	}
	return true, nil
}

func (c *CatalogCache) put(ctx context.Context, region, kind string, ttl time.Duration, val any) error {
	if c == nil || c.Store == nil || c.Bypass {
		return nil
	}
	payload, err := json.Marshal(val)
	if err != nil {
		return err
	}
	env, err := json.Marshal(cacheEnvelope{
		ExpiresAt: time.Now().UTC().Add(ttl),
		Payload:   payload,
	})
	if err != nil {
		return err
	}
	key := state.CatalogCacheKey(c.Cloud, region, kind)
	item, err := c.Store.Get(ctx, key)
	var expect uint64
	switch {
	case state.IsNotFound(err):
		expect = 0
	case err != nil:
		return err
	default:
		expect = item.Rev
	}
	_, err = c.Store.Put(ctx, key, env, expect)
	return err
}

// CachedCatalog wraps a Catalog with TTL caching for regions/zones/shapes/images.
type CachedCatalog struct {
	Inner Catalog
	Cache *CatalogCache
}

func (c CachedCatalog) Regions(ctx context.Context) ([]Region, error) {
	var out []Region
	ok, err := c.Cache.get(ctx, "_", "regions", &out)
	if err != nil {
		return nil, err
	}
	if ok {
		return out, nil
	}
	out, err = c.Inner.Regions(ctx)
	if err != nil {
		return nil, err
	}
	_ = c.Cache.put(ctx, "_", "regions", TTLRegions, out)
	return out, nil
}

func (c CachedCatalog) Zones(ctx context.Context, region string) ([]Zone, error) {
	var out []Zone
	ok, err := c.Cache.get(ctx, region, "zones", &out)
	if err != nil {
		return nil, err
	}
	if ok {
		return out, nil
	}
	out, err = c.Inner.Zones(ctx, region)
	if err != nil {
		return nil, err
	}
	_ = c.Cache.put(ctx, region, "zones", TTLZones, out)
	return out, nil
}

func (c CachedCatalog) ResolveImage(ctx context.Context, region string, os OSSpec) (ImageRef, error) {
	kind := fmt.Sprintf("image/%s/%s/%s", os.Distro, os.Version, os.Arch)
	var out ImageRef
	ok, err := c.Cache.get(ctx, region, kind, &out)
	if err != nil {
		return ImageRef{}, err
	}
	if ok {
		return out, nil
	}
	out, err = c.Inner.ResolveImage(ctx, region, os)
	if err != nil {
		return ImageRef{}, err
	}
	_ = c.Cache.put(ctx, region, kind, TTLImages, out)
	return out, nil
}

func (c CachedCatalog) Shapes(ctx context.Context, region string, zones []string, req ShapeQuery) ([]ShapeOption, error) {
	return c.Inner.Shapes(ctx, region, zones, req)
}

func (c CachedCatalog) SelectMachine(ctx context.Context, region string, zones []string, shape Shape, os OSSpec) (MachineSelection, error) {
	return c.Inner.SelectMachine(ctx, region, zones, shape, os)
}

func (c CachedCatalog) StoragePlan(ctx context.Context, region string, zones []string, mt MachineType, st StorageSpec) (StoragePlan, error) {
	return c.Inner.StoragePlan(ctx, region, zones, mt, st)
}

func (c CachedCatalog) Quotas(ctx context.Context, region string) (QuotaView, error) {
	return c.Inner.Quotas(ctx, region)
}
