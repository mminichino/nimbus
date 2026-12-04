// SPDX-License-Identifier: GPL-3.0-only

package fakes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
)

type MutationCloud struct {
	*Cloud
	mu         sync.RWMutex
	foundation map[string]foundationRec
	instances  map[string]instanceRec
	failAfter  map[string]struct{}
	failCreate atomic.Bool
	nextOctet  int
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

type mutationFoundation struct{ m *MutationCloud }
type mutationCompute struct{ m *MutationCloud }
type mutationInventory struct{ m *MutationCloud }

func AsMutation(c *Cloud) *MutationCloud {
	return &MutationCloud{
		Cloud: c, foundation: map[string]foundationRec{}, instances: map[string]instanceRec{},
		failAfter: map[string]struct{}{}, nextOctet: 10,
	}
}

func (m *MutationCloud) Foundation() provider.FoundationDriver { return mutationFoundation{m} }
func (m *MutationCloud) Compute() provider.ComputeDriver       { return mutationCompute{m} }
func (m *MutationCloud) Inventory() provider.Inventory         { return mutationInventory{m} }

func (m *MutationCloud) DeleteCloud(cloudID string) {
	m.mu.Lock()
	delete(m.foundation, cloudID)
	delete(m.instances, cloudID)
	m.mu.Unlock()
}

func (f mutationFoundation) Create(_ context.Context, req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	return f.m.createFoundation(req)
}
func (f mutationFoundation) Delete(_ context.Context, cloudID, _ string) error {
	f.m.mu.Lock()
	delete(f.m.foundation, cloudID)
	f.m.mu.Unlock()
	return nil
}
func (f mutationFoundation) Describe(_ context.Context, cloudID, _ string) (provider.FoundationResource, error) {
	f.m.mu.RLock()
	defer f.m.mu.RUnlock()
	r, ok := f.m.foundation[cloudID]
	if !ok {
		return provider.FoundationResource{}, fmt.Errorf("not found")
	}
	return provider.FoundationResource{CloudID: cloudID, Attrs: r.attrs}, nil
}

func (c mutationCompute) Create(_ context.Context, req provider.ComputeCreateRequest) (provider.ComputeResource, error) {
	return c.m.createCompute(req)
}
func (c mutationCompute) Delete(_ context.Context, cloudID string) error {
	c.m.mu.Lock()
	delete(c.m.instances, cloudID)
	c.m.mu.Unlock()
	return nil
}
func (c mutationCompute) Describe(_ context.Context, cloudID string) (provider.ComputeResource, error) {
	c.m.mu.RLock()
	defer c.m.mu.RUnlock()
	r, ok := c.m.instances[cloudID]
	if !ok {
		return provider.ComputeResource{}, fmt.Errorf("not found")
	}
	return provider.ComputeResource{CloudID: cloudID, Attrs: r.attrs, PublicIP: r.publicIP, PrivateIP: r.privateIP}, nil
}
func (c mutationCompute) Start(context.Context, string) error { return nil }
func (c mutationCompute) Stop(context.Context, string) error  { return nil }

func (i mutationInventory) FindByTag(_ context.Context, key, value string) ([]provider.InventoryItem, error) {
	i.m.mu.RLock()
	defer i.m.mu.RUnlock()
	var out []provider.InventoryItem
	for id, r := range i.m.foundation {
		if r.tags[key] == value {
			out = append(out, provider.InventoryItem{CloudID: id, Kind: r.kind, Tags: cloneTags(r.tags), Attrs: r.attrs, LogicalID: fmt.Sprint(r.attrs["logicalId"])})
		}
	}
	for id, r := range i.m.instances {
		if r.tags[key] == value {
			out = append(out, provider.InventoryItem{CloudID: id, Kind: plan.KindNode, Tags: cloneTags(r.tags), Attrs: r.attrs, LogicalID: fmt.Sprint(r.attrs["logicalId"])})
		}
	}
	return out, nil
}

func (m *MutationCloud) createFoundation(req provider.FoundationCreateRequest) (provider.FoundationResource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.newID(req.Kind)
	attrs := cloneAny(req.Attrs)
	attrs["logicalId"] = req.LogicalID
	m.foundation[id] = foundationRec{kind: req.Kind, tags: cloneTags(req.Tags), attrs: attrs}
	return provider.FoundationResource{CloudID: id, Attrs: attrs}, nil
}

func (m *MutationCloud) createCompute(req provider.ComputeCreateRequest) (provider.ComputeResource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.newID(req.Kind)
	m.nextOctet++
	pub := fmt.Sprintf("203.0.113.%d", m.nextOctet%200+10)
	priv := fmt.Sprintf("10.42.0.%d", m.nextOctet%200+10)
	attrs := cloneAny(req.Attrs)
	attrs["logicalId"] = req.LogicalID
	m.instances[id] = instanceRec{tags: cloneTags(req.Tags), attrs: attrs, zone: req.Zone, publicIP: pub, privateIP: priv}
	return provider.ComputeResource{CloudID: id, Attrs: attrs, PublicIP: pub, PrivateIP: priv}, nil
}

func (m *MutationCloud) newID(kind string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("fake-%s-%s", kind, hex.EncodeToString(b[:]))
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
