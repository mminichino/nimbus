// SPDX-License-Identifier: GPL-3.0-only

//go:build e2e

package e2e

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/sshkeys"
)

func TestSmokeAWSLifecycle(t *testing.T) {
	if os.Getenv("NIMBUS_E2E_AWS") != "1" {
		t.Skip("set NIMBUS_E2E_AWS=1 to run live AWS smoke (requires credentials)")
	}
	region := os.Getenv("NIMBUS_AWS_REGION")
	if region == "" {
		region = "us-east-1"
	}

	r := NewRunner(t)
	r.ExtraEnv = append(r.ExtraEnv, "NIMBUS_AWS_LIVE=1")
	setName := "e2e-aws-smoke"

	keyPath := r.StateDir + "/id_ed25519"
	_, err := sshkeys.GenerateEd25519(keyPath)
	require.NoError(t, err)

	r.RunOK(t,
		"set", "create", setName,
		"--non-interactive",
		"--cloud", "aws", "--region", region,
		"--cidr", "10.31.0.0/16",
		"--ssh-key", keyPath,
		"--allow-cidr", "203.0.113.0/24",
		"--group", "name=web,count=1,az="+region+"a,os=ubuntu-24.04,shape=4x16",
		"--profile", "none",
		"--tag", "nimbus-e2e=true",
	)

	t.Cleanup(func() {
		_, _, code := r.Run(t, "destroy", setName, "--auto-approve")
		if code == 0 {
			_, _, _ = r.Run(t, "set", "delete", setName, "--force-forget")
		}
	})

	r.RunOK(t, "deploy", setName, "--auto-approve", "--skip-init")
	r.RunOK(t, "status", setName)
	r.RunOK(t, "destroy", setName, "--auto-approve")
	r.RunOK(t, "set", "delete", setName)
}
