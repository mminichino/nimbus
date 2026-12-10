// SPDX-License-Identifier: GPL-3.0-only

package plan_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

type stubCatalog struct {
	provider.Catalog
	qv  provider.QuotaView
	err error
}

func (s stubCatalog) Quotas(_ context.Context, _ string) (provider.QuotaView, error) {
	return s.qv, s.err
}

func sampleSet(cloud spec.Cloud, region string) *spec.ResourceSet {
	return &spec.ResourceSet{
		Name:   "demo",
		Cloud:  cloud,
		Region: region,
		InstanceGroups: []spec.InstanceGroup{
			{
				Name:    "db",
				Count:   3,
				Shape:   spec.Shape{CPU: 4, MemoryGiB: 16},
				Storage: spec.Storage{RootGiB: 128, DataDisks: spec.DataDisks{Count: 1, SizeGiB: 100}},
			},
		},
	}
}

func sampleCreatePlan() *plan.Plan {
	return &plan.Plan{
		SetName: "demo",
		Actions: []plan.Action{
			{Action: plan.ActionCreate, Kind: plan.KindNetwork, LogicalID: "demo/network"},
			{Action: plan.ActionCreate, Kind: plan.KindNode, LogicalID: "demo/node/db-01", Desired: map[string]any{"group": "db"}},
			{Action: plan.ActionCreate, Kind: plan.KindNode, LogicalID: "demo/node/db-02", Desired: map[string]any{"group": "db"}},
			{Action: plan.ActionCreate, Kind: plan.KindNode, LogicalID: "demo/node/db-03", Desired: map[string]any{"group": "db"}},
		},
	}
}

func TestPreflightVPCQuotaExceeded(t *testing.T) {
	t.Parallel()
	cat := stubCatalog{qv: provider.QuotaView{VPCs: 5, VPCsUsed: 5, VCPUOnDemand: 256, VCPUUsed: 0}}
	rep, err := plan.Preflight(context.Background(), sampleSet(spec.CloudAWS, "us-west-2"), sampleCreatePlan(), cat)
	require.Error(t, err)
	require.True(t, errors.Is(err, errs.ErrQuota))
	require.Equal(t, errs.ExitQuota, errs.ExitCode(err))
	require.Equal(t, "fail", rep.Checks[0].Status)
	require.Contains(t, err.Error(), "vpcs: need 1, used 5, limit 5 in us-west-2")
}

func TestPreflightVCPUQuotaExceeded(t *testing.T) {
	t.Parallel()
	cat := stubCatalog{qv: provider.QuotaView{VPCs: 5, VPCsUsed: 1, VCPUOnDemand: 16, VCPUUsed: 8}}
	_, err := plan.Preflight(context.Background(), sampleSet(spec.CloudGCP, "us-central1"), sampleCreatePlan(), cat)
	require.Error(t, err)
	require.True(t, errors.Is(err, errs.ErrQuota))
	require.Contains(t, err.Error(), "vcpus: need 12, used 8, limit 16")
}

func TestPreflightPassesWithinLimits(t *testing.T) {
	t.Parallel()
	cat := stubCatalog{qv: provider.QuotaView{
		VPCs: 5, VPCsUsed: 2,
		VCPUOnDemand: 64, VCPUUsed: 8,
		DiskGB: 2048, DiskGBUsed: 100,
		PublicIPs: 10, PublicIPsUsed: 2,
	}}
	rep, err := plan.Preflight(context.Background(), sampleSet(spec.CloudAzure, "westus2"), sampleCreatePlan(), cat)
	require.NoError(t, err)
	require.False(t, rep.Partial)
	require.Len(t, rep.Checks, 4)
	for _, c := range rep.Checks {
		require.Equal(t, "pass", c.Status)
	}
}

func TestPreflightSkipsDestroyAndNoop(t *testing.T) {
	t.Parallel()
	cat := stubCatalog{qv: provider.QuotaView{VPCs: 5, VPCsUsed: 5}}
	p := &plan.Plan{
		SetName: "demo",
		Actions: []plan.Action{
			{Action: plan.ActionDelete, Kind: plan.KindNetwork, LogicalID: "demo/network"},
			{Action: plan.ActionNoop, Kind: plan.KindNode, LogicalID: "demo/node/db-01"},
		},
	}
	rep, err := plan.Preflight(context.Background(), sampleSet(spec.CloudAWS, "us-west-2"), p, cat)
	require.NoError(t, err)
	require.Empty(t, rep.Checks)
}

func TestPreflightGracefulOnQuotaError(t *testing.T) {
	t.Parallel()
	cat := stubCatalog{err: errors.New("403 forbidden")}
	rep, err := plan.Preflight(context.Background(), sampleSet(spec.CloudAWS, "us-east-2"), sampleCreatePlan(), cat)
	require.NoError(t, err)
	require.True(t, rep.Partial)
	require.Len(t, rep.Checks, 1)
	require.Equal(t, "warn", rep.Checks[0].Status)
}
