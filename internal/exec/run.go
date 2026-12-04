// SPDX-License-Identifier: GPL-3.0-only
package exec

import (
	"context"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/reconcile"
	"github.com/mminichino/nimbus/internal/state"
)

func BuildPlan(ctx context.Context, cfg Config, refresh, destroy bool) (*plan.Plan, []plan.Resource, error) {
	if cfg.Set == nil {
		var err error
		cfg.Set, err = LoadSpec(ctx, cfg.Store, cfg.SetName)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := plan.Prepare(ctx, cfg.Set, cfg.Cloud.Catalog()); err != nil {
		return nil, nil, err
	}
	if refresh {
		if _, err := reconcile.Refresh(ctx, cfg.Store, cfg.Cloud, cfg.Set); err != nil {
			return nil, nil, err
		}
	}
	resources, err := plan.Build(cfg.Set, cfg.Group)
	if err != nil {
		return nil, nil, err
	}
	recorded, err := state.ListResourceRecords(ctx, cfg.Store, cfg.Set.Name)
	if err != nil {
		return nil, nil, err
	}
	if destroy {
		return plan.DestroyAll(cfg.Set.Name, recorded), resources, nil
	}
	p, err := plan.Diff(cfg.Set.Name, resources, recorded)
	return p, resources, err
}
