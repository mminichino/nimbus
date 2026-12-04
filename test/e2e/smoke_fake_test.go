// SPDX-License-Identifier: GPL-3.0-only

//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/sshkeys"
)

func TestSmokeFakeLifecycle(t *testing.T) {
	r := NewRunner(t)
	setName := "e2e-smoke"

	keyPath := r.StateDir + "/id_ed25519"
	_, err := sshkeys.GenerateEd25519(keyPath)
	require.NoError(t, err)

	r.RunOK(t,
		"set", "create", setName,
		"--non-interactive",
		"--cloud", "fake", "--region", "fake-1",
		"--cidr", "10.30.0.0/16",
		"--ssh-key", keyPath,
		"--allow-cidr", "203.0.113.0/24",
		"--group", "name=web,count=1,az=fake-1a,os=ubuntu-24.04,shape=4x16",
		"--profile", "none",
	)

	planOut, _ := r.RunOK(t, "plan", setName)
	require.Contains(t, planOut, "create")

	r.RunOK(t, "deploy", setName, "--auto-approve", "--skip-init")
	AssertInventoryMatchesState(t, r.StateDir, r.FakeStore, setName)

	statusOut, _ := r.RunOK(t, "status", setName, "-o", "json")
	require.Contains(t, statusOut, "resources")

	r.RunOK(t, "refresh", setName, "-o", "json")
	AssertInventoryMatchesState(t, r.StateDir, r.FakeStore, setName)

	r.RunOK(t, "destroy", setName, "--auto-approve", "-o", "json")
	afterDestroy, _ := r.RunOK(t, "status", setName, "-o", "json")
	require.Contains(t, afterDestroy, `"resources": 0`)

	r.RunOK(t, "set", "delete", setName)
}
