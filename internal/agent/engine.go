// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/recipe"
)

// RunOptions configures an agent run.
type RunOptions struct {
	Bundle      recipe.Bundle
	Facts       facts.Facts
	Deps        Deps
	Secrets     map[string]string
	SecretsPath string
	DryRun      bool
	OnlyRecipe  string
	Events      *EventWriter
	ReportPath  string
	LockPath    string
	OnceDir     string
	SkipLock    bool
}

type resultReporter interface {
	ResourceResult() recipe.ResourceResult
}

type factPublisher interface {
	PublishedFacts() map[string]any
}

type preparedItem struct {
	recipe      recipe.Recipe
	spec        recipe.ResourceSpec // unrendered or eagerly rendered
	baseID      string
	loopKey     string
	loopEnv     map[string]any
	deferred    bool
	resource    Resource
	defaultEnv  map[string]string
	pathPrepend []string
}

// Run executes resources in topo order, supporting v1alpha1 and v1alpha2 semantics.
func Run(ctx context.Context, opt RunOptions) (RunReport, error) {
	started := time.Now().UTC()
	report := RunReport{
		RunID:       opt.Bundle.RunID,
		StartedAt:   started,
		Success:     true,
		Results:     map[string]recipe.ResourceResult{},
		OnceMarkers: map[string]recipe.OnceMarker{},
	}

	var lock *RunLock
	if !opt.DryRun && !opt.SkipLock {
		var err error
		lock, err = AcquireRunLock(opt.LockPath)
		if err != nil {
			return report, err
		}
		defer func() { _ = lock.Release() }()
	}

	events := opt.Events
	if events == nil {
		events = NewEventWriter(os.Stdout, false)
	}

	secrets, err := loadSecrets(opt)
	if err != nil {
		return report, err
	}
	for _, v := range secrets {
		log.RegisterSecret(v)
	}
	defer log.ClearSecrets()

	if opt.Deps.FS == nil {
		opt.Deps.FS = afero.NewOsFs()
	}
	bundleFiles := map[string][]byte{}
	for _, bf := range opt.Bundle.Files {
		if len(bf.Content) > 0 {
			bundleFiles[bf.Name] = bf.Content
		} else if bf.Path != "" {
			if data, err := afero.ReadFile(opt.Deps.FS, bf.Path); err == nil {
				bundleFiles[bf.Name] = data
			}
		}
	}
	opt.Deps.BundleFiles = bundleFiles

	if opt.Facts.Custom == nil {
		opt.Facts.Custom = map[string]any{}
	}

	results := map[string]recipe.ResourceResult{}
	changedMap := map[string]bool{}
	onceMarkers := map[string]recipe.OnceMarker{}
	maps.Copy(onceMarkers, opt.Bundle.OnceMarkers)

	baseEnv := recipe.TemplateContext(opt.Bundle, opt.Facts.ToMap(), secrets, results, changedMap)

	// 1. Validate recipes, check params, expand loops, render eager resources.
	loopGroups := map[string][]string{}
	itemsByKey := map[string]*preparedItem{}
	var allResources []Resource

	for _, r := range opt.Bundle.Recipes {
		if opt.OnlyRecipe != "" && r.Metadata.Name != opt.OnlyRecipe {
			continue
		}
		if err := recipe.ValidateRecipe(r); err != nil {
			return report, err
		}

		mergedParams := MergeVars(opt.Bundle, r)
		for k, ps := range r.Spec.Params {
			if ps.Default != nil {
				if _, ok := mergedParams[k]; !ok {
					mergedParams[k] = ps.Default
				}
			}
		}
		if len(r.Spec.Params) > 0 {
			if err := recipe.ValidateParamValues(
				r.Metadata.Name, r.Spec.Params, mergedParams,
				"profile params, set vars, group vars, or --var",
			); err != nil {
				return report, err
			}
		}

		recipeEnv := recipe.CloneEnv(baseEnv)
		recipeEnv["params"] = mergedParams
		recipeEnv["vars"] = mergedParams

		renderedDefaultEnv, err := renderEnvMap(r.Spec.Env, recipeEnv, r.Metadata.Name)
		if err != nil {
			return report, err
		}
		renderedPathPrepend, err := renderStringSlice(r.Spec.PathPrepend, recipeEnv, r.Metadata.Name, "spec.pathPrepend")
		if err != nil {
			return report, err
		}

		for _, rawSpec := range r.Spec.Resources {
			rawSpec.RecipeName = r.Metadata.Name
			changedMap[rawSpec.ID] = false
			if rawSpec.Loop != nil {
				expanded, err := recipe.ExpandLoop(rawSpec, recipeEnv, r.Metadata.Name)
				if err != nil {
					return report, err
				}
				groupKey := refKeyString(r.Metadata.Name, rawSpec.ID)
				if len(expanded) == 0 {
					loopGroups[groupKey] = nil
					report.Skipped++
					events.emit(Event{Level: "info", Recipe: r.Metadata.Name, Resource: rawSpec.ID, Phase: PhaseSkip, Msg: "empty loop"})
					report.Resources = append(report.Resources, ResStat{Recipe: r.Metadata.Name, ID: rawSpec.ID, Kind: rawSpec.Type, Status: "skipped", Message: "empty loop"})
					continue
				}
				var keys []string
				for _, li := range expanded {
					li.Spec.RecipeName = r.Metadata.Name
					pi, err := prepareItem(r, li.Spec, li.BaseID, li.Key, li.LoopEnv, renderedDefaultEnv, renderedPathPrepend, opt.Deps, opt.Facts)
					if err != nil {
						return report, err
					}
					k := refKeyString(r.Metadata.Name, li.Spec.ID)
					itemsByKey[k] = pi
					allResources = append(allResources, pi.resource)
					keys = append(keys, k)
				}
				loopGroups[groupKey] = keys
				continue
			}

			pi, err := prepareItem(r, rawSpec, rawSpec.ID, "", recipeEnv, renderedDefaultEnv, renderedPathPrepend, opt.Deps, opt.Facts)
			if err != nil {
				return report, err
			}
			k := refKeyString(r.Metadata.Name, rawSpec.ID)
			itemsByKey[k] = pi
			allResources = append(allResources, pi.resource)
		}
	}

	order, err := BuildGraphWithOptions(allResources, GraphOptions{LoopGroups: loopGroups})
	if err != nil {
		return report, err
	}

	// 2. Execute non-handler resources in topo order; track notified handlers.
	notifiedHandlers := map[string]bool{}
	var handlersInOrder []Resource

	for _, resObj := range order {
		key := refKeyString(resObj.Recipe(), resObj.ID())
		pi := itemsByKey[key]
		if pi.spec.Handler {
			handlersInOrder = append(handlersInOrder, resObj)
			continue
		}
		stop, err := executeItem(ctx, opt, pi, &report, events, results, changedMap, onceMarkers, notifiedHandlers)
		if err != nil {
			return report, err
		}
		if stop {
			break
		}
	}

	// 3. Execute notified handlers once each at the end of the recipe/step.
	if report.Success {
		for _, resObj := range handlersInOrder {
			key := refKeyString(resObj.Recipe(), resObj.ID())
			if !notifiedHandlers[key] {
				continue
			}
			pi := itemsByKey[key]
			stop, err := executeItem(ctx, opt, pi, &report, events, results, changedMap, onceMarkers, notifiedHandlers)
			if err != nil {
				return report, err
			}
			if stop {
				break
			}
		}
	}

	report.Facts = opt.Facts.ToMap()
	report.Results = results
	report.OnceMarkers = onceMarkers
	report.FinishedAt = time.Now().UTC()
	if err := writeReport(opt, report); err != nil {
		return report, err
	}
	return report, nil
}

func prepareItem(
	r recipe.Recipe,
	spec recipe.ResourceSpec,
	baseID, loopKey string,
	itemEnv map[string]any,
	defaultEnv map[string]string,
	pathPrepend []string,
	deps Deps,
	f facts.Facts,
) (*preparedItem, error) {
	deferred := recipe.ReferencesRuntimeState(spec.With) || recipe.ReferencesRuntimeState(spec.When)
	pi := &preparedItem{
		recipe:      r,
		spec:        spec,
		baseID:      baseID,
		loopKey:     loopKey,
		loopEnv:     itemEnv,
		deferred:    deferred,
		defaultEnv:  defaultEnv,
		pathPrepend: pathPrepend,
	}

	resDeps := deps
	resDeps.DefaultEnv = defaultEnv
	resDeps.PathPrepend = pathPrepend
	resDeps.TemplateEnv = itemEnv

	if !deferred {
		renderedWith, err := renderResourceWith(spec, itemEnv, r.Metadata.Name)
		if err != nil {
			return nil, err
		}
		pi.spec.With = renderedWith
		built, err := buildOne(resDeps, pi.spec)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", r.Metadata.Name, spec.ID, err)
		}
		if err := built.Validate(f); err != nil {
			return nil, fmt.Errorf("%s/%s: %w", r.Metadata.Name, spec.ID, err)
		}
		pi.resource = built
	} else {
		// Build a placeholder with unrendered spec so graph construction has requires/notify/id.
		pi.resource = &deferredPlaceholder{spec: spec}
	}
	return pi, nil
}

// deferredPlaceholder satisfies Resource for dependency graph ordering before deferred render.
type deferredPlaceholder struct {
	spec recipe.ResourceSpec
}

func (d *deferredPlaceholder) Kind() string               { return d.spec.Type }
func (d *deferredPlaceholder) ID() string                 { return d.spec.ID }
func (d *deferredPlaceholder) Recipe() string             { return d.spec.RecipeName }
func (d *deferredPlaceholder) Validate(facts.Facts) error { return nil }
func (d *deferredPlaceholder) Requires() []recipe.Ref {
	out := make([]recipe.Ref, 0, len(d.spec.Requires))
	for _, r := range d.spec.Requires {
		out = append(out, recipe.Ref{Recipe: d.spec.RecipeName, ID: r})
	}
	return out
}
func (d *deferredPlaceholder) AutoEdges([]peer.Info) []recipe.Ref { return nil }
func (d *deferredPlaceholder) CheckApply(context.Context, facts.Facts, bool) (bool, error) {
	return true, nil
}
func (d *deferredPlaceholder) OnFailureContinue() bool { return d.spec.OnFailure == "continue" }
func (d *deferredPlaceholder) NotifyRefs() []recipe.Ref {
	out := make([]recipe.Ref, 0, len(d.spec.Notify))
	for _, n := range d.spec.Notify {
		out = append(out, recipe.Ref{Recipe: d.spec.RecipeName, ID: n})
	}
	return out
}

func renderResourceWith(spec recipe.ResourceSpec, env map[string]any, recipeName string) (map[string]any, error) {
	if spec.With == nil {
		return map[string]any{}, nil
	}
	out := make(map[string]any, len(spec.With))
	for k, v := range spec.With {
		// Bare expression fields inside with are NOT template-rendered here.
		if (spec.Type == "assert" && k == "that") || (spec.Type == "exec" && k == "retries") {
			if spec.Type == "exec" && k == "retries" {
				if rm, ok := v.(map[string]any); ok {
					cp := make(map[string]any, len(rm))
					for rk, rv := range rm {
						if rk == "until" {
							cp[rk] = rv
							continue
						}
						ren, err := recipe.RenderValueInContext(rv, env, recipeName, spec.ID, "with.retries."+rk)
						if err != nil {
							return nil, err
						}
						cp[rk] = ren
					}
					out[k] = cp
					continue
				}
			}
			out[k] = v
			continue
		}
		ren, err := recipe.RenderValueInContext(v, env, recipeName, spec.ID, "with."+k)
		if err != nil {
			return nil, err
		}
		out[k] = ren
	}
	return out, nil
}

func renderEnvMap(envMap map[string]string, tmplEnv map[string]any, recipeName string) (map[string]string, error) {
	if len(envMap) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(envMap))
	for k, v := range envMap {
		ren, err := recipe.RenderValueInContext(v, tmplEnv, recipeName, "", "spec.env."+k)
		if err != nil {
			return nil, err
		}
		out[k] = fmt.Sprint(ren)
	}
	return out, nil
}

func renderStringSlice(items []string, tmplEnv map[string]any, recipeName, field string) ([]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for i, v := range items {
		ren, err := recipe.RenderValueInContext(v, tmplEnv, recipeName, "", fmt.Sprintf("%s[%d]", field, i))
		if err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprint(ren))
	}
	return out, nil
}

func executeItem(
	ctx context.Context,
	opt RunOptions,
	pi *preparedItem,
	report *RunReport,
	events *EventWriter,
	results map[string]recipe.ResourceResult,
	changedMap map[string]bool,
	onceMarkers map[string]recipe.OnceMarker,
	notifiedHandlers map[string]bool,
) (stop bool, fatalErr error) {
	// Refresh live env with current facts, results, and changed map.
	curEnv := recipe.CloneEnv(pi.loopEnv)
	curEnv["facts"] = opt.Facts.ToMap()
	curEnv["os"] = opt.Facts.ToMap()["os"]
	curEnv["changed"] = changedMap
	resMap := map[string]any{}
	for k, r := range results {
		resMap[k] = map[string]any{"rc": r.RC, "stdout": r.Stdout, "stderr": r.Stderr, "changed": r.Changed}
	}
	curEnv["results"] = resMap

	// Evaluate when condition.
	if pi.spec.When != "" {
		var ok bool
		var err error
		if pi.recipe.IsV1Alpha2() {
			ok, err = recipe.EvalBoolExpr(pi.spec.When, curEnv)
		} else {
			ok, err = recipe.EvalCondition(pi.spec.When, curEnv)
		}
		if err != nil {
			return false, err
		}
		if !ok {
			report.Skipped++
			events.emit(Event{Level: "info", Recipe: pi.recipe.Metadata.Name, Resource: pi.spec.ID, Phase: PhaseSkip, Msg: "when false"})
			report.Resources = append(report.Resources, ResStat{Recipe: pi.recipe.Metadata.Name, ID: pi.spec.ID, Kind: pi.spec.Type, Status: "skipped"})
			return false, nil
		}
	}

	// Deferred rendering for resources referencing .results or .changed.
	resObj := pi.resource
	if pi.deferred {
		renderedWith, err := renderResourceWith(pi.spec, curEnv, pi.recipe.Metadata.Name)
		if err != nil {
			return false, err
		}
		pi.spec.With = renderedWith
		resDeps := opt.Deps
		resDeps.DefaultEnv = pi.defaultEnv
		resDeps.PathPrepend = pi.pathPrepend
		resDeps.TemplateEnv = curEnv
		built, err := buildOne(resDeps, pi.spec)
		if err != nil {
			return false, fmt.Errorf("%s/%s: %w", pi.recipe.Metadata.Name, pi.spec.ID, err)
		}
		if err := built.Validate(opt.Facts); err != nil {
			return false, fmt.Errorf("%s/%s: %w", pi.recipe.Metadata.Name, pi.spec.ID, err)
		}
		resObj = built
	}

	// Check once marker.
	onceKey := buildOnceKey(opt.Bundle, pi)
	inputHash := hashInputs(pi.spec.With)
	if pi.spec.Once != recipe.OnceNone {
		if marker, ok := lookupOnceMarker(opt, onceMarkers, onceKey); ok {
			if pi.spec.Once == recipe.OnceTrue || (pi.spec.Once == recipe.OnceInputs && marker.InputHash == inputHash) {
				if pi.spec.Register != "" && marker.Result != nil {
					results[pi.spec.Register] = *marker.Result
				}
				report.Skipped++
				events.emit(Event{Level: "info", Recipe: pi.recipe.Metadata.Name, Resource: pi.spec.ID, Phase: PhaseSkip, Msg: "once already ran"})
				report.Resources = append(report.Resources, ResStat{Recipe: pi.recipe.Metadata.Name, ID: pi.spec.ID, Kind: pi.spec.Type, Status: "skipped", Message: "once"})
				return false, nil
			}
		}
	}

	converged, err := resObj.CheckApply(ctx, opt.Facts, !opt.DryRun)
	changed := !converged
	if err != nil {
		msg := log.Redact(err.Error())
		report.Failed++
		report.Success = false
		events.emit(Event{Level: "error", Recipe: resObj.Recipe(), Resource: resObj.ID(), Phase: PhaseFail, Msg: msg})
		report.Resources = append(report.Resources, ResStat{Recipe: resObj.Recipe(), ID: resObj.ID(), Kind: resObj.Kind(), Status: "failed", Message: msg})
		if !resObj.OnFailureContinue() {
			return true, nil
		}
		return false, nil
	}

	// Capture custom facts published by fact resources.
	if fp, ok := resObj.(factPublisher); ok {
		for k, v := range fp.PublishedFacts() {
			opt.Facts.Custom[k] = v
		}
	}

	// Capture registered output.
	var resResult *recipe.ResourceResult
	if rr, ok := resObj.(resultReporter); ok {
		r := rr.ResourceResult()
		r.Changed = changed && !opt.DryRun
		resResult = &r
	} else {
		r := recipe.ResourceResult{RC: 0, Changed: changed && !opt.DryRun}
		resResult = &r
	}
	if pi.spec.Register != "" {
		results[pi.spec.Register] = *resResult
	}

	// Update .changed map (for looped resources, true if any item changed).
	if changed && !opt.DryRun {
		changedMap[pi.baseID] = true
		changedMap[pi.spec.ID] = true
		for _, nref := range resObj.NotifyRefs() {
			notifiedHandlers[refKeyString(nref.Recipe, nref.ID)] = true
		}
	} else {
		if _, exists := changedMap[pi.baseID]; !exists {
			changedMap[pi.baseID] = false
		}
	}

	// Persist once marker when applied.
	if pi.spec.Once != recipe.OnceNone && !opt.DryRun {
		marker := recipe.OnceMarker{
			Key:       onceKey,
			InputHash: inputHash,
			Result:    resResult,
		}
		onceMarkers[onceKey] = marker
		if !opt.Bundle.IsAction {
			_ = writeDiskOnceMarker(opt, onceKey, marker)
		}
	}

	if opt.DryRun && !converged {
		events.emit(Event{Level: "info", Recipe: resObj.Recipe(), Resource: resObj.ID(), Phase: PhaseCheck, Changed: boolPtr(false), Msg: "would change"})
	} else if !opt.DryRun {
		phase := PhaseApply
		if converged {
			phase = PhaseCheck
		}
		events.emit(Event{Level: "info", Recipe: resObj.Recipe(), Resource: resObj.ID(), Phase: phase, Changed: boolPtr(changed)})
	}
	if changed && !opt.DryRun {
		report.Changed++
	}
	report.Resources = append(report.Resources, ResStat{Recipe: resObj.Recipe(), ID: resObj.ID(), Kind: resObj.Kind(), Status: "done", Changed: changed && !opt.DryRun})
	return false, nil
}

func buildOnceKey(b recipe.Bundle, pi *preparedItem) string {
	if b.IsAction {
		return fmt.Sprintf("action/%s/%s/%s", b.Run.Action, b.Run.Step, pi.spec.ID)
	}
	inst := b.Node.InstanceID
	if inst == "" {
		inst = b.Node.Name
	}
	return fmt.Sprintf("node/%s/%s/%s", inst, pi.recipe.Metadata.Name, pi.spec.ID)
}

func hashInputs(with map[string]any) string {
	data, _ := json.Marshal(with)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func lookupOnceMarker(opt RunOptions, inMem map[string]recipe.OnceMarker, key string) (recipe.OnceMarker, bool) {
	if m, ok := inMem[key]; ok {
		return m, true
	}
	if opt.Bundle.IsAction {
		return recipe.OnceMarker{}, false
	}
	dir := opt.OnceDir
	if dir == "" {
		dir = "/var/lib/nimbus/once"
	}
	sum := sha256.Sum256([]byte(key))
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
	data, err := afero.ReadFile(opt.Deps.FS, path)
	if err != nil {
		return recipe.OnceMarker{}, false
	}
	var m recipe.OnceMarker
	if err := json.Unmarshal(data, &m); err != nil {
		return recipe.OnceMarker{}, false
	}
	return m, true
}

func writeDiskOnceMarker(opt RunOptions, key string, m recipe.OnceMarker) error {
	dir := opt.OnceDir
	if dir == "" {
		dir = "/var/lib/nimbus/once"
	}
	if err := opt.Deps.FS.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(key))
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return afero.WriteFile(opt.Deps.FS, path, data, 0o600)
}

func loadSecrets(opt RunOptions) (map[string]string, error) {
	out := map[string]string{}
	maps.Copy(out, opt.Secrets)
	if opt.SecretsPath != "" {
		data, err := os.ReadFile(opt.SecretsPath)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("read secrets: %w", err)
		}
		if len(data) > 0 {
			var fileSecrets map[string]string
			if err := json.Unmarshal(data, &fileSecrets); err != nil {
				return nil, fmt.Errorf("parse secrets: %w", err)
			}
			maps.Copy(out, fileSecrets)
		}
	}
	return out, nil
}

func writeReport(opt RunOptions, report RunReport) error {
	path := opt.ReportPath
	if path == "" {
		path = filepath.Join("/var/lib/nimbus/reports", report.RunID+".json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	// Final report line (non-human stdout follows NDJSON events).
	if opt.Events != nil && !opt.Events.human {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "")
		_ = enc.Encode(map[string]any{"type": "RunReport", "report": report})
	}
	return nil
}
