// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"fmt"
	"strconv"
	"strings"
)

// LoopItem represents one expanded iteration of a looped ResourceSpec.
type LoopItem struct {
	Spec    ResourceSpec
	BaseID  string
	Key     string
	Item    any
	LoopEnv map[string]any
}

// ExpandLoop expands a ResourceSpec with a loop: field into concrete per-item specs.
// If spec.Loop is nil, it returns a single item containing the spec unchanged.
// If the loop evaluates to an empty list, it returns an empty slice and nil error.
func ExpandLoop(spec ResourceSpec, env map[string]any, recipeName string) ([]LoopItem, error) {
	if spec.Loop == nil {
		return []LoopItem{{Spec: spec, BaseID: spec.ID}}, nil
	}

	var items []any
	switch lv := spec.Loop.(type) {
	case string:
		val, err := EvalExpr(lv, env)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: loop: %w", recipeName, spec.ID, err)
		}
		if val == nil {
			return nil, nil
		}
		items = toAnySlice(val)
	case []any:
		items = lv
	case []string:
		items = make([]any, len(lv))
		for i, s := range lv {
			items[i] = s
		}
	default:
		items = toAnySlice(lv)
	}

	if len(items) == 0 {
		return nil, nil
	}

	n := len(items)
	out := make([]LoopItem, 0, n)
	seenKeys := map[string]struct{}{}
	for i, rawItem := range items {
		loopMeta := map[string]any{
			"index":  i,
			"first":  i == 0,
			"last":   i == n-1,
			"length": n,
		}
		itemEnv := CloneEnv(env)
		itemEnv["loop"] = loopMeta

		// Render item itself if it is a map/string/slice from a literal YAML list.
		renderedItem, err := RenderValueInContext(rawItem, itemEnv, recipeName, spec.ID, fmt.Sprintf("loop[%d]", i))
		if err != nil {
			return nil, err
		}
		itemEnv["item"] = renderedItem

		key, err := resolveLoopKey(spec.LoopKey, renderedItem, itemEnv, i)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: loopKey: %w", recipeName, spec.ID, err)
		}
		if _, dup := seenKeys[key]; dup {
			return nil, fmt.Errorf("%s/%s: duplicate loop key %q", recipeName, spec.ID, key)
		}
		seenKeys[key] = struct{}{}

		clone := spec
		clone.ID = fmt.Sprintf("%s[%s]", spec.ID, key)
		clone.Loop = nil
		out = append(out, LoopItem{
			Spec:    clone,
			BaseID:  spec.ID,
			Key:     key,
			Item:    renderedItem,
			LoopEnv: itemEnv,
		})
	}
	return out, nil
}

func resolveLoopKey(loopKeyExpr string, item any, env map[string]any, idx int) (string, error) {
	if strings.TrimSpace(loopKeyExpr) != "" {
		if strings.Contains(loopKeyExpr, tmplDelimLeft) {
			s, err := RenderString(loopKeyExpr, env)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(s), nil
		}
		val, err := EvalExpr(loopKeyExpr, env)
		if err != nil {
			return "", err
		}
		return fnToString(val), nil
	}
	if name, ok := mapOrFieldLookup(item, "name"); ok {
		s := fnToString(name)
		if s != "" {
			return s, nil
		}
	}
	return strconv.Itoa(idx), nil
}
