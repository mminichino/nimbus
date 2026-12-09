// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// FactConfig is the with block for fact.
type FactConfig struct {
	Values  map[string]any `json:"values,omitempty"`
	Command string         `json:"command,omitempty"`
	Key     string         `json:"key,omitempty"`
	Parse   string         `json:"parse,omitempty"` // text|json
}

// Fact publishes custom facts onto .facts.custom.<key>.
type Fact struct {
	Meta
	Cfg       FactConfig
	Runner    cmdrun.Runner
	Published map[string]any
}

func (fa *Fact) Validate(_ facts.Facts) error {
	hasValues := len(fa.Cfg.Values) > 0
	hasCmd := strings.TrimSpace(fa.Cfg.Command) != ""
	if !hasValues && !hasCmd {
		return fmt.Errorf("fact: either values or command is required")
	}
	if hasCmd && fa.Cfg.Parse != "json" && strings.TrimSpace(fa.Cfg.Key) == "" {
		return fmt.Errorf("fact: key is required when using command with text parse")
	}
	if fa.Cfg.Parse != "" && fa.Cfg.Parse != "text" && fa.Cfg.Parse != "json" {
		return fmt.Errorf("fact: unsupported parse %q (want text or json)", fa.Cfg.Parse)
	}
	return nil
}

func (fa *Fact) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

// PublishedFacts returns the custom facts produced by this resource.
func (fa *Fact) PublishedFacts() map[string]any { return fa.Published }

func (fa *Fact) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	_ = apply
	out := map[string]any{}
	for k, v := range fa.Cfg.Values {
		out[k] = v
	}
	if strings.TrimSpace(fa.Cfg.Command) != "" {
		stdout, stderr, code, err := fa.Runner.Run(ctx, "sh", "-c", fa.Cfg.Command)
		if err != nil {
			return false, err
		}
		if code != 0 {
			return false, fmt.Errorf("fact command failed (exit %d): %s", code, strings.TrimSpace(stderr))
		}
		trimmed := strings.TrimSpace(stdout)
		if fa.Cfg.Parse == "json" {
			var parsed any
			if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
				return false, fmt.Errorf("fact json parse: %w", err)
			}
			if fa.Cfg.Key != "" {
				out[fa.Cfg.Key] = parsed
			} else if m, ok := parsed.(map[string]any); ok {
				for k, v := range m {
					out[k] = v
				}
			} else {
				return false, fmt.Errorf("fact json parse without key requires a JSON object")
			}
		} else {
			out[fa.Cfg.Key] = trimmed
		}
	}
	fa.Published = out
	// Check whether all facts already match existing custom facts (idempotent).
	if f.Custom != nil {
		allMatch := true
		for k, v := range out {
			if cur, ok := f.Custom[k]; !ok || fmt.Sprint(cur) != fmt.Sprint(v) {
				allMatch = false
				break
			}
		}
		if allMatch {
			return true, nil
		}
	}
	return true, nil
}
