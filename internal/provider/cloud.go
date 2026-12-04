// SPDX-License-Identifier: GPL-3.0-only

package provider

import (
	"context"
	"fmt"
)

// Cloud is the top-level provider facade.
type Cloud interface {
	Name() string
	Auth(ctx context.Context) (Identity, error)
	Catalog() Catalog
	Foundation() FoundationDriver
	Compute() ComputeDriver
	Inventory() Inventory
}

// Catalog is the read-only discovery surface (Phase 2).
type Catalog interface {
	Regions(ctx context.Context) ([]Region, error)
	Zones(ctx context.Context, region string) ([]Zone, error)
	ResolveImage(ctx context.Context, region string, os OSSpec) (ImageRef, error)
	Shapes(ctx context.Context, region string, zones []string, req ShapeQuery) ([]ShapeOption, error)
	SelectMachine(ctx context.Context, region string, zones []string, shape Shape, os OSSpec) (MachineSelection, error)
	StoragePlan(ctx context.Context, region string, zones []string, mt MachineType, st StorageSpec) (StoragePlan, error)
	Quotas(ctx context.Context, region string) (QuotaView, error)
}

// FoundationDriver mutates network foundation resources (Phase 5).
type FoundationDriver interface {
	// Reserved for P5.
}

// ComputeDriver mutates instance resources (Phase 5).
type ComputeDriver interface {
	// Reserved for P5.
}

// Inventory finds managed resources by tag (Phase 4/5).
type Inventory interface {
	// Reserved for P4/P5.
}

// UnsupportedDriver is a placeholder for phases not yet implemented.
type UnsupportedDriver struct {
	Cloud string
	Kind  string
}

func (u UnsupportedDriver) String() string {
	return fmt.Sprintf("%s %s driver not implemented yet", u.Cloud, u.Kind)
}
