// SPDX-License-Identifier: GPL-3.0-only

package log_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/log"
)

func TestRedact(t *testing.T) {
	t.Parallel()
	pem := "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----"
	require.Contains(t, log.Redact(pem), "[REDACTED PEM]")
	require.Contains(t, log.Redact("Authorization: Bearer abcdefghijklmnop"), "[REDACTED]")
	require.Contains(t, log.Redact("password=hunter2"), "[REDACTED]")
	require.Contains(t, log.Redact("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIVeryLongLookingKeyMaterialHere user"), "[REDACTED KEY]")
}
