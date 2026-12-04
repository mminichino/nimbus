// SPDX-License-Identifier: GPL-3.0-only

// Package live is the gated Azure SDK entry (drivers land in Phase 8).
package live

import (
	"context"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

// Cloud uses fixture catalog with SDK drivers not yet implemented.
type Cloud struct {
	fixture *fixture.Cloud
}

// Open returns a live-mode Azure cloud skeleton.
func Open(ctx provider.CloudContext) (*Cloud, error) {
	f, err := fixture.New("azure", ctx)
	if err != nil {
		return nil, err
	}
	return &Cloud{fixture: f}, nil
}

func (c *Cloud) Name() string { return "azure" }
func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) {
	return c.fixture.Auth(ctx)
}
func (c *Cloud) Catalog() provider.Catalog { return c.fixture }
func (c *Cloud) Foundation() provider.FoundationDriver {
	return provider.UnsupportedFoundation{Cloud: "azure", Kind: "foundation"}
}

func (c *Cloud) Compute() provider.ComputeDriver {
	return provider.UnsupportedCompute{Cloud: "azure", Kind: "compute"}
}

func (c *Cloud) Inventory() provider.Inventory {
	return provider.UnsupportedInventory{Cloud: "azure", Kind: "inventory"}
}
