// SPDX-License-Identifier: GPL-3.0-only

package bootstrap

import (
	"bufio"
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
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/mminichino/nimbus/internal/agent"
	"github.com/mminichino/nimbus/internal/progress"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/state"
)

type dialOpts struct {
	Addr     string
	User     string
	KeyPath  string
	KnownKey string
	Timeout  time.Duration
}

// sshClient wraps an SSH session factory with background keepalives.
type sshClient struct {
	conn *ssh.Client
	done chan struct{}
}

func newSSHClient(conn *ssh.Client) *sshClient {
	c := &sshClient{conn: conn, done: make(chan struct{})}
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-c.done:
				return
			case <-t.C:
				_, _, _ = conn.SendRequest("keepalive@openssh.com", true, nil)
			}
		}
	}()
	return c
}

func (c *sshClient) Close() error {
	if c.done != nil {
		select {
		case <-c.done:
		default:
			close(c.done)
		}
	}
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
			return newSSHClient(conn), hk.stored, nil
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
		out, err := runRemote(c, "cloud-init status --wait 2>/dev/null || cloud-init status 2>/dev/null || echo done")
		if err == nil && (strings.Contains(out, "done") || strings.Contains(out, "degraded") || strings.Contains(out, "disabled")) {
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
	Success     bool
	Changed     int
	FailedIDs   []string
	Facts       map[string]any
	Results     map[string]recipe.ResourceResult
	OnceMarkers map[string]recipe.OnceMarker
}

type agentEventLine struct {
	Recipe   string `json:"recipe"`
	Resource string `json:"resource"`
	Phase    string `json:"phase"`
	Changed  *bool  `json:"changed,omitempty"`
	Msg      string `json:"msg,omitempty"`
}

func forwardAgentProgress(sink progress.Sink, scope, nodeName string, ev agentEventLine) {
	if ev.Resource == "" && ev.Recipe == "" {
		return
	}
	phase := "info"
	switch ev.Phase {
	case string(agent.PhaseApply), string(agent.PhaseCheck):
		phase = "done"
	case string(agent.PhaseSkip):
		phase = "skip"
	case string(agent.PhaseFail):
		phase = "error"
	}
	step := ev.Recipe
	if ev.Resource != "" {
		if step != "" {
			step += "/" + ev.Resource
		} else {
			step = ev.Resource
		}
	}
	msg := ev.Msg
	if msg == "" && ev.Changed != nil {
		if *ev.Changed {
			msg = "changed"
		} else {
			msg = "ok"
		}
	}
	sink.Emit(progress.Event{
		Scope:   scope,
		Target:  nodeName,
		Step:    step,
		Phase:   phase,
		Message: msg,
	})
}

func runStream(c *sshClient, cmd string, onStderrLine func(line string)) ([]byte, string, error) {
	sess, err := c.session()
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = sess.Close() }()
	var stdout bytes.Buffer
	sess.Stdout = &stdout
	stderrPipe, err := sess.StderrPipe()
	if err != nil {
		return nil, "", err
	}
	if err := sess.Start(cmd); err != nil {
		return nil, "", err
	}
	var errBuf strings.Builder
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stderrPipe)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if onStderrLine != nil {
				onStderrLine(line)
			}
			// Retain non-JSON diagnostic lines for error reporting.
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "{") {
				if errBuf.Len() > 0 {
					errBuf.WriteByte('\n')
				}
				errBuf.WriteString(line)
			}
		}
	}()
	waitErr := sess.Wait()
	wg.Wait()
	return stdout.Bytes(), strings.TrimSpace(errBuf.String()), waitErr
}

func runAgent(ctx context.Context, c *sshClient, remoteDir string, noSudo bool, onEvent func(agentEventLine)) (agentReport, error) {
	_ = ctx
	agentBin := shellQuote(filepath.Join(remoteDir, "nimbus-agent"))
	bundlePath := shellQuote(filepath.Join(remoteDir, "bundle.json"))
	prefix := "sudo -n "
	if noSudo {
		prefix = ""
	}
	cmd := fmt.Sprintf("%s%s run --bundle %s --output json --stream-events", prefix, agentBin, bundlePath)
	stdout, stderrText, err := runStream(c, cmd, func(line string) {
		if onEvent == nil {
			return
		}
		var ev agentEventLine
		if json.Unmarshal([]byte(line), &ev) == nil && (ev.Phase != "" || ev.Resource != "") {
			onEvent(ev)
		}
	})
	if err != nil {
		if rep, parseErr := parseFullRunReport(stdout); parseErr == nil && rep.RunID != "" {
			var failures []string
			for _, r := range rep.Resources {
				if r.Status == "failed" {
					failures = append(failures, fmt.Sprintf("%s/%s: %s", r.Recipe, r.ID, r.Message))
				}
			}
			parsed, _ := parseAgentOutput(stdout)
			if len(failures) > 0 {
				return parsed, fmt.Errorf("agent run failed: %s", strings.Join(failures, "; "))
			}
			return parsed, fmt.Errorf("agent run: %w: %s", err, stderrText)
		}
		return agentReport{}, fmt.Errorf("agent run: %w: %s", err, stderrText)
	}
	return parseAgentOutput(stdout)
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
	out := agentReport{
		Success:     report.Success,
		Changed:     report.Changed,
		Facts:       report.Facts,
		Results:     report.Results,
		OnceMarkers: report.OnceMarkers,
	}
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

// RunBundleOnNode uploads a bundle and optional secrets.json (mode 0600), runs nimbus-agent,
// deletes secrets.json immediately after, and returns the RunReport.
func RunBundleOnNode(
	ctx context.Context,
	cfg Config,
	node state.NodeRecord,
	bundle recipe.Bundle,
	secrets map[string]string,
	dryRun bool,
) (agent.RunReport, error) {
	if cfg.AgentPath == "" {
		cfg.AgentPath = defaultAgentPath()
	}
	if cfg.RemoteDir == "" {
		cfg.RemoteDir = "/var/lib/nimbus"
	}
	if cfg.SSHTimeout <= 0 {
		cfg.SSHTimeout = 10 * time.Minute
	}
	addr := pickSSHAddr(node, cfg.SSHPort)
	if addr == "" {
		return agent.RunReport{}, fmt.Errorf("node %s has no SSH address", node.Name)
	}
	user := node.SSHUser
	if user == "" {
		user = defaultSSHUser(cfg.Set.Cloud)
	}
	client, _, err := dialSSH(ctx, dialOpts{
		Addr: addr, User: user, KeyPath: cfg.Set.SSHKey.PrivateKeyPath,
		KnownKey: node.HostKey, Timeout: cfg.SSHTimeout,
	})
	if err != nil {
		return agent.RunReport{}, err
	}
	defer func() { _ = client.Close() }()

	if err := preflight(ctx, client, cfg.RemoteDir, cfg.NoSudo); err != nil {
		return agent.RunReport{}, err
	}
	agentBytes, agentHash, err := readAgent(cfg.AgentPath)
	if err != nil {
		return agent.RunReport{}, err
	}
	if err := uploadArtifacts(ctx, client, cfg.RemoteDir, agentBytes, agentHash, bundle, false, cfg.NoSudo); err != nil {
		return agent.RunReport{}, err
	}

	secretsRemote := filepath.Join(cfg.RemoteDir, "secrets.json")
	if len(secrets) > 0 {
		if err := uploadSecrets(client, cfg.RemoteDir, secrets, cfg.NoSudo); err != nil {
			return agent.RunReport{}, err
		}
		defer func() {
			rm := "rm -f " + shellQuote(secretsRemote)
			if !cfg.NoSudo {
				rm = "sudo -n " + rm
			}
			_, _ = runRemote(client, rm)
		}()
	}

	agentBin := shellQuote(filepath.Join(cfg.RemoteDir, "nimbus-agent"))
	bundlePath := shellQuote(filepath.Join(cfg.RemoteDir, "bundle.json"))
	prefix := "sudo -n "
	if cfg.NoSudo {
		prefix = ""
	}
	dryFlag := ""
	if dryRun {
		dryFlag = " --dry-run"
	}
	cmd := fmt.Sprintf("%s%s run --bundle %s --output json --stream-events%s", prefix, agentBin, bundlePath, dryFlag)
	sink := progress.Safe(cfg.Progress)
	stdout, stderrText, runErr := runStream(client, cmd, func(line string) {
		var ev agentEventLine
		if json.Unmarshal([]byte(line), &ev) == nil && (ev.Phase != "" || ev.Resource != "") {
			forwardAgentProgress(sink, "action", node.Name, ev)
		}
	})
	rep, parseErr := parseFullRunReport(stdout)
	if runErr != nil {
		if parseErr == nil && rep.RunID != "" {
			var failures []string
			for _, r := range rep.Resources {
				if r.Status == "failed" {
					failures = append(failures, fmt.Sprintf("%s/%s: %s", r.Recipe, r.ID, r.Message))
				}
			}
			if len(failures) > 0 {
				return rep, fmt.Errorf("agent run on %s: %s", node.Name, strings.Join(failures, "; "))
			}
			return rep, fmt.Errorf("agent run on %s: %w", node.Name, runErr)
		}
		return agent.RunReport{}, fmt.Errorf("agent run on %s: %w: %s", node.Name, runErr, stderrText)
	}
	if parseErr != nil {
		return agent.RunReport{}, parseErr
	}
	return rep, nil
}

func uploadSecrets(c *sshClient, remoteDir string, secrets map[string]string, noSudo bool) error {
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

	data, err := json.Marshal(secrets)
	if err != nil {
		return err
	}
	if err := writeRemoteFile(sftpClient, staging+"/secrets.json", data, 0o600); err != nil {
		return err
	}
	if noSudo {
		_, err = runRemote(c, fmt.Sprintf("cp %s/secrets.json %s/secrets.json && chmod 0600 %s/secrets.json",
			shellQuote(staging), shellQuote(remoteDir), shellQuote(remoteDir)))
		return err
	}
	_, err = runRemote(c, fmt.Sprintf("sudo install -m 0600 %s/secrets.json %s/secrets.json",
		shellQuote(staging), shellQuote(remoteDir)))
	return err
}

func parseFullRunReport(data []byte) (agent.RunReport, error) {
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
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
			return wrap.Report, nil
		}
		var direct agent.RunReport
		if err := json.Unmarshal(line, &direct); err == nil && direct.RunID != "" {
			return direct, nil
		}
	}
	return agent.RunReport{}, fmt.Errorf("no RunReport in agent output")
}

// FetchFactsFromNode runs read-only `nimbus-agent facts` on a node over SSH.
func FetchFactsFromNode(ctx context.Context, cfg Config, node state.NodeRecord) (map[string]any, error) {
	if cfg.RemoteDir == "" {
		cfg.RemoteDir = "/var/lib/nimbus"
	}
	if cfg.SSHTimeout <= 0 {
		cfg.SSHTimeout = 2 * time.Minute
	}
	addr := pickSSHAddr(node, cfg.SSHPort)
	if addr == "" {
		return nil, fmt.Errorf("node %s has no SSH address", node.Name)
	}
	user := node.SSHUser
	if user == "" {
		user = defaultSSHUser(cfg.Set.Cloud)
	}
	client, _, err := dialSSH(ctx, dialOpts{
		Addr: addr, User: user, KeyPath: cfg.Set.SSHKey.PrivateKeyPath,
		KnownKey: node.HostKey, Timeout: cfg.SSHTimeout,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }()

	agentBin := shellQuote(filepath.Join(cfg.RemoteDir, "nimbus-agent"))
	out, err := runRemote(client, agentBin+" facts")
	if err != nil {
		return nil, fmt.Errorf("facts on %s: %w", node.Name, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		return nil, fmt.Errorf("decode facts from %s: %w", node.Name, err)
	}
	return m, nil
}
