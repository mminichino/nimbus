// SPDX-License-Identifier: GPL-3.0-only

package reconcile

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/internal/tags"
)

type Result struct {
	Removed    []string `json:"removed,omitempty"`
	Adopted    []string `json:"adopted,omitempty"`
	Reconciled int      `json:"reconciled"`
}

func Refresh(ctx context.Context, st state.Store, cloud provider.Cloud, set *spec.ResourceSet) (*Result, error) {
	records, err := state.ListResourceRecords(ctx, st, set.Name)
	if err != nil {
		return nil, err
	}
	inv, err := cloud.Inventory().FindByTag(ctx, tags.KeySetID, set.ID)
	if err != nil {
		return nil, err
	}
	res := &Result{}
	for _, rec := range records {
		if rec.CloudID == "" {
			continue
		}
		if err := describeOK(ctx, cloud, rec); err != nil {
			key := state.ResKeyFor(set.Name, rec.Kind, rec.LogicalID)
			_ = st.Delete(ctx, key, 0)
			res.Removed = append(res.Removed, rec.LogicalID+" (deleted externally)")
			continue
		}
		res.Reconciled++
	}
	recordedCloud := map[string]struct{}{}
	for _, rec := range records {
		if rec.CloudID != "" {
			recordedCloud[rec.CloudID] = struct{}{}
		}
	}
	for _, it := range inv {
		if _, ok := recordedCloud[it.CloudID]; ok {
			continue
		}
		logical := it.LogicalID
		if logical == "" {
			logical = "orphan/" + it.CloudID
		}
		now := time.Now().UTC()
		rec := state.ResourceRecord{
			SchemaVersion: spec.SchemaVersion, Kind: it.Kind, LogicalID: logical,
			CloudID: it.CloudID, Status: state.StatusOrphan, Attrs: it.Attrs,
			CreatedAt: now, UpdatedAt: now,
		}
		key := state.ResKeyFor(set.Name, it.Kind, logical)
		if _, err := state.PutJSON(ctx, st, key, rec, 0); err != nil {
			return res, err
		}
		res.Adopted = append(res.Adopted, logical)
	}
	status, rev, err := state.GetJSON[state.SetStatus](ctx, st, state.SetStatusKey(set.Name))
	if err != nil && !state.IsNotFound(err) {
		return res, err
	}
	if state.IsNotFound(err) {
		status = state.SetStatus{SchemaVersion: spec.SchemaVersion}
		rev = 0
	}
	status.LastRefresh = time.Now().UTC()
	status.Phase = "refreshed"
	_, _ = state.PutJSON(ctx, st, state.SetStatusKey(set.Name), status, rev)
	return res, nil
}

func describeOK(ctx context.Context, cloud provider.Cloud, rec state.ResourceRecord) error {
	if rec.Kind == plan.KindNode {
		_, err := cloud.Compute().Describe(ctx, rec.CloudID)
		return err
	}
	_, err := cloud.Foundation().Describe(ctx, rec.CloudID, rec.Kind)
	return err
}

func ListNodes(ctx context.Context, st state.Store, setName string) ([]state.NodeRecord, error) {
	items, err := st.List(ctx, state.Key("set/"+setName+"/node/"))
	if err != nil {
		return nil, err
	}
	var out []state.NodeRecord
	for _, it := range items {
		var n state.NodeRecord
		if err := json.Unmarshal(it.Value, &n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}
