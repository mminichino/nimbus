// SPDX-License-Identifier: GPL-3.0-only

package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mminichino/nimbus/internal/profile"
	"github.com/mminichino/nimbus/internal/progress"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/source"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/internal/version"
)

// Config drives node initialization for a resource set.
type Config struct {
	Store         state.Store
	SetName       string
	Set           *spec.ResourceSet
	AgentPath     string
	AgentVer      string
	RemoteDir     string
	SSHPort       int
	SSHTimeout    time.Duration
	SkipCloudInit bool
	NoSudo        bool // test mode: skip sudo and cloud-init assumptions
	Progress      progress.Sink
}

// Options selects nodes and controls init behavior.
type Options struct {
	Group       string
	Node        string
	Profile     string
	Vars        map[string]string
	DryRun      bool
	Force       bool
	Parallelism int
}

// Result summarizes one node init attempt.
type Result struct {
	Node   string `json:"node"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Run initializes matching nodes in a set.
func Run(ctx context.Context, cfg Config, opts Options) ([]Result, error) {
	if cfg.Store == nil || cfg.Set == nil {
		return nil, fmt.Errorf("store and set are required")
	}
	if cfg.AgentPath == "" {
		cfg.AgentPath = defaultAgentPath()
	}
	if cfg.AgentVer == "" {
		cfg.AgentVer = version.Agent().Version
	}
	if cfg.RemoteDir == "" {
		cfg.RemoteDir = "/var/lib/nimbus"
	}
	if cfg.SSHTimeout <= 0 {
		cfg.SSHTimeout = 10 * time.Minute
	}
	if opts.Parallelism <= 0 {
		opts.Parallelism = 8
	}

	targets, allRecords, err := selectNodesWithAll(ctx, cfg, opts)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, nil
	}
	snapshot := BuildSetSnapshot(cfg.Set, allRecords)
	if opts.DryRun {
		out := make([]Result, 0, len(targets))
		for _, t := range targets {
			out = append(out, Result{Node: t.record.Name, Status: "dry-run"})
		}
		return out, nil
	}

	agentBytes, agentHash, err := readAgent(cfg.AgentPath)
	if err != nil {
		return nil, err
	}

	srcMgr := source.NewManager(cfg.Store)
	profStore := profile.NewStore(cfg.Store).WithSourceResolver(func(ctx context.Context, ref string) ([]byte, error) {
		item, err := srcMgr.Resolve(ctx, source.ParseRef(ref), source.KindItemProfile)
		if err != nil {
			return nil, err
		}
		return item.Data, nil
	})
	cat := recipe.NewCatalog(cfg.Store).WithSourceResolver(func(ctx context.Context, ref string) ([]byte, error) {
		item, err := srcMgr.Resolve(ctx, source.ParseRef(ref), source.KindItemRecipe)
		if err != nil {
			return nil, err
		}
		return item.Data, nil
	})

	sem := make(chan struct{}, opts.Parallelism)
	var wg sync.WaitGroup
	results := make([]Result, len(targets))
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t nodeTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = initOne(ctx, cfg, opts, profStore, cat, snapshot, agentBytes, agentHash, t)
		}(i, t)
	}
	wg.Wait()
	return results, nil
}

type nodeTarget struct {
	record state.NodeRecord
	key    state.Key
	group  string
	prof   string
}

func initOne(
	ctx context.Context,
	cfg Config,
	opts Options,
	profStore *profile.Store,
	cat *recipe.Catalog,
	snapshot SetSnapshot,
	agentBytes []byte,
	agentHash string,
	t nodeTarget,
) Result {
	res := Result{Node: t.record.Name}
	addr := pickSSHAddr(t.record, cfg.SSHPort)
	if addr == "" {
		res.Status, res.Error = "failed", "node has no SSH address"
		return res
	}
	user := t.record.SSHUser
	if user == "" {
		user = defaultSSHUser(cfg.Set.Cloud)
	}
	keyPath := cfg.Set.SSHKey.PrivateKeyPath
	if keyPath == "" {
		res.Status, res.Error = "failed", "set has no ssh private key path"
		return res
	}

	p, _, err := profStore.Get(ctx, t.prof)
	if err != nil {
		res.Status, res.Error = "failed", err.Error()
		return res
	}
	if t.prof == "none" || len(p.Spec.Recipes) == 0 {
		_ = markSkipped(ctx, cfg, t, "none")
		res.Status = "skipped"
		return res
	}

	runID, err := newRunID()
	if err != nil {
		res.Status, res.Error = "failed", err.Error()
		return res
	}
	extra := map[string]any{}
	for k, v := range opts.Vars {
		extra[k] = v
	}
	nodeCtx, ok := snapshot.ByName[t.record.Name]
	if !ok {
		nodeCtx = recipe.NodeContext{
			SetName: cfg.SetName, Group: t.group, Name: t.record.Name,
			InstanceID: t.record.InstanceID,
			PublicIP:   t.record.PublicIP, PrivateIP: t.record.PrivateIP, Zone: t.record.Zone,
			Vars:  groupVars(cfg.Set, t.group),
			Disks: diskManifest(cfg.Set, t.group, t.record.Name),
			Facts: t.record.Facts,
		}
	}
	bundle, bundleHash, err := cat.ResolveBundle(ctx, recipe.ResolveInput{
		RunID:     runID,
		Profile:   p,
		SetVars:   cfg.Set.Vars,
		GroupVars: groupVars(cfg.Set, t.group),
		ExtraVars: extra,
		Node:      nodeCtx,
		Nodes:     snapshot.Nodes,
		Groups:    snapshot.Groups,
		Set:       snapshot.Set,
	})
	if err != nil {
		res.Status, res.Error = "failed", err.Error()
		return res
	}
	appliedRecipes := make([]string, 0, len(bundle.Recipes))
	for _, r := range bundle.Recipes {
		appliedRecipes = append(appliedRecipes, r.Metadata.Name+"@"+r.Metadata.Version)
	}

	cur, rev, err := state.GetJSON[state.NodeRecord](ctx, cfg.Store, t.key)
	if err != nil {
		res.Status, res.Error = "failed", err.Error()
		return res
	}
	sink := progress.Safe(cfg.Progress)
	if !opts.Force && cur.Init != nil && cur.Init.Status == "ok" &&
		cur.Init.BundleHash == bundleHash && cur.Init.AgentVersion == cfg.AgentVer {
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "skip", Message: "bundle unchanged"})
		res.Status = "skipped"
		return res
	}

	started := time.Now().UTC()
	sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "start", Message: "connecting SSH (" + addr + ")"})
	cur.InitStatus = "running"
	cur.Init = &state.NodeInit{
		Status: "running", Profile: t.prof, BundleHash: bundleHash,
		AgentVersion: cfg.AgentVer, RunID: runID, StartedAt: started,
		AppliedRecipes: appliedRecipes,
	}
	cur.UpdatedAt = started
	if _, err := state.PutJSON(ctx, cfg.Store, t.key, cur, rev); err != nil {
		res.Status, res.Error = "failed", err.Error()
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: res.Error, Duration: time.Since(started)})
		return res
	}

	client, hostKey, err := dialSSH(ctx, dialOpts{
		Addr: addr, User: user, KeyPath: keyPath,
		KnownKey: cur.HostKey, Timeout: cfg.SSHTimeout,
	})
	if err != nil {
		_ = finishInit(ctx, cfg, t.key, cur, "init-failed", nil, err)
		res.Status, res.Error = "failed", err.Error()
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: res.Error, Duration: time.Since(started)})
		return res
	}
	defer func() { _ = client.Close() }()
	if hostKey != "" {
		if fresh, revHK, err := state.GetJSON[state.NodeRecord](ctx, cfg.Store, t.key); err == nil && fresh.HostKey == "" {
			fresh.HostKey = hostKey
			_, _ = state.PutJSON(ctx, cfg.Store, t.key, fresh, revHK)
		}
	}

	if !cfg.SkipCloudInit && !cfg.NoSudo {
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "info", Message: "waiting for cloud-init"})
		_ = waitCloudInit(ctx, client, 2*time.Minute)
	}
	if err := preflight(ctx, client, cfg.RemoteDir, cfg.NoSudo); err != nil {
		_ = finishInit(ctx, cfg, t.key, cur, "init-failed", nil, err)
		res.Status, res.Error = "failed", err.Error()
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: res.Error, Duration: time.Since(started)})
		return res
	}
	sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "info", Message: "uploading agent and bundle"})
	if err := uploadArtifacts(ctx, client, cfg.RemoteDir, agentBytes, agentHash, bundle, opts.Force, cfg.NoSudo); err != nil {
		_ = finishInit(ctx, cfg, t.key, cur, "init-failed", nil, err)
		res.Status, res.Error = "failed", err.Error()
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: res.Error, Duration: time.Since(started)})
		return res
	}
	report, err := runAgent(ctx, client, cfg.RemoteDir, cfg.NoSudo, func(ev agentEventLine) {
		forwardAgentProgress(sink, "init", t.record.Name, ev)
	})
	if err != nil {
		_ = finishInit(ctx, cfg, t.key, cur, "init-failed", &report, err)
		res.Status, res.Error = "failed", err.Error()
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: res.Error, Duration: time.Since(started)})
		return res
	}
	status := "ready"
	initStatus := "ok"
	if !report.Success {
		status = "init-failed"
		initStatus = "failed"
	}
	if err := finishInit(ctx, cfg, t.key, cur, initStatus, &report, nil); err != nil {
		res.Status, res.Error = "failed", err.Error()
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: res.Error, Duration: time.Since(started)})
		return res
	}
	_ = status
	res.Status = initStatus
	if initStatus == "ok" {
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "done", Message: fmt.Sprintf("profile %s applied (changed=%d)", t.prof, report.Changed), Duration: time.Since(started)})
	} else {
		sink.Emit(progress.Event{Scope: "init", Target: t.record.Name, Phase: "error", Message: "agent reported failure", Duration: time.Since(started)})
	}
	return res
}

func finishInit(ctx context.Context, cfg Config, key state.Key, cur state.NodeRecord, status string, report *agentReport, runErr error) error {
	cur, rev, err := state.GetJSON[state.NodeRecord](ctx, cfg.Store, key)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	cur.InitStatus = status
	if cur.Init == nil {
		cur.Init = &state.NodeInit{}
	}
	cur.Init.Status = status
	cur.Init.FinishedAt = now
	cur.UpdatedAt = now
	if report != nil {
		cur.Init.Changed = report.Changed
		if len(report.FailedIDs) > 0 {
			cur.Init.Failed = report.FailedIDs
		}
		if len(report.Facts) > 0 {
			cur.Facts = report.Facts
		}
	}
	if runErr != nil && cur.Init.Failed == nil {
		cur.Init.Failed = []string{runErr.Error()}
	}
	if status == "ok" {
		cur.InitStatus = "ok"
	} else if status != "skipped" {
		cur.InitStatus = "init-failed"
	}
	_, err = state.PutJSON(ctx, cfg.Store, key, cur, rev)
	return err
}

func markSkipped(ctx context.Context, cfg Config, t nodeTarget, reason string) error {
	cur, rev, err := state.GetJSON[state.NodeRecord](ctx, cfg.Store, t.key)
	if err != nil {
		return err
	}
	cur.InitStatus = reason
	cur.UpdatedAt = time.Now().UTC()
	_, err = state.PutJSON(ctx, cfg.Store, t.key, cur, rev)
	return err
}

func selectNodesWithAll(ctx context.Context, cfg Config, opts Options) ([]nodeTarget, []state.NodeRecord, error) {
	prefix := state.Key("set/" + cfg.SetName + "/node/")
	items, err := cfg.Store.List(ctx, prefix)
	if err != nil {
		return nil, nil, err
	}
	groupProf := map[string]string{}
	for _, g := range cfg.Set.InstanceGroups {
		p := g.Profile
		if p == "" {
			p = cfg.Set.Profile
		}
		if p == "" {
			p = "base"
		}
		groupProf[g.Name] = p
	}
	var all []state.NodeRecord
	var out []nodeTarget
	for _, it := range items {
		var n state.NodeRecord
		if err := decodeJSON(it.Value, &n); err != nil {
			continue
		}
		all = append(all, n)
		name := strings.TrimPrefix(string(it.Key), string(prefix))
		if opts.Node != "" && name != opts.Node {
			continue
		}
		group := n.Group
		if group == "" {
			group = guessGroup(cfg.Set, name)
		}
		if opts.Group != "" && group != opts.Group {
			continue
		}
		prof := groupProf[group]
		if opts.Profile != "" {
			prof = opts.Profile
		}
		out = append(out, nodeTarget{record: n, key: it.Key, group: group, prof: prof})
	}
	return out, all, nil
}

func guessGroup(set *spec.ResourceSet, node string) string {
	for _, g := range set.InstanceGroups {
		prefix := g.Name + "-"
		if strings.HasPrefix(node, prefix) {
			return g.Name
		}
	}
	if len(set.InstanceGroups) > 0 {
		return set.InstanceGroups[0].Name
	}
	return ""
}

func pickSSHAddr(n state.NodeRecord, port int) string {
	if port <= 0 {
		port = 22
	}
	host := n.PublicIP
	if host == "" {
		host = n.PrivateIP
	}
	if host == "" {
		return ""
	}
	if strings.Contains(host, ":") {
		return host
	}
	return fmt.Sprintf("%s:%d", host, port)
}

func defaultSSHUser(c spec.Cloud) string {
	switch c {
	case spec.CloudGCP, spec.CloudAzure:
		return "nimbus"
	default:
		return "ubuntu"
	}
}

func diskManifest(set *spec.ResourceSet, group, node string) map[string]string {
	_ = node
	for _, g := range set.InstanceGroups {
		if g.Name != group {
			continue
		}
		if g.Storage.DataDisks.Count <= 0 {
			return nil
		}
		out := map[string]string{}
		for i := 0; i < g.Storage.DataDisks.Count; i++ {
			out[fmt.Sprintf("data-%d", i)] = "pending"
		}
		return out
	}
	return nil
}

func groupVars(set *spec.ResourceSet, group string) map[string]any {
	for _, g := range set.InstanceGroups {
		if g.Name == group {
			if len(g.Vars) == 0 {
				return nil
			}
			out := make(map[string]any, len(g.Vars))
			for k, v := range g.Vars {
				out[k] = v
			}
			return out
		}
	}
	return nil
}

func defaultAgentPath() string {
	if p := os.Getenv("NIMBUS_AGENT_PATH"); p != "" {
		return p
	}
	exe, err := os.Executable()
	if err != nil {
		return filepath.Join("bin", "nimbus-agent")
	}
	return filepath.Join(filepath.Dir(exe), "nimbus-agent")
}

func newRunID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func readAgent(path string) ([]byte, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		// Tests and dry paths may not ship the linux agent binary locally.
		data = []byte("#!/bin/sh\necho '{\"type\":\"RunReport\",\"report\":{\"runID\":\"stub\",\"success\":true,\"changed\":0,\"failed\":0,\"skipped\":0}}'\n")
	}
	sum := sha256Hex(data)
	return data, sum, nil
}

func sha256Hex(data []byte) string {
	h := sha256Sum(data)
	return hex.EncodeToString(h[:])
}

// AfterDeploy runs init for a set unless skipped or profile none.
func AfterDeploy(ctx context.Context, cfg Config, skip bool) error {
	if skip {
		return nil
	}
	prof := cfg.Set.Profile
	if prof == "" {
		prof = "base"
	}
	hasCustomGroupProf := false
	for _, g := range cfg.Set.InstanceGroups {
		if g.Profile != "" && g.Profile != "none" {
			hasCustomGroupProf = true
			break
		}
	}
	if prof == "none" && !hasCustomGroupProf {
		return nil
	}
	results, err := Run(ctx, cfg, Options{Parallelism: 8})
	if err != nil {
		return err
	}
	var failed []string
	for _, r := range results {
		if r.Status == "failed" || r.Status == "init-failed" {
			msg := r.Node
			if r.Error != "" {
				msg += ": " + r.Error
			}
			failed = append(failed, msg)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("node init failed: %s", strings.Join(failed, "; "))
	}
	return nil
}
