// SPDX-License-Identifier: GPL-3.0-only

package plan_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/test/fakes"
)

func testSet() *spec.ResourceSet {
	return &spec.ResourceSet{
		SchemaVersion: spec.SchemaVersion,
		Name:          "demo",
		ID:            "setid001",
		Cloud:         spec.CloudAWS,
		Region:        "fake-1",
		CIDR:          "10.1.0.0/16",
		SSHKey:        spec.SSHKey{Name: "k", PublicKey: "ssh-ed25519 AAA test"},
		InstanceGroups: []spec.InstanceGroup{{
			Name: "web", Count: 2, Placement: spec.Placement{Mode: spec.PlacementMulti},
			OS: spec.OS{Distro: "ubuntu", Version: "24.04"}, Shape: spec.Shape{CPU: 4, MemoryGiB: 16},
			Storage: spec.Storage{RootGiB: 128},
		}},
	}
}

func TestPlanGoldenCreate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	set := testSet()
	fc := fakes.DefaultFake(provider.CloudContext{Region: "fake-1"})
	require.NoError(t, plan.Prepare(ctx, set, fc))
	resources, err := plan.Build(set, "")
	require.NoError(t, err)
	p, err := plan.Diff("demo", resources, nil)
	require.NoError(t, err)
	got := p.Summary()
	require.Contains(t, got, "+ network network")
	require.Contains(t, got, "+ node node/web-01")
}
