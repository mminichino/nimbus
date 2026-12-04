// SPDX-License-Identifier: GPL-3.0-only

// Package live is the gated GCP SDK entry (drivers land in Phase 8).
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

// Open returns a live-mode GCP cloud skeleton.
func Open(ctx provider.CloudContext) (*Cloud, error) {
	f, err := fixture.New("gcp", ctx)
	if err != nil {
		return nil, err
	}
	return &Cloud{fixture: f}, nil
}

func (c *Cloud) Name() string { return "gcp" }
func (c *Cloud) Auth(ctx context.Context) (provider.Identity, error) {
	return c.fixture.Auth(ctx)
}
func (c *Cloud) Catalog() provider.Catalog { return c.fixture }
func (c *Cloud) Foundation() provider.FoundationDriver {
	return provider.UnsupportedFoundation{Cloud: "gcp", Kind: "foundation"}
}

func (c *Cloud) Compute() provider.ComputeDriver {
	return provider.UnsupportedCompute{Cloud: "gcp", Kind: "compute"}
}

func (c *Cloud) Inventory() provider.Inventory {
	return provider.UnsupportedInventory{Cloud: "gcp", Kind: "inventory"}
}
