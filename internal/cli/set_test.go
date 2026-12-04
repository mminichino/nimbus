// SPDX-License-Identifier: GPL-3.0-only

package cli_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/cli"
	"github.com/mminichino/nimbus/internal/set"
	"github.com/mminichino/nimbus/internal/sshkeys"
	"github.com/mminichino/nimbus/internal/state"

	_ "github.com/mminichino/nimbus/test/fakes"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nimbus-logs-*")
	if err == nil {
		_ = os.Setenv("NIMBUS_LOG_DIR", dir)
	}
	os.Exit(m.Run())
}

func TestSetCreateShowRoundtrip(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	_, err := sshkeys.GenerateEd25519(keyPath)
	require.NoError(t, err)

	argv := []string{
		"nimbus", "--state-dir", dir,
		"set", "create", "web-tier",
		"--non-interactive",
		"--cloud", "fake", "--region", "fake-1",
		"--cidr", "10.20.0.0/16",
		"--ssh-key", keyPath,
		"--group", "name=app,count=3,az=multi,os=ubuntu-24.04,shape=8x32,root=128,data=2x512,ports=tcp:8080;tcp:9000-9100@set",
		"--group", "name=db,count=3,az=fake-1a,os=rhel-10,shape=16x128,data=1x1024",
		"--profile", "base",
		"--tag", "owner=jdoe", "--tag", "cost-center=1234",
	}
	require.Equal(t, 0, runRoot(t, argv))

	open := func() state.Store {
		s, err := state.Open(context.Background(), state.OpenOptions{Dir: dir})
		require.NoError(t, err)
		return s
	}
	s := open()
	rs, _, err := set.Load(context.Background(), s, "web-tier")
	require.NoError(t, err)
	require.NotNil(t, rs.InstanceGroups[0].Resolved)
	require.Equal(t, "app", rs.InstanceGroups[0].Name)
	_ = s.Close()

	yb, err := yaml.Marshal(rs)
	require.NoError(t, err)
	specPath := filepath.Join(dir, "set.yaml")
	require.NoError(t, os.WriteFile(specPath, yb, 0o644))

	argv = []string{
		"nimbus", "--state-dir", dir, "set", "delete", "web-tier", "--force-forget",
	}
	require.Equal(t, 0, runRoot(t, argv))

	argv = []string{
		"nimbus", "--state-dir", dir,
		"set", "create", "-f", specPath,
	}
	require.Equal(t, 0, runRoot(t, argv))

	s = open()
	t.Cleanup(func() { _ = s.Close() })
	rs2, _, err := set.Load(context.Background(), s, "web-tier")
	require.NoError(t, err)
	require.Equal(t, rs.Name, rs2.Name)
	require.Equal(t, rs.CIDR, rs2.CIDR)
	require.Equal(t, len(rs.InstanceGroups), len(rs2.InstanceGroups))
}

func TestSetCLIRoundtrip(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	_, err := sshkeys.GenerateEd25519(keyPath)
	require.NoError(t, err)

	argv := []string{
		"nimbus", "--state-dir", dir,
		"set", "create", "cli-demo",
		"-n", "--cloud", "fake", "--region", "fake-1", "--cidr", "10.21.0.0/16",
		"--ssh-key", keyPath,
		"--group", "name=app,count=2,az=multi,os=ubuntu-24.04,shape=4x16",
	}
	require.Equal(t, 0, runRoot(t, argv))

	out := captureStdout(t, []string{
		"nimbus", "--state-dir", dir, "set", "cli", "cli-demo",
	})
	require.Contains(t, out, "nimbus set create cli-demo")
	require.Contains(t, out, "--cloud fake")
	require.Contains(t, out, "--non-interactive")
}

func runRoot(t *testing.T, argv []string) int {
	t.Helper()
	old := os.Args
	os.Args = argv
	defer func() { os.Args = old }()
	return cli.Execute()
}

func captureStdout(t *testing.T, argv []string) string {
	t.Helper()
	old := os.Args
	r, w, err := os.Pipe()
	require.NoError(t, err)
	oldOut := os.Stdout
	os.Stdout = w
	os.Args = argv
	done := make(chan struct{})
	var buf bytes.Buffer
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()
	code := cli.Execute()
	os.Args = old
	_ = w.Close()
	os.Stdout = oldOut
	<-done
	require.Equal(t, 0, code)
	return strings.TrimSpace(buf.String())
}
