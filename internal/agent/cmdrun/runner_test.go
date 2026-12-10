// SPDX-License-Identifier: GPL-3.0-only

package cmdrun_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
)

func TestMergeEnvDeduplicatesKeysAndPrependsPath(t *testing.T) {
	t.Parallel()
	base := []string{
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin",
		"LANG=C.UTF-8",
		"FOO=old",
	}
	got := cmdrun.MergeEnv(
		base,
		map[string]string{"FOO": "new", "BAR": "baz"},
		[]string{"/opt/couchbase/bin", "/usr/local/bin"},
	)

	kv := map[string]string{}
	pathCount := 0
	for _, e := range got {
		k, v, ok := strings.Cut(e, "=")
		require.True(t, ok)
		if k == "PATH" {
			pathCount++
		}
		kv[k] = v
	}
	require.Equal(t, 1, pathCount, "PATH must not appear more than once")
	require.Equal(t, "new", kv["FOO"])
	require.Equal(t, "baz", kv["BAR"])
	require.Equal(t, "C.UTF-8", kv["LANG"])
	require.Equal(t, "/opt/couchbase/bin:/usr/local/bin:/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin", kv["PATH"])
}

func TestMergeEnvOverrideAndPrepend(t *testing.T) {
	t.Parallel()
	base := []string{"PATH=/usr/bin:/bin"}
	got := cmdrun.MergeEnv(
		base,
		map[string]string{"PATH": "/custom/bin:/usr/bin"},
		[]string{"/opt/first/bin", "/custom/bin"},
	)
	var pathVal string
	for _, e := range got {
		if strings.HasPrefix(e, "PATH=") {
			pathVal = strings.TrimPrefix(e, "PATH=")
		}
	}
	require.Equal(t, "/opt/first/bin:/custom/bin:/usr/bin", pathVal)
}
