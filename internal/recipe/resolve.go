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
	RunID        string
	Profile      profile.Profile
	ExtraVars    map[string]any // CLI --var overrides (highest precedence)
	SetVars      map[string]any // Set-level vars
	GroupVars    map[string]any // Group-level vars
	RecipeVars   []profile.RecipeEntry
	Node         NodeContext
	Nodes        []NodeContext
	Groups       map[string]GroupContext
	Set          SetContext
	SecretNames  []string
	SecretHashes map[string]string // secret name -> sha256(value) for hash calculation only
}

// ResolveBundle expands a profile into an agent-ready bundle.
func (c *Catalog) ResolveBundle(ctx context.Context, in ResolveInput) (Bundle, string, error) {
	if in.RunID == "" {
		return Bundle{}, "", fmt.Errorf("runID is required")
	}
	// Param/var precedence (lowest -> highest):
	// 1. Recipe params[].default (applied per recipe below)
	// 2. Profile vars / entry params
	// 3. Set vars
	// 4. Group vars
	// 5. CLI --var (ExtraVars)
	vars := map[string]any{}
	maps.Copy(vars, in.Profile.Spec.Vars)
	maps.Copy(vars, in.SetVars)
	maps.Copy(vars, in.GroupVars)
	maps.Copy(vars, in.ExtraVars)

	seen := map[string]struct{}{}
	var recipes []Recipe
	for _, entry := range in.Profile.Spec.Recipes {
		r, _, err := c.ResolveVersion(ctx, entry.Name, entry.Version)
		if err != nil {
			return Bundle{}, "", err
		}
		expanded, err := c.expandIncludes(ctx, r, seen, entry.EffectiveParams())
		if err != nil {
			return Bundle{}, "", err
		}
		for i := range expanded {
			// Apply recipe param defaults without overriding higher-precedence vars.
			for k, ps := range expanded[i].Spec.Params {
				if ps.Default != nil {
					if _, exists := vars[k]; !exists {
						if expanded[i].Spec.Vars == nil {
							expanded[i].Spec.Vars = map[string]any{}
						}
						if _, inRecipe := expanded[i].Spec.Vars[k]; !inRecipe {
							expanded[i].Spec.Vars[k] = ps.Default
						}
					}
				}
			}
		}
		recipes = append(recipes, expanded...)
	}

	b := Bundle{
		RunID:       in.RunID,
		Vars:        vars,
		Params:      vars,
		Node:        in.Node,
		Nodes:       in.Nodes,
		Groups:      in.Groups,
		Set:         in.Set,
		Run:         RunContext{ID: in.RunID, Kind: KindNodeRecipe},
		Recipes:     recipes,
		SecretNames: in.SecretNames,
	}
	if err := ValidateBundle(b); err != nil {
		return Bundle{}, "", err
	}
	hash, err := BundleHash(b, in.SecretHashes)
	if err != nil {
		return Bundle{}, "", err
	}
	return b, hash, nil
}

func (c *Catalog) expandIncludes(ctx context.Context, r Recipe, seen map[string]struct{}, entryVars map[string]any) ([]Recipe, error) {
	key := r.Metadata.Name + "@" + r.Metadata.Version
	if _, ok := seen[key]; ok {
		return nil, nil
	}
	seen[key] = struct{}{}

	var out []Recipe
	for _, inc := range r.Spec.Include {
		name, ver := ParseIncludeRef(inc)
		child, _, err := c.ResolveVersion(ctx, name, ver)
		if err != nil {
			return nil, err
		}
		children, err := c.expandIncludes(ctx, child, seen, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, children...)
	}
	cur := r
	cur.Spec.Include = nil
	if entryVars != nil {
		if cur.Spec.Vars == nil {
			cur.Spec.Vars = map[string]any{}
		}
		maps.Copy(cur.Spec.Vars, entryVars)
	}
	out = append(out, cur)
	return out, nil
}

// BundleHash computes a deterministic SHA-256 hash of a bundle plus optional secret value hashes.
func BundleHash(b Bundle, secretHashes map[string]string) (string, error) {
	payload := struct {
		Vars         map[string]any    `json:"vars"`
		Params       map[string]any    `json:"params,omitempty"`
		Node         NodeContext       `json:"node"`
		Recipes      []Recipe          `json:"recipes"`
		SecretHashes map[string]string `json:"secretHashes,omitempty"`
	}{
		Vars:         b.Vars,
		Params:       b.Params,
		Node:         b.Node,
		Recipes:      b.Recipes,
		SecretHashes: secretHashes,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
