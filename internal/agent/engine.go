// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/recipe"
)

// RunOptions configures an agent run.
type RunOptions struct {
	Bundle      recipe.Bundle
	Facts       facts.Facts
	Deps        Deps
	DryRun      bool
	OnlyRecipe  string
	Events      *EventWriter
	ReportPath  string
	LockPath    string
	SkipLock    bool
}

// Run executes resources in topo order.
func Run(ctx context.Context, opt RunOptions) (RunReport, error) {
	started := time.Now().UTC()
	report := RunReport{RunID: opt.Bundle.RunID, StartedAt: started, Success: true}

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

	all, err := FlattenBundle(opt.Bundle, opt.Deps)
	if err != nil {
		return report, err
	}
	if opt.OnlyRecipe != "" {
		filtered := all[:0]
		for _, r := range all {
			if r.Recipe() == opt.OnlyRecipe {
				filtered = append(filtered, r)
			}
		}
		all = filtered
	}
	if err := ValidateAll(all, opt.Facts); err != nil {
		return report, err
	}
	order, err := BuildGraph(all)
	if err != nil {
		return report, err
	}

	env := recipe.ConditionEnv(opt.Facts.ToMap(), mergeBundleVars(opt.Bundle), opt.Bundle.Node)

	for _, r := range order {
		spec := findSpec(opt.Bundle, r.Recipe(), r.ID())
		if spec != nil && spec.When != "" {
			ok, err := recipe.EvalCondition(spec.When, env)
			if err != nil {
				return report, err
			}
			if !ok {
				report.Skipped++
				events.emit(Event{Level: "info", Recipe: r.Recipe(), Resource: r.ID(), Phase: PhaseSkip, Msg: "when false"})
				report.Resources = append(report.Resources, ResStat{Recipe: r.Recipe(), ID: r.ID(), Kind: r.Kind(), Status: "skipped"})
				continue
			}
		}

		converged, err := r.CheckApply(ctx, opt.Facts, !opt.DryRun)
		changed := !converged
		if err != nil {
			report.Failed++
			report.Success = false
			events.emit(Event{Level: "error", Recipe: r.Recipe(), Resource: r.ID(), Phase: PhaseFail, Msg: err.Error()})
			report.Resources = append(report.Resources, ResStat{Recipe: r.Recipe(), ID: r.ID(), Kind: r.Kind(), Status: "failed", Message: err.Error()})
			if !r.OnFailureContinue() {
				break
			}
			continue
		}
		if opt.DryRun && !converged {
			events.emit(Event{Level: "info", Recipe: r.Recipe(), Resource: r.ID(), Phase: PhaseCheck, Changed: boolPtr(false), Msg: "would change"})
		} else if !opt.DryRun {
			phase := PhaseApply
			if converged {
				phase = PhaseCheck
			}
			events.emit(Event{Level: "info", Recipe: r.Recipe(), Resource: r.ID(), Phase: phase, Changed: boolPtr(changed)})
		}
		if changed && !opt.DryRun {
			report.Changed++
		}
		report.Resources = append(report.Resources, ResStat{Recipe: r.Recipe(), ID: r.ID(), Kind: r.Kind(), Status: "done", Changed: changed && !opt.DryRun})
	}

	report.FinishedAt = time.Now().UTC()
	if err := writeReport(opt, report); err != nil {
		return report, err
	}
	return report, nil
}

func mergeBundleVars(b recipe.Bundle) map[string]any {
	out := map[string]any{}
	for k, v := range b.Vars {
		out[k] = v
	}
	return out
}

func findSpec(b recipe.Bundle, recipeName, id string) *recipe.ResourceSpec {
	for _, r := range b.Recipes {
		if r.Metadata.Name != recipeName {
			continue
		}
		for i := range r.Spec.Resources {
			if r.Spec.Resources[i].ID == id {
				return &r.Spec.Resources[i]
			}
		}
	}
	return nil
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