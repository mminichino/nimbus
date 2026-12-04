// SPDX-License-Identifier: GPL-3.0-only

package mutation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
)

// Store is an in-memory Foundation/Compute/Inventory for fixtures and tests.
type Store struct {
	mu          sync.RWMutex
	idPrefix    string
	persistPath string
	foundation  map[string]foundationRec
	instances   map[string]instanceRec
	nextOctet   int
}

type foundationRec struct {
	kind  string
	tags  map[string]string
	attrs map[string]any
}

type instanceRec struct {
	tags      map[string]string
	attrs     map[string]any
	zone      string
	publicIP  string
	privateIP string
}

// NewStore returns a mutation store; idPrefix labels generated cloud IDs.
func NewStore(idPrefix string) *Store {
	if idPrefix == "" {
		idPrefix = "fake"
	}
	return &Store{
		idPrefix:   idPrefix,
		foundation: map[string]foundationRec{},
		instances:  map[string]instanceRec{},
		nextOctet:  10,
	}
}

func (s *Store) Foundation() provider.FoundationDriver { return foundationDriver{s} }
func (s *Store) Compute() provider.ComputeDriver       { return computeDriver{s} }
func (s *Store) Inventory() provider.Inventory         { return inventoryDriver{s} }

// DeleteCloud removes a resource by cloud ID (tests simulating external delete).
func (s *Store) DeleteCloud(cloudID string) {
	s.mu.Lock()
	delete(s.foundation, cloudID)
	delete(s.instances, cloudID)
	s.persistLocked()
	s.mu.Unlock()
}

type foundationDriver struct{ s *Store }

func (f foundationDriver) Create(ctx context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	return f.s.createFoundation(req)
}

func (f foundationDriver) Delete(_ context.Context, cloudID, _ string) error {
	f.s.mu.Lock()
	delete(f.s.foundation, cloudID)
	f.s.persistLocked()
	f.s.mu.Unlock()
	return nil
}

func (f foundationDriver) Describe(_ context.Context, cloudID, _ string) (provider.FoundationResource, error) {
	f.s.mu.RLock()
	defer f.s.mu.RUnlock()
	r, ok := f.s.foundation[cloudID]
	if !ok {
		return provider.FoundationResource{}, fmt.Errorf("not found")
	}
	return provider.FoundationResource{CloudID: cloudID, Attrs: cloneAny(r.attrs)}, nil
}

type computeDriver struct{ s *Store }

func (c computeDriver) Create(_ context.Context, req provider.ComputeCreateRequest) (provider.ComputeResource, error) {
	return c.s.createCompute(req)
}

func (c computeDriver) Delete(_ context.Context, cloudID string) error {
	c.s.mu.Lock()
	delete(c.s.instances, cloudID)
	c.s.persistLocked()
	c.s.mu.Unlock()
	return nil
}

func (c computeDriver) Describe(_ context.Context, cloudID string) (provider.ComputeResource, error) {
	c.s.mu.RLock()
	defer c.s.mu.RUnlock()
	r, ok := c.s.instances[cloudID]
	if !ok {
		return provider.ComputeResource{}, fmt.Errorf("not found")
	}
	return provider.ComputeResource{
		CloudID: cloudID, Attrs: cloneAny(r.attrs), PublicIP: r.publicIP, PrivateIP: r.privateIP,
	}, nil
}

func (c computeDriver) Start(context.Context, string) error { return nil }
func (c computeDriver) Stop(context.Context, string) error  { return nil }

type inventoryDriver struct{ s *Store }

func (i inventoryDriver) FindByTag(_ context.Context, key, value string) ([]provider.InventoryItem, error) {
	i.s.mu.RLock()
	defer i.s.mu.RUnlock()
	var out []provider.InventoryItem
	for id, r := range i.s.foundation {
		if r.tags[key] == value {
			out = append(out, provider.InventoryItem{
				CloudID: id, Kind: r.kind, Tags: cloneTags(r.tags), Attrs: cloneAny(r.attrs),
				LogicalID: fmt.Sprint(r.attrs["logicalId"]),
			})
		}
	}
	for id, r := range i.s.instances {
		if r.tags[key] == value {
			out = append(out, provider.InventoryItem{
				CloudID: id, Kind: plan.KindNode, Tags: cloneTags(r.tags), Attrs: cloneAny(r.attrs),
				LogicalID: fmt.Sprint(r.attrs["logicalId"]),
			})
		}
	}
	return out, nil
}

func (s *Store) createFoundation(req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID(req.Kind)
	attrs := cloneAny(req.Attrs)
	attrs["logicalId"] = req.LogicalID
	s.foundation[id] = foundationRec{kind: req.Kind, tags: cloneTags(req.Tags), attrs: attrs}
	s.persistLocked()
	return provider.FoundationResource{CloudID: id, Attrs: attrs}, nil
}

func (s *Store) createCompute(req provider.ComputeCreateRequest) (provider.ComputeResource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID(req.Kind)
	s.nextOctet++
	pub := fmt.Sprintf("203.0.113.%d", s.nextOctet%200+10)
	priv := fmt.Sprintf("10.42.0.%d", s.nextOctet%200+10)
	attrs := cloneAny(req.Attrs)
	attrs["logicalId"] = req.LogicalID
	s.instances[id] = instanceRec{
		tags: cloneTags(req.Tags), attrs: attrs, zone: req.Zone, publicIP: pub, privateIP: priv,
	}
	s.persistLocked()
	return provider.ComputeResource{CloudID: id, Attrs: attrs, PublicIP: pub, PrivateIP: priv}, nil
}

func (s *Store) newID(kind string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%s-%s", s.idPrefix, kind, hex.EncodeToString(b[:]))
}

func cloneTags(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneAny(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
