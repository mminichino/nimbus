// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
)

func TestPackageIdempotent(t *testing.T) {
	runner := &cmdrun.Fake{
		Responses: map[string]cmdrun.Response{
			"dpkg-query": {Stdout: "install ok installed", ExitCode: 0},
		},
	}
	f := facts.Facts{PkgManager: "apt", Init: "systemd"}
	p := &Package{
		Meta:   Meta{KindName: "package", ResID: "pkg", RecipeName: "test"},
		Cfg:    PackageConfig{Names: []string{"jq"}, State: "present"},
		Runner: runner,
	}
	ctx := context.Background()
	ok, err := p.CheckApply(ctx, f, true)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = p.CheckApply(ctx, f, true)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestPackageInstallThenConverged(t *testing.T) {
	runner2 := &countingRunner{
		queryInstalled: []bool{false, true},
	}
	f := facts.Facts{PkgManager: "apt", Init: "systemd"}
	p := &Package{
		Meta:   Meta{KindName: "package", ResID: "pkg", RecipeName: "test"},
		Cfg:    PackageConfig{Names: []string{"jq"}, State: "present"},
		Runner: runner2,
	}
	ctx := context.Background()
	ok, err := p.CheckApply(ctx, f, true)
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = p.CheckApply(ctx, f, true)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 1, runner2.installs)
}

type countingRunner struct {
	queryInstalled []bool
	q              int
	installs       int
}

func (c *countingRunner) Run(ctx context.Context, name string, args ...string) (string, string, int, error) {
	_ = ctx
	if name == "dpkg-query" {
		installed := false
		if c.q < len(c.queryInstalled) {
			installed = c.queryInstalled[c.q]
		}
		c.q++
		if installed {
			return "install ok installed", "", 0, nil
		}
		return "", "", 0, nil
	}
	if name == "apt-get" {
		c.installs++
		return "", "", 0, nil
	}
	return "", "", 0, nil
}
