// SPDX-License-Identifier: GPL-3.0-only

package bootstrap

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	glssh "github.com/gliderlabs/ssh"
	"github.com/pkg/sftp"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/mminichino/nimbus/internal/profile"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/sshkeys"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/internal/version"
)

func startSSHServer(t *testing.T, keyPath string) (host string, port int, cleanup func()) {
	t.Helper()
	_ = keyPath
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port = atoi(portStr)
	_ = ln.Close()

	hostSigner, err := gosshHostKey()
	require.NoError(t, err)
	srv := &glssh.Server{
		Addr:             ln.Addr().String(),
		PublicKeyHandler: func(_ glssh.Context, _ glssh.PublicKey) bool { return true },
		Handler: func(sess glssh.Session) {
			cmd := strings.Join(sess.Command(), " ")
			writeOK(sess, cmd)
		},
		SubsystemHandlers: map[string]glssh.SubsystemHandler{
			"sftp": func(sess glssh.Session) {
				server, err := sftp.NewServer(sess)
				if err != nil {
					return
				}
				_ = server.Serve()
				_ = server.Close()
			},
		},
	}
	srv.AddHostKey(hostSigner)
	go func() { _ = srv.ListenAndServe() }()
	time.Sleep(50 * time.Millisecond)
	return host, port, func() { _ = srv.Close() }
}

func writeOK(sess glssh.Session, cmd string) {
	switch {
	case strings.Contains(cmd, "mkdir -p"):
		path := strings.TrimSpace(strings.TrimPrefix(cmd, "mkdir -p"))
		path = strings.Trim(path, "'")
		_ = os.MkdirAll(path, 0o755)
	case strings.HasPrefix(cmd, "cp "):
		parts := strings.Fields(cmd)
		if len(parts) >= 3 {
			src := strings.Trim(parts[1], "'")
			dst := strings.Trim(parts[2], "'")
			data, err := os.ReadFile(src)
			if err == nil {
				_ = os.MkdirAll(filepath.Dir(dst), 0o755)
				_ = os.WriteFile(dst, data, 0o755)
			}
		}
	case strings.Contains(cmd, "uname -m"):
		_, _ = sess.Write([]byte("x86_64\n"))
	case strings.Contains(cmd, "mktemp -d"):
		d, err := os.MkdirTemp("", "nimbus-stage-*")
		if err != nil {
			_, _ = sess.Write([]byte(err.Error()))
			return
		}
		_, _ = sess.Write([]byte(d + "\n"))
	case strings.Contains(cmd, "nimbus-agent run"):
		_, _ = sess.Write([]byte(`{"type":"RunReport","report":{"runID":"t1","success":true,"changed":0,"failed":0,"skipped":0}}` + "\n"))
	case strings.Contains(cmd, "sha256sum"):
		// unknown hash -> forces upload
		_, _ = sess.Write([]byte("deadbeef\n"))
	default:
		_, _ = sess.Write([]byte("ok\n"))
	}
}

func gosshHostKey() (gossh.Signer, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return gossh.NewSignerFromKey(key)
}

func atoi(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}

func TestBootstrapUploadAndRun(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	_, err := sshkeys.GenerateEd25519(keyPath)
	require.NoError(t, err)
	host, port, stop := startSSHServer(t, keyPath)
	defer stop()

	storeDir := filepath.Join(dir, "state")
	s, err := state.Open(ctx, state.OpenOptions{Dir: storeDir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	set := &spec.ResourceSet{
		SchemaVersion: 1, Name: "demo", Cloud: spec.CloudFake, Region: "fake-1",
		Profile: "base", SSHKey: spec.SSHKey{PrivateKeyPath: keyPath},
		InstanceGroups: []spec.InstanceGroup{{Name: "app", Count: 1}},
	}
	_, err = state.PutJSON(ctx, s, state.SetSpecKey("demo"), set, 0)
	require.NoError(t, err)
	node := state.NodeRecord{SchemaVersion: 1, Name: "app-1", PublicIP: host, SSHUser: "test", InitStatus: "pending"}
	_, err = state.PutJSON(ctx, s, state.SetNodeKey("demo", "app-1"), node, 0)
	require.NoError(t, err)

	agentPath := filepath.Join(dir, "nimbus-agent")
	require.NoError(t, os.WriteFile(agentPath, []byte("#!/bin/sh\nexit 0\n"), 0o755))

	cfg := Config{
		Store: s, SetName: "demo", Set: set, AgentPath: agentPath, AgentVer: version.Agent().Version,
		RemoteDir: "/tmp/nimbus-test", SSHPort: port, SkipCloudInit: true, NoSudo: true, SSHTimeout: 20 * time.Second,
	}
	results, err := Run(ctx, cfg, Options{Force: true, Parallelism: 1})
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, "ok", results[0].Status, results[0].Error)

	updated, rev, err := state.GetJSON[state.NodeRecord](ctx, s, state.SetNodeKey("demo", "app-1"))
	require.NoError(t, err)
	require.Equal(t, "ok", updated.InitStatus)
	require.NotEmpty(t, updated.HostKey)

	updated.HostKey = "bad"
	_, err = state.PutJSON(ctx, s, state.SetNodeKey("demo", "app-1"), updated, rev)
	require.NoError(t, err)
	results, err = Run(ctx, cfg, Options{Force: true, Parallelism: 1})
	require.NoError(t, err)
	require.Equal(t, "failed", results[0].Status)
}

func TestBootstrapSkipSameHash(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	_, err := sshkeys.GenerateEd25519(keyPath)
	require.NoError(t, err)
	host, port, stop := startSSHServer(t, keyPath)
	defer stop()

	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	set := &spec.ResourceSet{
		SchemaVersion: 1, Name: "demo", Cloud: spec.CloudFake, Region: "fake-1",
		Profile: "base", SSHKey: spec.SSHKey{PrivateKeyPath: keyPath},
		InstanceGroups: []spec.InstanceGroup{{Name: "app", Count: 1}},
	}
	p, err := profile.LoadBuiltin("base")
	require.NoError(t, err)
	cat := recipe.NewCatalog(s)
	_, hash, err := cat.ResolveBundle(ctx, recipe.ResolveInput{
		RunID: "x", Profile: p,
		Node: recipe.NodeContext{SetName: "demo", Group: "app", Name: "app-1", PublicIP: host},
	})
	require.NoError(t, err)

	init := &state.NodeInit{
		Status: "ok", Profile: "base", BundleHash: hash, AgentVersion: version.Agent().Version,
		RunID: "prev", StartedAt: time.Now().UTC(), FinishedAt: time.Now().UTC(),
	}
	node := state.NodeRecord{
		SchemaVersion: 1, Name: "app-1", PublicIP: host, SSHUser: "test",
		InitStatus: "ok", Init: init,
	}
	_, err = state.PutJSON(ctx, s, state.SetNodeKey("demo", "app-1"), node, 0)
	require.NoError(t, err)

	cfg := Config{
		Store: s, SetName: "demo", Set: set, AgentPath: filepath.Join(dir, "n/a"),
		AgentVer:  version.Agent().Version,
		RemoteDir: "/tmp/nimbus-skip", SSHPort: port, SkipCloudInit: true, NoSudo: true,
	}
	results, err := Run(ctx, cfg, Options{Parallelism: 1})
	require.NoError(t, err)
	require.Equal(t, "skipped", results[0].Status)
}

func TestDryRunInit(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := state.Open(ctx, state.OpenOptions{Dir: dir})
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	set := &spec.ResourceSet{
		SchemaVersion: 1, Name: "demo", Profile: "base",
		InstanceGroups: []spec.InstanceGroup{{Name: "app", Count: 1}},
	}
	_, err = state.PutJSON(ctx, s, state.SetNodeKey("demo", "app-1"), state.NodeRecord{Name: "app-1"}, 0)
	require.NoError(t, err)
	cfg := Config{Store: s, SetName: "demo", Set: set}
	out, err := Run(ctx, cfg, Options{DryRun: true})
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, "dry-run", out[0].Status)
}
