// SPDX-License-Identifier: GPL-3.0-only

//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const runTimeout = 5 * time.Minute

// Runner drives a compiled nimbus binary the way an operator would.
type Runner struct {
	Bin       string
	StateDir  string
	FakeStore string
	ExtraEnv  []string
}

// NewRunner builds or locates the nimbus binary and prepares an isolated state dir.
func NewRunner(t *testing.T) *Runner {
	t.Helper()
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	require.NoError(t, os.MkdirAll(stateDir, 0o755))
	fakeStore := filepath.Join(dir, "fake-cloud.json")

	bin := os.Getenv("NIMBUS_BIN")
	if bin == "" {
		bin = filepath.Join(dir, "nimbus")
		build := exec.Command("go", "build", "-o", bin, "./cmd/nimbus")
		build.Dir = repoRoot(t)
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		out, err := build.CombinedOutput()
		require.NoError(t, err, "build nimbus: %s", out)
	}

	return &Runner{Bin: bin, StateDir: stateDir, FakeStore: fakeStore}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(wd, "go.mod")); err == nil {
			return wd
		}
		parent := filepath.Dir(wd)
		require.NotEqual(t, parent, wd)
		wd = parent
	}
}

// Run executes nimbus with shared state-dir and fake persistence env.
func (r *Runner) Run(t *testing.T, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()

	argv := append([]string{"--state-dir", r.StateDir}, args...)
	cmd := exec.CommandContext(ctx, r.Bin, argv...)
	cmd.Env = append(os.Environ(), r.env()...)
	cmd.Env = append(cmd.Env, r.ExtraEnv...)

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	exit = 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		} else {
			require.NoError(t, err, "run %v\nstderr=%s", argv, errBuf.String())
		}
	}
	return strings.TrimSpace(outBuf.String()), strings.TrimSpace(errBuf.String()), exit
}

func (r *Runner) env() []string {
	logDir := filepath.Join(filepath.Dir(r.StateDir), "logs")
	_ = os.MkdirAll(logDir, 0o755)
	return []string{
		"NIMBUS_FAKE_STORE=" + r.FakeStore,
		"NIMBUS_LOG_DIR=" + logDir,
	}
}

// RunOK expects exit code 0.
func (r *Runner) RunOK(t *testing.T, args ...string) (stdout, stderr string) {
	t.Helper()
	out, errOut, code := r.Run(t, args...)
	require.Equal(t, 0, code, "nimbus %v failed (exit %d)\nstdout=%s\nstderr=%s", args, code, out, errOut)
	return out, errOut
}
