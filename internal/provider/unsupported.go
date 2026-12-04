// SPDX-License-Identifier: GPL-3.0-only
package provider

import "context"

type UnsupportedFoundation UnsupportedDriver

type UnsupportedCompute UnsupportedDriver

type UnsupportedInventory UnsupportedDriver

func (u UnsupportedFoundation) err() error { return UnsupportedDriver(u) }

func (u UnsupportedFoundation) Create(_ context.Context, _ FoundationCreateRequest) (FoundationResource, error) {
	return FoundationResource{}, u.err()
}

func (u UnsupportedFoundation) Delete(_ context.Context, _, _ string) error { return u.err() }

func (u UnsupportedFoundation) Describe(_ context.Context, _, _ string) (FoundationResource, error) {
	return FoundationResource{}, u.err()
}

func (u UnsupportedCompute) err() error { return UnsupportedDriver(u) }

func (u UnsupportedCompute) Create(_ context.Context, _ ComputeCreateRequest) (ComputeResource, error) {
	return ComputeResource{}, u.err()
}

func (u UnsupportedCompute) Delete(_ context.Context, _ string) error { return u.err() }

func (u UnsupportedCompute) Describe(_ context.Context, _ string) (ComputeResource, error) {
	return ComputeResource{}, u.err()
}

func (u UnsupportedCompute) Start(_ context.Context, _ string) error { return u.err() }

func (u UnsupportedCompute) Stop(_ context.Context, _ string) error { return u.err() }

func (u UnsupportedInventory) FindByTag(_ context.Context, _, _ string) ([]InventoryItem, error) {
	return nil, UnsupportedDriver(u)
}

func (u UnsupportedDriver) Error() string { return u.String() }
