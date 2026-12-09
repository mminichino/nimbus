// SPDX-License-Identifier: GPL-3.0-only

package action

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mminichino/nimbus/internal/agent"
	"github.com/mminichino/nimbus/internal/bootstrap"
	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/progress"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/secret"
	"github.com/mminichino/nimbus/internal/source"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

// NodeExecutor abstracts remote node execution and fact refresh for testability.
type NodeExecutor interface {
	RunBundle(ctx context.Context, node state.NodeRecord, bundle recipe.Bundle, secrets map[string]string, dryRun bool) (agent.RunReport, error)
	FetchFacts(ctx context.Context, node state.NodeRecord) (map[string]any, error)
}

// SSHExecutor runs bundles and fact refresh over SSH via internal/bootstrap.
type SSHExecutor struct {
	Config bootstrap.Config
}

func (e SSHExecutor) RunBundle(ctx context.Context, node state.NodeRecord, bundle recipe.Bundle, secrets map[string]string, dryRun bool) (agent.RunReport, error) {
	return bootstrap.RunBundleOnNode(ctx, e.Config, node, bundle, secrets, dryRun)
}

func (e SSHExecutor) FetchFacts(ctx context.Context, node state.NodeRecord) (map[string]any, error) {
	return bootstrap.FetchFactsFromNode(ctx, e.Config, node)
}

// RunOptions configures one DeployAction execution.
type RunOptions struct {
	Force       bool
	DryRun      bool
	Primary     string
	Vars        map[string]string
	ResetOnce   []string
	ForceRemove bool
}

// Runner executes DeployActions on a ResourceSet.
type Runner struct {
	Store    state.Store
	Sources  *source.Manager
	Secrets  *secret.Resolver
	Executor NodeExecutor
	Progress progress.Sink
}

// NewRunner creates a Runner wired to state, sources, secrets, and SSH execution.
func NewRunner(s state.Store, set *spec.ResourceSet) *Runner {
	return NewRunnerWithProgress(s, set, nil)
}

// NewRunnerWithProgress creates a Runner that streams step and node events to sink.
func NewRunnerWithProgress(s state.Store, set *spec.ResourceSet, sink progress.Sink) *Runner {
	return &Runner{
		Store:    s,
		Sources:  source.NewManager(s),
		Secrets:  secret.NewResolver(secret.NewManager(s)),
		Progress: sink,
		Executor: SSHExecutor{
			Config: bootstrap.Config{Store: s, SetName: set.Name, Set: set, Progress: sink},
		},
	}
}

// LoadFromRef resolves a DeployAction from a local file, state store, or registered source.
func (r *Runner) LoadFromRef(ctx context.Context, refStr string) (DeployAction, string, error) {
	parsed := source.ParseRef(refStr)
	if parsed.LocalFile != "" {
		data, err := os.ReadFile(parsed.LocalFile)
		if err != nil {
			return DeployAction{}, "", err
		}
		a, err := LoadAction(data)
		if err != nil {
			return DeployAction{}, "", err
		}
		return a, "", ValidateAction(a)
	}
	// Try state store catalog first when no explicit source is named.
	if parsed.Source == "" {
		if a, ok := r.loadFromStateCatalog(ctx, parsed.Name, parsed.Constraint); ok {
			return a, "", ValidateAction(a)
		}
	}
	if r.Sources == nil {
		return DeployAction{}, "", fmt.Errorf("action %q not found", refStr)
	}
	item, err := r.Sources.Resolve(ctx, parsed, source.KindItemAction)
	if err != nil {
		return DeployAction{}, "", err
	}
	a, err := LoadAction(item.Data)
	if err != nil {
		return DeployAction{}, "", err
	}
	if err := ValidateAction(a); err != nil {
		return DeployAction{}, "", err
	}
	return a, item.SourceSHA, nil
}

// ImportToCatalog stores a DeployAction in the local state catalog.
func (r *Runner) ImportToCatalog(ctx context.Context, a DeployAction) error {
	if err := ValidateAction(a); err != nil {
		return err
	}
	key := state.ActionCatalogKey(a.Metadata.Name, a.Metadata.Version)
	var rev uint64
	if _, curRev, err := state.GetJSON[DeployAction](ctx, r.Store, key); err == nil {
		rev = curRev
	}
	_, err := state.PutJSON(ctx, r.Store, key, a, rev)
	return err
}

func (r *Runner) loadFromStateCatalog(ctx context.Context, name, constraint string) (DeployAction, bool) {
	items, err := r.Store.List(ctx, state.Key("action-catalog/"+name+"/"))
	if err != nil || len(items) == 0 {
		return DeployAction{}, false
	}
	var versions []string
	byVer := map[string]DeployAction{}
	for _, it := range items {
		var a DeployAction
		if err := json.Unmarshal(it.Value, &a); err != nil {
			continue
		}
		versions = append(versions, a.Metadata.Version)
		byVer[a.Metadata.Version] = a
	}
	chosen, err := source.PickHighest(constraint, versions)
	if err != nil {
		return DeployAction{}, false
	}
	return byVer[chosen], true
}

// RunAll executes every action configured on set.Actions (or a single named action if filterName != "").
func (r *Runner) RunAll(ctx context.Context, set *spec.ResourceSet, filterName string, opts RunOptions) ([]ActionRecord, error) {
	var results []ActionRecord
	for _, binding := range set.Actions {
		parsed := source.ParseRef(binding.Name)
		if filterName != "" && binding.Name != filterName && parsed.Name != filterName {
			continue
		}
		a, srcSHA, err := r.LoadFromRef(ctx, binding.Name)
		if err != nil {
			return results, err
		}
		rec, err := r.RunAction(ctx, set, binding, a, srcSHA, opts)
		results = append(results, rec)
		if err != nil {
			return results, err
		}
	}
	return results, nil
}

// RunAction executes one DeployAction on a ResourceSet with gate, fact refresh, input hash, and serial step execution.
func (r *Runner) RunAction(
	ctx context.Context,
	set *spec.ResourceSet,
	binding spec.ActionBinding,
	a DeployAction,
	sourceSHA string,
	opts RunOptions,
) (ActionRecord, error) {
	if err := ValidateAction(a); err != nil {
		return ActionRecord{}, err
	}

	// Acquire set lock for serial action execution (best effort if caller already holds lock).
	host, _ := os.Hostname()
	lease, lockErr := r.Store.Lock(ctx, set.Name, state.LockInfo{
		Holder: "action:" + a.Metadata.Name, PID: os.Getpid(), Hostname: host, Acquired: time.Now().UTC(),
	}, 10*time.Minute)
	if lockErr == nil && lease != nil {
		defer func() { _ = lease.Release(ctx) }()
	}

	records, recByName, err := r.loadNodeRecords(ctx, set.Name)
	if err != nil {
		return ActionRecord{}, err
	}
	snap := bootstrap.BuildSetSnapshot(set, records)
	scopeNodes := filterScopeNodes(snap.Nodes, binding.Groups)

	// Load prior action record (if any).
	actionKey := state.ActionKey(set.Name, a.Metadata.Name)
	prev, prevRev, prevErr := state.GetJSON[ActionRecord](ctx, r.Store, actionKey)
	hasPrev := prevErr == nil

	record := ActionRecord{
		Set:         set.Name,
		Name:        a.Metadata.Name,
		Version:     a.Metadata.Version,
		SourceSHA:   sourceSHA,
		StepReports: map[string][]StepNodeReport{},
		Steps:       map[string]recipe.StepOutput{},
		OnceMarkers: map[string]recipe.OnceMarker{},
		UpdatedAt:   time.Now().UTC(),
	}
	if hasPrev && len(prev.OnceMarkers) > 0 {
		maps.Copy(record.OnceMarkers, prev.OnceMarkers)
	}
	for _, resetID := range opts.ResetOnce {
		for k := range record.OnceMarkers {
			if strings.Contains(k, "/"+resetID) || strings.HasSuffix(k, "/"+resetID) {
				delete(record.OnceMarkers, k)
			}
		}
	}

	// 1. Gate: every node in scope must have init == "ok" and required recipes applied.
	if blocked := checkGate(scopeNodes, recByName, a.Spec.Requires); len(blocked) > 0 {
		record.Status = "blocked"
		record.BlockedBy = blocked
		record.Message = "blocked waiting for node init: " + strings.Join(blocked, "; ")
		_, _ = state.PutJSON(ctx, r.Store, actionKey, record, prevRev)
		return record, nil
	}

	// 2. Refresh facts in parallel if facts: refresh.
	if a.Spec.Facts == "refresh" && len(scopeNodes) > 0 {
		if err := r.refreshFacts(ctx, set, scopeNodes, recByName); err != nil {
			record.Status = "failed"
			record.Message = err.Error()
			_, _ = state.PutJSON(ctx, r.Store, actionKey, record, prevRev)
			return record, err
		}
		// Rebuild snapshot with refreshed facts.
		records, recByName, _ = r.loadNodeRecords(ctx, set.Name)
		snap = bootstrap.BuildSetSnapshot(set, records)
		scopeNodes = filterScopeNodes(snap.Nodes, binding.Groups)
	}

	// 3. Resolve params (precedence: defaults < set vars < action params < CLI --var).
	params := resolveActionParams(a.Spec.Params, set.Vars, binding.Params, opts.Vars)
	if err := recipe.ValidateParamValues(
		a.Metadata.Name, a.Spec.Params, params,
		"action params, set vars, or --var",
	); err != nil {
		return ActionRecord{}, err
	}

	// 4. Resolve secrets before touching any node.
	var resolvedSecrets map[string]string
	if len(a.Spec.Secrets) > 0 && r.Secrets != nil {
		resolvedSecrets, err = r.Secrets.ResolveDeclared(ctx, set, a.Metadata.Name, a.Spec.Secrets, binding.Secrets)
		if err != nil {
			return ActionRecord{}, err
		}
		defer log.ClearSecrets()
	}
	secretHashes := secret.HashValues(resolvedSecrets)
	secretNames := make([]string, 0, len(resolvedSecrets))
	for k := range resolvedSecrets {
		secretNames = append(secretNames, k)
	}

	// 5. Input hash check.
	inputHash := computeActionInputHash(a.Metadata.Version, sourceSHA, params, secretHashes, scopeNodes)
	record.InputHash = inputHash
	if !opts.Force && !opts.DryRun && hasPrev && prev.Status == "ok" && prev.InputHash == inputHash && len(opts.ResetOnce) == 0 {
		prev.Status = "skipped"
		return prev, nil
	}

	// 6. Select primary node.
	baseTmplEnv := recipe.TemplateContext(recipe.Bundle{
		Params:  params,
		Vars:    params,
		Nodes:   snap.Nodes,
		Groups:  snap.Groups,
		Targets: scopeNodes,
		Set:     snap.Set,
	}, nil, resolvedSecrets, nil, nil)
	primary, err := SelectPrimary(scopeNodes, a.Spec.Primary, opts.Primary, baseTmplEnv)
	if err != nil {
		return ActionRecord{}, err
	}
	if primary != nil {
		record.Primary = primary.Name
		markPrimaryInList(scopeNodes, primary.Name)
		markPrimaryInList(snap.Nodes, primary.Name)
	}
	others := excludePrimary(scopeNodes, primary)

	// 7. Execute steps serially, one node at a time.
	err = r.executeSteps(ctx, set, a, a.Spec.Steps, snap, scopeNodes, primary, others, nil, params, resolvedSecrets, secretNames, recByName, &record, opts.DryRun)
	if err != nil {
		record.Status = "failed"
		record.Message = log.Redact(err.Error())
		record.UpdatedAt = time.Now().UTC()
		_, _ = state.PutJSON(ctx, r.Store, actionKey, record, prevRev)
		return record, err
	}

	record.Status = "ok"
	record.UpdatedAt = time.Now().UTC()
	if !opts.DryRun {
		_, _ = state.PutJSON(ctx, r.Store, actionKey, record, prevRev)
	}
	return record, nil
}

// RunRemoveHooks runs onRemove steps for all actions on a set before leavingNodes are deleted.
func (r *Runner) RunRemoveHooks(
	ctx context.Context,
	set *spec.ResourceSet,
	leavingNodeNames []string,
	opts RunOptions,
) error {
	if len(leavingNodeNames) == 0 || len(set.Actions) == 0 {
		return nil
	}
	leavingSet := map[string]bool{}
	for _, n := range leavingNodeNames {
		leavingSet[n] = true
	}

	records, recByName, err := r.loadNodeRecords(ctx, set.Name)
	if err != nil {
		return err
	}
	snap := bootstrap.BuildSetSnapshot(set, records)

	for _, binding := range set.Actions {
		a, srcSHA, err := r.LoadFromRef(ctx, binding.Name)
		if err != nil {
			if opts.ForceRemove {
				continue
			}
			return err
		}
		if a.Spec.OnRemove == nil || len(a.Spec.OnRemove.Steps) == 0 {
			continue
		}
		scopeAll := filterScopeNodes(snap.Nodes, binding.Groups)
		var remaining, removed []recipe.NodeContext
		for _, n := range scopeAll {
			if leavingSet[n.Name] {
				removed = append(removed, n)
			} else {
				remaining = append(remaining, n)
			}
		}
		if len(removed) == 0 {
			continue
		}

		params := resolveActionParams(a.Spec.Params, set.Vars, binding.Params, opts.Vars)
		var resolvedSecrets map[string]string
		if len(a.Spec.Secrets) > 0 && r.Secrets != nil {
			resolvedSecrets, err = r.Secrets.ResolveDeclared(ctx, set, a.Metadata.Name, a.Spec.Secrets, binding.Secrets)
			if err != nil {
				if opts.ForceRemove {
					continue
				}
				return err
			}
			defer log.ClearSecrets()
		}
		secretNames := make([]string, 0, len(resolvedSecrets))
		for k := range resolvedSecrets {
			secretNames = append(secretNames, k)
		}

		baseTmplEnv := recipe.TemplateContext(recipe.Bundle{
			Params:  params,
			Vars:    params,
			Nodes:   snap.Nodes,
			Groups:  snap.Groups,
			Targets: remaining,
			Removed: removed,
			Set:     snap.Set,
		}, nil, resolvedSecrets, nil, nil)

		// Choose primary from remaining nodes (so if the old primary is being removed, a new one takes over).
		primary, err := SelectPrimary(remaining, a.Spec.Primary, opts.Primary, baseTmplEnv)
		if err != nil {
			if opts.ForceRemove {
				continue
			}
			return err
		}
		others := excludePrimary(remaining, primary)

		actionKey := state.ActionKey(set.Name, a.Metadata.Name)
		prev, prevRev, _ := state.GetJSON[ActionRecord](ctx, r.Store, actionKey)
		rec := ActionRecord{
			Set:         set.Name,
			Name:        a.Metadata.Name,
			Version:     a.Metadata.Version,
			SourceSHA:   srcSHA,
			StepReports: map[string][]StepNodeReport{},
			Steps:       map[string]recipe.StepOutput{},
			OnceMarkers: map[string]recipe.OnceMarker{},
			UpdatedAt:   time.Now().UTC(),
		}
		if primary != nil {
			rec.Primary = primary.Name
		}
		if len(prev.OnceMarkers) > 0 {
			maps.Copy(rec.OnceMarkers, prev.OnceMarkers)
		}

		if err := r.executeSteps(ctx, set, a, a.Spec.OnRemove.Steps, snap, remaining, primary, others, removed, params, resolvedSecrets, secretNames, recByName, &rec, opts.DryRun); err != nil {
			rec.Status = "failed"
			rec.Message = log.Redact(err.Error())
			_, _ = state.PutJSON(ctx, r.Store, actionKey, rec, prevRev)
			if !opts.ForceRemove {
				return fmt.Errorf("onRemove action %s failed (use --force-remove to override): %w", a.Metadata.Name, err)
			}
			continue
		}
		// Record new primary on the action record.
		if prev.Primary != rec.Primary && rec.Primary != "" {
			prev.Primary = rec.Primary
			prev.UpdatedAt = time.Now().UTC()
			_, _ = state.PutJSON(ctx, r.Store, actionKey, prev, prevRev)
		}
	}
	return nil
}

func (r *Runner) executeSteps(
	ctx context.Context,
	set *spec.ResourceSet,
	a DeployAction,
	steps []StepSpec,
	snap bootstrap.SetSnapshot,
	targets []recipe.NodeContext,
	primary *recipe.NodeContext,
	others []recipe.NodeContext,
	removed []recipe.NodeContext,
	params map[string]any,
	resolvedSecrets map[string]string,
	secretNames []string,
	recByName map[string]state.NodeRecord,
	record *ActionRecord,
	dryRun bool,
) error {
	_ = set
	for _, step := range steps {
		selEnv := recipe.TemplateContext(recipe.Bundle{
			Params:  params,
			Vars:    params,
			Nodes:   snap.Nodes,
			Groups:  snap.Groups,
			Targets: targets,
			Primary: primary,
			Others:  others,
			Removed: removed,
			Set:     snap.Set,
			Steps:   record.Steps,
		}, nil, resolvedSecrets, nil, nil)

		selected, err := ResolveTarget(step.On, targets, primary, selEnv)
		if err != nil {
			return fmt.Errorf("step %s target: %w", step.ID, err)
		}
		if len(selected) == 0 {
			reason := "on: matched no nodes in scope"
			record.StepReports[step.ID] = append(record.StepReports[step.ID], StepNodeReport{Skipped: true, Reason: reason})
			if step.Required {
				return fmt.Errorf("step %s: %s (required: true)", step.ID, reason)
			}
			continue
		}

		stepOut := recipe.StepOutput{}
		sink := progress.Safe(r.Progress)
		for _, nodeCtx := range selected {
			nodeRec, ok := recByName[nodeCtx.Name]
			if !ok {
				return fmt.Errorf("step %s: node record %q not found", step.ID, nodeCtx.Name)
			}
			stepStarted := time.Now()
			sink.Emit(progress.Event{
				Scope:  "action",
				Target: nodeCtx.Name,
				Step:   a.Metadata.Name + "/" + step.ID,
				Phase:  "start",
			})
			runID := newActionRunID()
			stepRecipe := recipe.Recipe{
				APIVersion: recipe.APIVersionV1Alpha2,
				Kind:       recipe.KindNodeRecipe,
				Metadata: recipe.RecipeMeta{
					Name:    a.Metadata.Name + "/" + step.ID,
					Version: a.Metadata.Version,
				},
				Spec: recipe.RecipeSpec{
					Env:         a.Spec.Env,
					PathPrepend: a.Spec.PathPrepend,
					Resources:   step.Resources,
				},
			}
			bundle := recipe.Bundle{
				RunID:       runID,
				Vars:        params,
				Params:      params,
				Node:        nodeCtx,
				Nodes:       snap.Nodes,
				Groups:      snap.Groups,
				Targets:     targets,
				Primary:     primary,
				Others:      others,
				Removed:     removed,
				Set:         snap.Set,
				Steps:       record.Steps,
				Run:         recipe.RunContext{ID: runID, Kind: Kind, Action: a.Metadata.Name, Step: step.ID},
				Recipes:     []recipe.Recipe{stepRecipe},
				SecretNames: secretNames,
				OnceMarkers: record.OnceMarkers,
				IsAction:    true,
			}

			rep, runErr := r.Executor.RunBundle(ctx, nodeRec, bundle, resolvedSecrets, dryRun)
			repCopy := rep
			record.StepReports[step.ID] = append(record.StepReports[step.ID], StepNodeReport{
				Node:   nodeCtx.Name,
				Report: &repCopy,
			})
			// Merge once markers even if a later resource failed.
			for k, m := range rep.OnceMarkers {
				record.OnceMarkers[k] = m
			}
			if runErr != nil {
				sink.Emit(progress.Event{
					Scope:    "action",
					Target:   nodeCtx.Name,
					Step:     a.Metadata.Name + "/" + step.ID,
					Phase:    "error",
					Message:  runErr.Error(),
					Duration: time.Since(stepStarted),
				})
				return fmt.Errorf("action %s step %s node %s: %w", a.Metadata.Name, step.ID, nodeCtx.Name, runErr)
			}
			if !rep.Success {
				sink.Emit(progress.Event{
					Scope:    "action",
					Target:   nodeCtx.Name,
					Step:     a.Metadata.Name + "/" + step.ID,
					Phase:    "error",
					Message:  "step failed",
					Duration: time.Since(stepStarted),
				})
				return fmt.Errorf("action %s step %s failed on node %s", a.Metadata.Name, step.ID, nodeCtx.Name)
			}
			sink.Emit(progress.Event{
				Scope:    "action",
				Target:   nodeCtx.Name,
				Step:     a.Metadata.Name + "/" + step.ID,
				Phase:    "done",
				Duration: time.Since(stepStarted),
			})
			stepOut.Nodes = append(stepOut.Nodes, recipe.StepNodeOutput{
				Node:    nodeCtx,
				Results: rep.Results,
			})
		}
		record.Steps[step.ID] = stepOut
	}
	return nil
}

func (r *Runner) refreshFacts(ctx context.Context, set *spec.ResourceSet, nodes []recipe.NodeContext, recByName map[string]state.NodeRecord) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for _, n := range nodes {
		wg.Add(1)
		go func(nc recipe.NodeContext) {
			defer wg.Done()
			rec := recByName[nc.Name]
			fMap, err := r.Executor.FetchFacts(ctx, rec)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("refresh facts on %s: %w", nc.Name, err)
				}
				mu.Unlock()
				return
			}
			key := state.SetNodeKey(set.Name, nc.Name)
			if cur, rev, err := state.GetJSON[state.NodeRecord](ctx, r.Store, key); err == nil {
				cur.Facts = fMap
				cur.UpdatedAt = time.Now().UTC()
				_, _ = state.PutJSON(ctx, r.Store, key, cur, rev)
			}
		}(n)
	}
	wg.Wait()
	return firstErr
}

func (r *Runner) loadNodeRecords(ctx context.Context, setName string) ([]state.NodeRecord, map[string]state.NodeRecord, error) {
	items, err := r.Store.List(ctx, state.Key("set/"+setName+"/node/"))
	if err != nil {
		return nil, nil, err
	}
	records := make([]state.NodeRecord, 0, len(items))
	byName := make(map[string]state.NodeRecord, len(items))
	for _, it := range items {
		var nr state.NodeRecord
		if err := json.Unmarshal(it.Value, &nr); err != nil {
			continue
		}
		records = append(records, nr)
		byName[nr.Name] = nr
	}
	return records, byName, nil
}

func filterScopeNodes(all []recipe.NodeContext, groups []string) []recipe.NodeContext {
	if len(groups) == 0 {
		return append([]recipe.NodeContext(nil), all...)
	}
	allowed := map[string]bool{}
	for _, g := range groups {
		allowed[g] = true
	}
	var out []recipe.NodeContext
	for _, n := range all {
		if allowed[n.Group] {
			out = append(out, n)
		}
	}
	return out
}

func checkGate(scopeNodes []recipe.NodeContext, recByName map[string]state.NodeRecord, requires []string) []string {
	var blocked []string
	if len(scopeNodes) == 0 {
		return []string{"no nodes in action scope"}
	}
	for _, n := range scopeNodes {
		rec, ok := recByName[n.Name]
		if !ok || rec.Init == nil || rec.Init.Status != "ok" {
			st := "pending"
			if ok && rec.Init != nil && rec.Init.Status != "" {
				st = rec.Init.Status
			} else if ok && rec.InitStatus != "" {
				st = rec.InitStatus
			}
			blocked = append(blocked, fmt.Sprintf("node %s init=%s", n.Name, st))
			continue
		}
		for _, req := range requires {
			reqName, reqConstraint := recipe.ParseIncludeRef(req)
			if !hasAppliedRecipe(rec.Init.AppliedRecipes, reqName, reqConstraint) {
				blocked = append(blocked, fmt.Sprintf("node %s missing recipe %s", n.Name, req))
			}
		}
	}
	return blocked
}

func hasAppliedRecipe(applied []string, wantName, wantConstraint string) bool {
	for _, item := range applied {
		n, v := recipe.ParseIncludeRef(item)
		if n != wantName {
			continue
		}
		if wantConstraint == "" {
			return true
		}
		if ok, err := source.MatchConstraint(wantConstraint, v); err == nil && ok {
			return true
		}
	}
	return false
}

func resolveActionParams(specs map[string]recipe.ParamSpec, setVars, actionParams map[string]any, cliVars map[string]string) map[string]any {
	out := map[string]any{}
	for k, ps := range specs {
		if ps.Default != nil {
			out[k] = ps.Default
		}
	}
	maps.Copy(out, setVars)
	maps.Copy(out, actionParams)
	for k, v := range cliVars {
		out[k] = v
	}
	return out
}

func computeActionInputHash(ver, sourceSHA string, params map[string]any, secretHashes map[string]string, scopeNodes []recipe.NodeContext) string {
	type nodeDigest struct {
		Name       string         `json:"name"`
		InstanceID string         `json:"instanceID"`
		PrivateIP  string         `json:"privateIP"`
		PublicIP   string         `json:"publicIP"`
		Zone       string         `json:"zone"`
		Vars       map[string]any `json:"vars,omitempty"`
	}
	digests := make([]nodeDigest, 0, len(scopeNodes))
	for _, n := range scopeNodes {
		digests = append(digests, nodeDigest{
			Name: n.Name, InstanceID: n.InstanceID, PrivateIP: n.PrivateIP,
			PublicIP: n.PublicIP, Zone: n.Zone, Vars: n.Vars,
		})
	}
	payload := struct {
		Version      string            `json:"version"`
		SourceSHA    string            `json:"sourceSHA,omitempty"`
		Params       map[string]any    `json:"params,omitempty"`
		SecretHashes map[string]string `json:"secretHashes,omitempty"`
		Nodes        []nodeDigest      `json:"nodes"`
	}{
		Version:      ver,
		SourceSHA:    sourceSHA,
		Params:       params,
		SecretHashes: secretHashes,
		Nodes:        digests,
	}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func markPrimaryInList(nodes []recipe.NodeContext, primaryName string) {
	for i := range nodes {
		nodes[i].Primary = nodes[i].Name == primaryName
	}
}

func newActionRunID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
