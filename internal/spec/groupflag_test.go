// SPDX-License-Identifier: GPL-3.0-only

package spec_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/spec"
)

func TestParseGroupFlagOK(t *testing.T) {
	t.Parallel()
	g, err := spec.ParseGroupFlag("name=app,count=3,az=multi,os=ubuntu-24.04,shape=8x32,root=128,data=2x512,ports=tcp:8080;tcp:9000-9100@set")
	require.NoError(t, err)
	require.Equal(t, "app", g.Name)
	require.Equal(t, 3, g.Count)
	ig, machine, err := g.ToInstanceGroup()
	require.NoError(t, err)
	require.Equal(t, spec.PlacementMulti, ig.Placement.Mode)
	require.Empty(t, machine)
	require.Len(t, ig.Ports, 2)
	require.Equal(t, spec.PortSourceSet, ig.Ports[1].Source)
}

func TestParseGroupFlagMachine(t *testing.T) {
	t.Parallel()
	g, err := spec.ParseGroupFlag("name=db,count=1,az=fake-1a,os=rhel-10,shape=16x128,machine=m7i.16x128")
	require.NoError(t, err)
	_, machine, err := g.ToInstanceGroup()
	require.NoError(t, err)
	require.Equal(t, "m7i.16x128", machine)
}

func TestParseGroupFlagErrors(t *testing.T) {
	t.Parallel()
	_, err := spec.ParseGroupFlag("count=1,az=multi,os=ubuntu-24.04,shape=4x16")
	require.Error(t, err)
	_, err = spec.ParseGroupFlag("name=x,bad=1,az=multi,os=ubuntu-24.04,shape=4x16")
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "unknown key"))
}

func TestParseTagFlag(t *testing.T) {
	t.Parallel()
	k, v, err := spec.ParseTagFlag("owner=jdoe")
	require.NoError(t, err)
	require.Equal(t, "owner", k)
	require.Equal(t, "jdoe", v)
	_, _, err = spec.ParseTagFlag("bad")
	require.Error(t, err)
}

func FuzzParseGroupFlag(f *testing.F) {
	f.Add("name=a,count=1,az=multi,os=ubuntu-24.04,shape=4x16")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		g, err := spec.ParseGroupFlag(s)
		if err != nil {
			return
		}
		_, _, err = g.ToInstanceGroup()
		require.NoError(t, err)
	})
}

func FuzzParseTagFlag(f *testing.F) {
	f.Add("a=b")
	f.Fuzz(func(t *testing.T, s string) {
		if k, v, err := spec.ParseTagFlag(s); err == nil {
			require.NotEmpty(t, k)
			require.NotEmpty(t, v)
		}
	})
}
