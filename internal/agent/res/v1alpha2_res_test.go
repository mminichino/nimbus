// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
)

func TestExecExtensions(t *testing.T) {
	ctx := context.Background()
	fs := afero.NewMemMapFs()

	// Validate rejects multiple or zero command modes.
	bad := &Exec{Cfg: ExecConfig{Command: "a", Script: "b"}}
	require.Error(t, bad.Validate(facts.Facts{}))

	// Script with env and retries succeeding on 2nd attempt.
	calls := 0
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, opts cmdrun.RunOpts) (string, string, int, error) {
			calls++
			require.Equal(t, "/bin/bash", opts.Name)
			require.Equal(t, "val1", opts.Env["SPEC_VAR"])
			require.Equal(t, "override", opts.Env["LOCAL_VAR"])
			if calls == 1 {
				return "", "transient", 1, nil
			}
			return "ok-output\n", "", 0, nil
		},
	}
	e := &Exec{
		Cfg: ExecConfig{
			Script:      "echo hi",
			Interpreter: "/bin/bash -e",
			Env:         map[string]string{"LOCAL_VAR": "override"},
			Retries:     &ExecRetries{Count: 3, Delay: "1ms"},
		},
		DefaultEnv: map[string]string{"SPEC_VAR": "val1", "LOCAL_VAR": "base"},
		Runner:     fake,
		FS:         fs,
	}
	require.NoError(t, e.Validate(facts.Facts{}))
	conv, err := e.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.False(t, conv)
	require.Equal(t, 2, calls)
	require.Equal(t, "ok-output\n", e.ResourceResult().Stdout)
	require.Equal(t, 0, e.ResourceResult().RC)
}

func TestDownloadAndIdempotency(t *testing.T) {
	ctx := context.Background()
	fs := afero.NewMemMapFs()

	// Create a tar.gz containing a single binary "mytool".
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	content := []byte("#!/bin/sh\necho hi\n")
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "bin/mytool", Mode: 0o755, Size: int64(len(content))}))
	_, err := tw.Write(content)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	archiveBytes := buf.Bytes()
	sum := sha256.Sum256(archiveBytes)
	archiveSHA := hex.EncodeToString(sum[:])

	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write(archiveBytes)
	}))
	defer srv.Close()

	d := &Download{
		Meta: Meta{RecipeName: "r", ResID: "tool"},
		Cfg: DownloadConfig{
			URL:     srv.URL + "/tool.tar.gz",
			Dest:    "/usr/local/bin",
			SHA256:  archiveSHA,
			Mode:    "0755",
			Extract: &DownloadExtract{Files: []string{"mytool"}},
		},
		FS:         fs,
		HTTPClient: srv.Client(),
		StateDir:   "/state",
	}
	require.NoError(t, d.Validate(facts.Facts{}))

	// First run downloads and extracts.
	conv, err := d.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.False(t, conv)
	require.Equal(t, 1, hits)
	got, err := afero.ReadFile(fs, "/usr/local/bin/mytool")
	require.NoError(t, err)
	require.Equal(t, content, got)

	// Second run converges with 0 HTTP calls.
	conv, err = d.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.True(t, conv)
	require.Equal(t, 1, hits)
}

func TestFileBlockIdempotent(t *testing.T) {
	ctx := context.Background()
	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/root/.bashrc", []byte("export FOO=1\n"), 0o644))

	fb := &FileBlock{
		Cfg: FileBlockConfig{
			Path:    "/root/.bashrc",
			Marker:  "nimbus test",
			Content: "export PATH=/opt/bin:$PATH",
		},
		FS: fs,
	}
	require.NoError(t, fb.Validate(facts.Facts{}))

	conv, err := fb.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.False(t, conv)

	// Second run reports converged (0 changed).
	conv, err = fb.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.True(t, conv)

	data, err := afero.ReadFile(fs, "/root/.bashrc")
	require.NoError(t, err)
	require.Contains(t, string(data), "# BEGIN nimbus test")
	require.Contains(t, string(data), "export PATH=/opt/bin:$PATH")
	require.Contains(t, string(data), "# END nimbus test")

	// Absent removes the block cleanly.
	fb.Cfg.State = "absent"
	conv, err = fb.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.False(t, conv)
	data, _ = afero.ReadFile(fs, "/root/.bashrc")
	require.Equal(t, "export FOO=1\n", string(data))
}

func TestFactAndAssertAndWait(t *testing.T) {
	ctx := context.Background()

	// Fact with command + text.
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, _ cmdrun.RunOpts) (string, string, int, error) {
			return "node-xyz\n", "", 0, nil
		},
	}
	fa := &Fact{Cfg: FactConfig{Command: "cat /id", Key: "nodeId"}, Runner: fake}
	require.NoError(t, fa.Validate(facts.Facts{}))
	_, err := fa.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.Equal(t, "node-xyz", fa.PublishedFacts()["nodeId"])

	// Assert pass and fail.
	aOK := &Assert{Cfg: AssertConfig{That: `eq .os "debian"`, Message: "bad"}, Env: map[string]any{"os": "debian"}}
	require.NoError(t, aOK.Validate(facts.Facts{}))
	conv, err := aOK.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.True(t, conv)

	aFail := &Assert{Cfg: AssertConfig{That: `eq .os "debian"`, Message: "need debian"}, Env: map[string]any{"os": "redhat"}}
	_, err = aFail.CheckApply(ctx, facts.Facts{}, true)
	require.ErrorContains(t, err, "need debian")

	// Wait TCP against an ephemeral listener.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	w := &Wait{Cfg: WaitConfig{TCP: ln.Addr().String(), Timeout: "2s", Interval: "50ms"}}
	require.NoError(t, w.Validate(facts.Facts{}))
	conv, err = w.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.True(t, conv)

	// Wait HTTP against httptest.
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	wHTTP := &Wait{Cfg: WaitConfig{HTTP: srv.URL, Timeout: "2s", Interval: "50ms"}, HTTPClient: srv.Client()}
	conv, err = wHTTP.CheckApply(ctx, facts.Facts{}, true)
	require.NoError(t, err)
	require.True(t, conv)
}

func TestSnapPackageAndPackageUpgrade(t *testing.T) {
	ctx := context.Background()
	fs := afero.NewMemMapFs()

	installed := false
	fake := &cmdrun.Fake{
		Handler: func(_ context.Context, opts cmdrun.RunOpts) (string, string, int, error) {
			if opts.Name == "snap" && len(opts.Args) >= 2 && opts.Args[0] == "list" {
				if installed {
					return "astral-uv 1.0", "", 0, nil
				}
				return "", "", 1, nil
			}
			if opts.Name == "snap" && len(opts.Args) >= 3 && opts.Args[0] == "install" && opts.Args[2] == "--classic" {
				installed = true
				return "", "", 0, nil
			}
			return "", "", 0, nil
		},
	}

	p := &Package{
		Cfg:    PackageConfig{Manager: "snap", Names: []string{"astral-uv"}, Options: map[string]any{"classic": true}},
		Runner: fake,
	}
	require.NoError(t, p.Validate(facts.Facts{PkgManager: "apt"}))
	conv, err := p.CheckApply(ctx, facts.Facts{PkgManager: "apt"}, true)
	require.NoError(t, err)
	require.False(t, conv)

	// Second run converges.
	conv, err = p.CheckApply(ctx, facts.Facts{PkgManager: "apt"}, true)
	require.NoError(t, err)
	require.True(t, conv)

	// package.update with upgrade: true
	zero := 0
	pu := &PackageUpdate{
		Cfg:       PackageUpdateConfig{MaxAgeHours: &zero, Upgrade: true},
		Runner:    fake,
		FS:        fs,
		StampPath: "/stamp",
	}
	conv, err = pu.CheckApply(ctx, facts.Facts{PkgManager: "apt"}, true)
	require.NoError(t, err)
	require.False(t, conv)
}
