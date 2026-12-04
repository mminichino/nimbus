// SPDX-License-Identifier: GPL-3.0-only

package testutil

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

func OpenStore(t *testing.T) state.Store {
	t.Helper()
	s, err := state.Open(context.Background(), state.OpenOptions{Dir: filepath.Join(t.TempDir(), "state")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func WriteSpec(t *testing.T, s state.Store, set *spec.ResourceSet) {
	t.Helper()
	ctx := context.Background()
	if set.SchemaVersion == 0 {
		set.SchemaVersion = spec.SchemaVersion
	}
	if set.ID == "" {
		set.ID = "test-set-id"
	}
	now := time.Now().UTC()
	if set.CreatedAt.IsZero() {
		set.CreatedAt = now
	}
	set.UpdatedAt = now
	raw, err := json.Marshal(set)
	require.NoError(t, err)
	key := state.SetSpecKey(set.Name)
	cur, err := s.Get(ctx, key)
	var expect uint64
	if state.IsNotFound(err) {
		expect = 0
	} else {
		require.NoError(t, err)
		expect = cur.Rev
	}
	_, err = s.Put(ctx, key, raw, expect)
	require.NoError(t, err)
}

func DemoSpec() *spec.ResourceSet {
	return &spec.ResourceSet{
		SchemaVersion: spec.SchemaVersion,
		Name:          "demo",
		ID:            "01TESTSETID000000000000001",
		Cloud:         spec.CloudAWS,
		Region:        "fake-1",
		CIDR:          "10.1.0.0/16",
		SSHKey:        spec.SSHKey{Name: "demo", PublicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHRlc3QgdGVzdA=="},
		InstanceGroups: []spec.InstanceGroup{{
			Name: "web", Count: 2, Placement: spec.Placement{Mode: spec.PlacementMulti},
			OS: spec.OS{Distro: "ubuntu", Version: "24.04"}, Shape: spec.Shape{CPU: 4, MemoryGiB: 16},
			Storage: spec.Storage{RootGiB: 128},
		}},
	}
}
