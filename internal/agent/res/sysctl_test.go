// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
)

func TestSysctlIdempotent(t *testing.T) {
	fs := afero.NewMemMapFs()
	runner := &cmdrun.Fake{
		Responses: map[string]cmdrun.Response{
			"sysctl": {Stdout: "1\n", ExitCode: 0},
		},
	}
	s := &Sysctl{
		Meta: Meta{KindName: "sysctl", ResID: "sw", RecipeName: "swappiness-low"},
		Cfg: SysctlConfig{
			RecipeName: "swappiness-low",
			Settings:   map[string]string{"vm.swappiness": "1"},
		},
		FS:     fs,
		Runner: runner,
	}
	fac := facts.Facts{Init: "systemd"}
	ctx := context.Background()
	ok, err := s.CheckApply(ctx, fac, true)
	require.NoError(t, err)
	require.False(t, ok)
	// Live sysctl now matches; second apply converged.
	runner.Responses["sysctl"] = cmdrun.Response{Stdout: "1\n", ExitCode: 0}
	ok, err = s.CheckApply(ctx, fac, true)
	require.NoError(t, err)
	require.True(t, ok)
}
