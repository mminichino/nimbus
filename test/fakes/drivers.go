// SPDX-License-Identifier: GPL-3.0-only

package fakes

import (
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/mutation"
)

// MutationCloud adds mutable drivers on top of the test catalog Cloud.
type MutationCloud struct {
	*Cloud
	*mutation.Store
}

// AsMutation returns a provider.Cloud with in-memory foundation/compute/inventory.
func AsMutation(c *Cloud) *MutationCloud {
	return &MutationCloud{Cloud: c, Store: mutation.NewStore("fake")}
}

func (m *MutationCloud) Foundation() provider.FoundationDriver { return m.Store.Foundation() }
func (m *MutationCloud) Compute() provider.ComputeDriver       { return m.Store.Compute() }
func (m *MutationCloud) Inventory() provider.Inventory         { return m.Store.Inventory() }

// DeleteCloud removes a resource by ID (simulates external deletion).
func (m *MutationCloud) DeleteCloud(cloudID string) { m.Store.DeleteCloud(cloudID) }
