// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/mminichino/nimbus/internal/profile"
)

// ResolveInput controls bundle resolution for one node.
type ResolveInput struct {
	RunID      string
	Profile    profile.Profile
	ExtraVars  map[string]any
	RecipeVars []profile.RecipeEntry // vars merged per recipe entry from profile
	Node       NodeContext
}

// ResolveBundle expands a profile into an agent-ready bundle.
func (c *Catalog) ResolveBundle(ctx context.Context, in ResolveInput) (Bundle, string, error) {
	if in.RunID == "" {
		return Bundle{}, "", fmt.Errorf("runID is required")
	}
	vars := map[string]any{}
	for k, v := range in.Profile.Spec.Vars {
		vars[k] = v
	}
	maps.Copy(vars, in.ExtraVars)

	seen := map[string]struct{}{}
	var recipes []Recipe
	for _, entry := range in.Profile.Spec.Recipes {
		r, _, err := c.ResolveVersion(ctx, entry.Name, entry.Version)
		if err != nil {
			return Bundle{}, "", err
		}
		r, err = c.flattenIncludes(ctx, r, seen, entry.Vars)
		if err != nil {
			return Bundle{}, "", err
		}
		recipes = append(recipes, r)
	}
	b := Bundle{
		RunID:   in.RunID,
		Vars:    vars,
		Node:    in.Node,
		Recipes: recipes,
	}
	if err := ValidateBundle(b); err != nil {
		return Bundle{}, "", err
	}
	hash, err := bundleHash(b)
	if err != nil {
		return Bundle{}, "", err
	}
	return b, hash, nil
}

func (c *Catalog) flattenIncludes(ctx context.Context, r Recipe, seen map[string]struct{}, entryVars map[string]any) (Recipe, error) {
	key := r.Metadata.Name + "@" + r.Metadata.Version
	if _, ok := seen[key]; ok {
		return r, nil
	}
	seen[key] = struct{}{}

	var merged []ResourceSpec
	for _, inc := range r.Spec.Include {
		name, ver := ParseIncludeRef(inc)
		child, _, err := c.ResolveVersion(ctx, name, ver)
		if err != nil {
			return Recipe{}, err
		}
		child, err = c.flattenIncludes(ctx, child, seen, nil)
		if err != nil {
			return Recipe{}, err
		}
		merged = append(merged, child.Spec.Resources...)
	}
	merged = append(merged, r.Spec.Resources...)
	out := r
	out.Spec.Include = nil
	out.Spec.Resources = merged
	if entryVars != nil {
		if out.Spec.Vars == nil {
			out.Spec.Vars = map[string]any{}
		}
		maps.Copy(out.Spec.Vars, entryVars)
	}
	return out, nil
}

func bundleHash(b Bundle) (string, error) {
	// Vars + recipes + node disks affect idempotency.
	payload := struct {
		Vars    map[string]any `json:"vars"`
		Node    NodeContext    `json:"node"`
		Recipes []Recipe       `json:"recipes"`
	}{Vars: b.Vars, Node: b.Node, Recipes: b.Recipes}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
