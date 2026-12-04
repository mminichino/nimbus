// SPDX-License-Identifier: GPL-3.0-only

package bootstrap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/mminichino/nimbus/internal/agent"
	"github.com/mminichino/nimbus/internal/recipe"
)

type dialOpts struct {
	Addr     string
	User     string
	KeyPath  string
	KnownKey string
	Timeout  time.Duration
}

// sshClient wraps an SSH session factory.
type sshClient struct {
	conn *ssh.Client
}

func (c *sshClient) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *sshClient) session() (*ssh.Session, error) {
	return c.conn.NewSession()
}

func dialSSH(ctx context.Context, opt dialOpts) (*sshClient, string, error) {
	signer, err := parsePrivateKey(opt.KeyPath)
	if err != nil {
		return nil, "", err
	}
	hk := &tofuHostKey{known: opt.KnownKey}
	cfg := &ssh.ClientConfig{
		User:            opt.User,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: hk.callback,
		Timeout:         30 * time.Second,
	}
	deadline := time.Now().Add(opt.Timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		default:
		}
		conn, err := ssh.Dial("tcp", opt.Addr, cfg)
		if err == nil {
			return &sshClient{conn: conn}, hk.stored, nil
		}
		lastErr = err
		time.Sleep(backoff(time.Since(deadline.Add(-opt.Timeout))))
	}
	return nil, "", fmt.Errorf("ssh dial %s: %w", opt.Addr, lastErr)
}

func backoff(elapsed time.Duration) time.Duration {
	if elapsed < 5*time.Second {
		return 500 * time.Millisecond
	}
	if elapsed < 30*time.Second {
		return 2 * time.Second
	}
	return 5 * time.Second
}

type tofuHostKey struct {
	known  string
	stored string
}

func (h *tofuHostKey) callback(_ string, _ net.Addr, key ssh.PublicKey) error {
	marshaled := base64.StdEncoding.EncodeToString(key.Marshal())
	if h.known == "" {
		h.stored = marshaled
		return nil
	}
	if h.known != marshaled {
		return fmt.Errorf("ssh host key mismatch")
	}
	h.stored = marshaled
	return nil
}

func parsePrivateKey(path string) (ssh.Signer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(raw)
}

func waitCloudInit(ctx context.Context, c *sshClient, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		out, err := runRemote(c, "cloud-init status --wait 2>/dev/null || true")
		if err == nil && strings.Contains(out, "done") {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return nil
}

func preflight(ctx context.Context, c *sshClient, remoteDir string, noSudo bool) error {
	_ = ctx
	if !noSudo {
		if _, err := runRemote(c, "sudo -n true"); err != nil {
			return fmt.Errorf("preflight sudo: %w", err)
		}
	}
	arch, err := runRemote(c, "uname -m")
	if err != nil {
		return err
	}
	arch = strings.TrimSpace(arch)
	if arch != "" && arch != "x86_64" && arch != "aarch64" && arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("unexpected architecture %q", arch)
	}
	var mkdir string
	if noSudo {
		mkdir = "mkdir -p " + shellQuote(remoteDir)
	} else {
		mkdir = fmt.Sprintf("sudo install -d -m 0750 %s", shellQuote(remoteDir))
	}
	_, err = runRemote(c, mkdir)
	return err
}

func uploadArtifacts(ctx context.Context, c *sshClient, remoteDir string, agent []byte, agentHash string, bundle recipe.Bundle, force, noSudo bool) error {
	_ = ctx
	skipAgent := false
	if !force {
		remoteHash, err := runRemote(c, fmt.Sprintf("sha256sum %s/nimbus-agent 2>/dev/null | awk '{print $1}'", shellQuote(remoteDir)))
		if err == nil && strings.TrimSpace(remoteHash) == agentHash {
			skipAgent = true
		}
	}
	staging, err := runRemote(c, "mktemp -d")
	if err != nil {
		return err
	}
	staging = strings.TrimSpace(staging)
	defer func() { _, _ = runRemote(c, "rm -rf "+shellQuote(staging)) }()

	sftpClient, err := sftp.NewClient(c.conn)
	if err != nil {
		return err
	}
	defer func() { _ = sftpClient.Close() }()

	if !skipAgent {
		if err := writeRemoteFile(sftpClient, staging+"/nimbus-agent", agent, 0o755); err != nil {
			return err
		}
	}
	bundleData, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}
	if err := writeRemoteFile(sftpClient, staging+"/bundle.json", bundleData, 0o644); err != nil {
		return err
	}

	if noSudo {
		cp := fmt.Sprintf("cp %s/bundle.json %s/bundle.json", shellQuote(staging), shellQuote(remoteDir))
		if !skipAgent {
			cp = fmt.Sprintf("cp %s/nimbus-agent %s/nimbus-agent && chmod 0750 %s/nimbus-agent && %s",
				shellQuote(staging), shellQuote(remoteDir), shellQuote(remoteDir+"/nimbus-agent"), cp)
		}
		_, err = runRemote(c, cp)
		return err
	}
	parts := []string{
		fmt.Sprintf("sudo install -m 0640 %s/bundle.json %s/bundle.json", shellQuote(staging), shellQuote(remoteDir)),
	}
	if !skipAgent {
		parts = append([]string{fmt.Sprintf("sudo install -m 0750 %s/nimbus-agent %s/nimbus-agent",
			shellQuote(staging), shellQuote(remoteDir))}, parts...)
	}
	_, err = runRemote(c, strings.Join(parts, " && "))
	return err
}

func writeRemoteFile(cl *sftp.Client, path string, data []byte, mode os.FileMode) error {
	f, err := cl.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Chmod(mode)
}

type agentReport struct {
	Success   bool
	Changed   int
	FailedIDs []string
}

func runAgent(ctx context.Context, c *sshClient, remoteDir string, noSudo bool) (agentReport, error) {
	_ = ctx
	agentBin := shellQuote(filepath.Join(remoteDir, "nimbus-agent"))
	bundlePath := shellQuote(filepath.Join(remoteDir, "bundle.json"))
	prefix := "sudo -n "
	if noSudo {
		prefix = ""
	}
	cmd := fmt.Sprintf("%s%s run --bundle %s --output json", prefix, agentBin, bundlePath)
	sess, err := c.session()
	if err != nil {
		return agentReport{}, err
	}
	defer func() { _ = sess.Close() }()
	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr
	if err := sess.Run(cmd); err != nil {
		return agentReport{}, fmt.Errorf("agent run: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseAgentOutput(stdout.Bytes())
}

func parseAgentOutput(data []byte) (agentReport, error) {
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	var report agent.RunReport
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 {
			continue
		}
		var wrap struct {
			Type   string          `json:"type"`
			Report agent.RunReport `json:"report"`
		}
		if err := json.Unmarshal(line, &wrap); err == nil && wrap.Type == "RunReport" {
			report = wrap.Report
			break
		}
		var direct agent.RunReport
		if err := json.Unmarshal(line, &direct); err == nil && direct.RunID != "" {
			report = direct
			break
		}
	}
	if report.RunID == "" && len(lines) > 0 {
		return agentReport{}, fmt.Errorf("no RunReport in agent output")
	}
	out := agentReport{Success: report.Success, Changed: report.Changed}
	for _, r := range report.Resources {
		if r.Status == "failed" {
			out.FailedIDs = append(out.FailedIDs, r.Recipe+"/"+r.ID)
		}
	}
	if report.Failed > 0 {
		out.Success = false
	}
	return out, nil
}

func runRemote(c *sshClient, cmd string) (string, error) {
	sess, err := c.session()
	if err != nil {
		return "", err
	}
	defer func() { _ = sess.Close() }()
	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr
	err = sess.Run(cmd)
	out := stdout.String()
	if stderr.Len() > 0 {
		if out != "" {
			out += "\n"
		}
		out += stderr.String()
	}
	if err != nil {
		return out, err
	}
	return out, nil
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func sha256Sum(data []byte) [32]byte {
	return sha256.Sum256(data)
}

func decodeJSON(data []byte, dest any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	return dec.Decode(dest)
}
