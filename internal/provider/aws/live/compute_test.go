// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/provider"
)

func TestBuildClientTokenScopedAndUnique(t *testing.T) {
	t.Parallel()
	// Distinct idempotency tokens for the same logical ID (redeploy/replace) must never collide.
	t1 := buildClientToken(provider.ComputeCreateRequest{
		LogicalID:        "node/cb-01",
		IdempotencyToken: "aaaa1111bbbb2222",
		Tags:             map[string]string{"nimbus-set-id": "01SET1"},
	})
	t2 := buildClientToken(provider.ComputeCreateRequest{
		LogicalID:        "node/cb-01",
		IdempotencyToken: "cccc3333dddd4444",
		Tags:             map[string]string{"nimbus-set-id": "01SET1"},
	})
	require.NotEqual(t, t1, t2)
	require.LessOrEqual(t, len(t1), 64)
	require.LessOrEqual(t, len(t2), 64)

	// Without IdempotencyToken, random nonce prevents 24-hour EC2 ClientToken collisions across runs.
	t3 := buildClientToken(provider.ComputeCreateRequest{LogicalID: "node/cb-01"})
	t4 := buildClientToken(provider.ComputeCreateRequest{LogicalID: "node/cb-01"})
	require.NotEqual(t, t3, t4)
	require.LessOrEqual(t, len(t3), 64)
}
