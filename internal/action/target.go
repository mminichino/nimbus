// SPDX-License-Identifier: GPL-3.0-only

package action

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mminichino/nimbus/internal/recipe"
)

// SelectPrimary picks the primary node from scopeNodes using overrideName, spec.primary, or default (first).
func SelectPrimary(
	scopeNodes []recipe.NodeContext,
	specPrimary *TargetSelector,
	overrideName string,
	tmplEnv map[string]any,
) (*recipe.NodeContext, error) {
	if len(scopeNodes) == 0 {
		return nil, nil
	}
	if overrideName != "" {
		for i := range scopeNodes {
			if scopeNodes[i].Name == overrideName {
				cp := scopeNodes[i]
				cp.Primary = true
				return &cp, nil
			}
		}
		return nil, fmt.Errorf("primary override node %q not found in action scope", overrideName)
	}
	if specPrimary != nil && !specPrimary.IsEmpty() {
		sel := *specPrimary
		if sel.Select == "" && sel.Short == "" {
			sel.Select = "first"
		}
		matched, err := ResolveTarget(sel, scopeNodes, nil, tmplEnv)
		if err != nil {
			return nil, fmt.Errorf("spec.primary: %w", err)
		}
		if len(matched) == 0 {
			return nil, fmt.Errorf("spec.primary matched no nodes in scope")
		}
		cp := matched[0]
		cp.Primary = true
		return &cp, nil
	}
	cp := scopeNodes[0]
	cp.Primary = true
	return &cp, nil
}

// ResolveTarget resolves a step's on: selector against scopeNodes.
func ResolveTarget(
	sel TargetSelector,
	scopeNodes []recipe.NodeContext,
	primary *recipe.NodeContext,
	tmplEnv map[string]any,
) ([]recipe.NodeContext, error) {
	if sel.IsEmpty() {
		sel.Short = "primary"
	}

	if sel.Short != "" {
		rendered, err := recipe.RenderString(sel.Short, tmplEnv)
		if err != nil {
			return nil, fmt.Errorf("render on %q: %w", sel.Short, err)
		}
		short := strings.TrimSpace(rendered)
		switch {
		case short == "primary":
			if primary == nil {
				return nil, nil
			}
			return []recipe.NodeContext{*primary}, nil
		case short == "all":
			return append([]recipe.NodeContext(nil), scopeNodes...), nil
		case short == "others":
			return excludePrimary(scopeNodes, primary), nil
		case strings.HasPrefix(short, "group:"):
			gName := strings.TrimPrefix(short, "group:")
			var out []recipe.NodeContext
			for _, n := range scopeNodes {
				if n.Group == gName {
					out = append(out, n)
				}
			}
			return out, nil
		case strings.HasPrefix(short, "node:"):
			nName := strings.TrimPrefix(short, "node:")
			for _, n := range scopeNodes {
				if n.Name == nName {
					return []recipe.NodeContext{n}, nil
				}
			}
			return nil, nil
		default:
			return nil, fmt.Errorf("unsupported on: selector %q", short)
		}
	}

	// Long form: render groups & nodes, filter by groups, nodes, where, then apply select.
	allowedGroups := map[string]bool{}
	for _, g := range sel.Groups {
		ren, err := recipe.RenderString(g, tmplEnv)
		if err != nil {
			return nil, fmt.Errorf("render on.groups: %w", err)
		}
		allowedGroups[strings.TrimSpace(ren)] = true
	}
	allowedNodes := map[string]bool{}
	for _, n := range sel.Nodes {
		ren, err := recipe.RenderString(n, tmplEnv)
		if err != nil {
			return nil, fmt.Errorf("render on.nodes: %w", err)
		}
		allowedNodes[strings.TrimSpace(ren)] = true
	}

	var filtered []recipe.NodeContext
	for _, n := range scopeNodes {
		if len(allowedGroups) > 0 && !allowedGroups[n.Group] {
			continue
		}
		if len(allowedNodes) > 0 && !allowedNodes[n.Name] {
			continue
		}
		if strings.TrimSpace(sel.Where) != "" {
			nodeEnv := recipe.CloneEnv(tmplEnv)
			nodeEnv["node"] = recipe.NodeContextToMap(n)
			ok, err := recipe.EvalBoolExpr(sel.Where, nodeEnv)
			if err != nil {
				return nil, fmt.Errorf("on.where on node %s: %w", n.Name, err)
			}
			if !ok {
				continue
			}
		}
		filtered = append(filtered, n)
	}

	pick := strings.TrimSpace(sel.Select)
	if pick == "" || pick == "all" {
		return filtered, nil
	}
	switch {
	case pick == "first":
		if len(filtered) == 0 {
			return nil, nil
		}
		return []recipe.NodeContext{filtered[0]}, nil
	case pick == "last":
		if len(filtered) == 0 {
			return nil, nil
		}
		return []recipe.NodeContext{filtered[len(filtered)-1]}, nil
	case pick == "primary":
		if primary == nil {
			return nil, nil
		}
		for _, n := range filtered {
			if n.Name == primary.Name {
				return []recipe.NodeContext{n}, nil
			}
		}
		return nil, nil
	case pick == "others":
		return excludePrimary(filtered, primary), nil
	case strings.HasPrefix(pick, "index:"):
		idx, err := strconv.Atoi(strings.TrimPrefix(pick, "index:"))
		if err != nil || idx < 0 {
			return nil, fmt.Errorf("invalid on.select %q", pick)
		}
		if idx >= len(filtered) {
			return nil, nil
		}
		return []recipe.NodeContext{filtered[idx]}, nil
	default:
		return nil, fmt.Errorf("unsupported on.select %q", pick)
	}
}

func excludePrimary(nodes []recipe.NodeContext, primary *recipe.NodeContext) []recipe.NodeContext {
	var out []recipe.NodeContext
	for _, n := range nodes {
		if primary != nil && n.Name == primary.Name {
			continue
		}
		out = append(out, n)
	}
	return out
}
