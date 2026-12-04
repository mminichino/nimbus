// SPDX-License-Identifier: GPL-3.0-only

package exec_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/exec"
	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/reconcile"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/test/fakes"
	"github.com/mminichino/nimbus/test/testutil"
)

func mutation() provider.Cloud {
	return fakes.AsMutation(fakes.DefaultFake(provider.CloudContext{Region: "fake-1"}))
}

func TestDeployCreateScaleDestroy(t *testing.T) {
	ctx := context.Background()
	store := testutil.OpenStore(t)
	set := testutil.DemoSpec()
	testutil.WriteSpec(t, store, set)
	cloud := mutation()
	cfg := exec.Config{Store: store, Cloud: cloud, SetName: set.Name, Set: set, SkipInit: true}
	p, resources, err := exec.BuildPlan(ctx, cfg, false, false)
	require.NoError(t, err)
	require.NotEmpty(t, p.Actions)
	sess, err := exec.NewSession(cfg, nil, "deploy")
	require.NoError(t, err)
	require.NoError(t, sess.Apply(ctx, p, resources))

	set.InstanceGroups[0].Count = 3
	testutil.WriteSpec(t, store, set)
	cfg.Set = set
	p, resources, err = exec.BuildPlan(ctx, cfg, false, false)
	require.NoError(t, err)
	require.Contains(t, p.Summary(), "node/web-03")
	sess, _ = exec.NewSession(cfg, nil, "deploy")
	require.NoError(t, sess.Apply(ctx, p, resources))

	set.InstanceGroups[0].Count = 1
	testutil.WriteSpec(t, store, set)
	cfg.Set = set
	p, resources, err = exec.BuildPlan(ctx, cfg, false, false)
	require.NoError(t, err)
	sess, _ = exec.NewSession(cfg, nil, "deploy")
	require.NoError(t, sess.Apply(ctx, p, resources))

	cfg.Destroy = true
	p, resources, err = exec.BuildPlan(ctx, cfg, false, true)
	require.NoError(t, err)
	sess, _ = exec.NewSession(cfg, nil, "destroy")
	require.NoError(t, sess.Apply(ctx, p, resources))
	records, err := state.ListResourceRecords(ctx, store, set.Name)
	require.NoError(t, err)
	require.Empty(t, records)
}

func TestDeployBlockedByLease(t *testing.T) {
	ctx := context.Background()
	store := testutil.OpenStore(t)
	set := testutil.DemoSpec()
	testutil.WriteSpec(t, store, set)
	lease, err := store.Lock(ctx, set.Name, state.LockInfo{Holder: "other", PID: 1, Acquired: time.Now().UTC()}, time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lease.Release(ctx) })
	_, err = exec.AcquireLock(ctx, store, set.Name, "deploy")
	require.Error(t, err)
}

func TestRefreshExternalDelete(t *testing.T) {
	ctx := context.Background()
	store := testutil.OpenStore(t)
	set := testutil.DemoSpec()
	testutil.WriteSpec(t, store, set)
	mc := fakes.AsMutation(fakes.DefaultFake(provider.CloudContext{Region: "fake-1"}))
	cfg := exec.Config{Store: store, Cloud: mc, SetName: set.Name, Set: set, SkipInit: true}
	p, resources, err := exec.BuildPlan(ctx, cfg, false, false)
	require.NoError(t, err)
	sess, _ := exec.NewSession(cfg, nil, "deploy")
	require.NoError(t, sess.Apply(ctx, p, resources))

	records, err := state.ListResourceRecords(ctx, store, set.Name)
	require.NoError(t, err)
	var victim state.ResourceRecord
	for _, r := range records {
		if r.Kind == plan.KindNode {
			victim = r
			break
		}
	}
	require.NotEmpty(t, victim.CloudID)
	mc.DeleteCloud(victim.CloudID)
	res, err := reconcile.Refresh(ctx, store, mc, set)
	require.NoError(t, err)
	require.NotEmpty(t, res.Removed)
}
