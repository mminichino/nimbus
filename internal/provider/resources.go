// SPDX-License-Identifier: GPL-3.0-only

package provider

import "context"

type FoundationCreateRequest struct {
	LogicalID string
	Kind      string
	CloudName string
	Region    string
	Tags      map[string]string
	Attrs     map[string]any
}

type FoundationResource struct {
	CloudID string
	Attrs   map[string]any
}

type FoundationDriver interface {
	Create(ctx context.Context, req FoundationCreateRequest) (FoundationResource, error)
	Delete(ctx context.Context, cloudID, kind string) error
	Describe(ctx context.Context, cloudID, kind string) (FoundationResource, error)
}

type ComputeCreateRequest struct {
	LogicalID        string
	Kind             string
	CloudName        string
	Region           string
	Zone             string
	IdempotencyToken string
	Tags             map[string]string
	Attrs            map[string]any
}

type ComputeResource struct {
	CloudID   string
	Attrs     map[string]any
	PublicIP  string
	PrivateIP string
}

type ComputeDriver interface {
	Create(ctx context.Context, req ComputeCreateRequest) (ComputeResource, error)
	Delete(ctx context.Context, cloudID string) error
	Describe(ctx context.Context, cloudID string) (ComputeResource, error)
	Start(ctx context.Context, cloudID string) error
	Stop(ctx context.Context, cloudID string) error
}

type InventoryItem struct {
	CloudID   string
	Kind      string
	LogicalID string
	Tags      map[string]string
	Attrs     map[string]any
}

type Inventory interface {
	FindByTag(ctx context.Context, key, value string) ([]InventoryItem, error)
}
