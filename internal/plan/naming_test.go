// SPDX-License-Identifier: GPL-3.0-only

package plan_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/plan"
)

func TestCloudNameAndTruncate(t *testing.T) {
	t.Parallel()
	require.True(t, strings.HasPrefix(plan.CloudName("demo", "network", "", 64), "nb-demo-network"))
	long := plan.CloudName("very-long-set-name-for-testing", "fw.group", "app-backend", 32)
	require.LessOrEqual(t, len(long), 32)
}

func TestNodeLogicalID(t *testing.T) {
	t.Parallel()
	require.Equal(t, "node/web-01", plan.NodeLogicalID("web", 1))
}
