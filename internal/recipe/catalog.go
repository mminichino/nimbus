// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/state"
)

// Source marks where a recipe was loaded from.
type Source string

const (
	SourceBuiltin Source = "builtin"
	SourceCustom  Source = "custom"
)

// ListedRecipe is a summary row for list output.
type ListedRecipe struct {
	Name        string `json:"name" yaml:"name"`
	Version     string `json:"version" yaml:"version"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Source      Source `json:"source" yaml:"source"`
}

// SourceResolver resolves a recipe reference (e.g. "ops:couchbase-server@^1.0" or "./recipe.yaml")
// from external/registered sources and returns the raw YAML bytes.
type SourceResolver func(ctx context.Context, ref string) ([]byte, error)

// Catalog loads built-in and state-backed recipes, with optional external source resolution.
type Catalog struct {
	s              state.Store
	sourceResolver SourceResolver
}

// NewCatalog creates a recipe catalog backed by state.
func NewCatalog(s state.Store) *Catalog {
	return &Catalog{s: s}
}

// WithSourceResolver attaches a fallback resolver for registered sources and local files.
func (c *Catalog) WithSourceResolver(fn SourceResolver) *Catalog {
	c.sourceResolver = fn
	return c
}

// IsBuiltinName reports whether name matches an embedded recipe.
func IsBuiltinName(name string) bool {
	_, err := LoadBuiltin(name)
	return err == nil
}

// ResolveVersion picks a stored, built-in, or source-registered recipe matching an optional version selector.
func (c *Catalog) ResolveVersion(ctx context.Context, name, version string) (Recipe, Source, error) {
	refStr := name
	if version != "" && !strings.Contains(name, "@") {
		refStr = name + "@" + version
	}
	isLocal := strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/")
	hasSource := !isLocal && strings.Contains(name, ":")

	if !isLocal && !hasSource {
		if r, err := LoadBuiltin(name); err == nil && versionMatches(version, r.Metadata.Version) {
			return r, SourceBuiltin, nil
		}
		if c.s != nil {
			items, err := c.s.List(ctx, state.Key("recipe/"+name+"/"))
			if err != nil {
				return Recipe{}, "", err
			}
			var chosen Recipe
			found := false
			for _, it := range items {
				ver := strings.TrimPrefix(string(it.Key), "recipe/"+name+"/")
				if ver == "" {
					continue
				}
				var r Recipe
				if err := json.Unmarshal(it.Value, &r); err != nil {
					continue
				}
				if !versionMatches(version, r.Metadata.Version) {
					continue
				}
				if !found || ver > chosen.Metadata.Version {
					chosen, found = r, true
				}
			}
			if found {
				return chosen, SourceCustom, nil
			}
		}
	}

	if c.sourceResolver != nil {
		data, err := c.sourceResolver(ctx, refStr)
		if err == nil {
			r, loadErr := LoadRecipe(data)
			if loadErr != nil {
				return Recipe{}, "", loadErr
			}
			return r, SourceCustom, nil
		}
		if hasSource || isLocal {
			return Recipe{}, "", err
		}
	}

	if !isLocal && !hasSource {
		if r, err := LoadBuiltin(name); err == nil && version == "" {
			return r, SourceBuiltin, nil
		}
	}
	return Recipe{}, "", fmt.Errorf("recipe %q version %q not found", name, version)
}

func versionMatches(want, have string) bool {
	want = strings.TrimSpace(want)
	if want == "" || want == "*" {
		return true
	}
	if strings.HasPrefix(want, "^") {
		prefix := strings.TrimPrefix(want, "^")
		parts := strings.Split(prefix, ".")
		if len(parts) == 0 {
			return true
		}
		return strings.HasPrefix(have, parts[0])
	}
	return want == have
}

// List returns built-in recipes and custom versions in state.
func (c *Catalog) List(ctx context.Context, builtinOnly, customOnly bool) ([]ListedRecipe, error) {
	var out []ListedRecipe
	if !customOnly {
		names, err := ListBuiltinNames()
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			r, err := LoadBuiltin(n)
			if err != nil {
				return nil, err
			}
			out = append(out, ListedRecipe{
				Name: r.Metadata.Name, Version: r.Metadata.Version,
				Description: r.Metadata.Description, Source: SourceBuiltin,
			})
		}
	}
	if !builtinOnly {
		items, err := c.s.List(ctx, state.Key("recipe/"))
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			parts := strings.Split(strings.TrimPrefix(string(it.Key), "recipe/"), "/")
			if len(parts) != 2 {
				continue
			}
			var r Recipe
			if err := json.Unmarshal(it.Value, &r); err != nil {
				continue
			}
			out = append(out, ListedRecipe{
				Name: r.Metadata.Name, Version: r.Metadata.Version,
				Description: r.Metadata.Description, Source: SourceCustom,
			})
		}
	}
	return out, nil
}

// Import validates and stores an immutable recipe version.
func (c *Catalog) Import(ctx context.Context, data []byte, update bool) (Recipe, error) {
	r, err := LoadRecipe(data)
	if err != nil {
		return Recipe{}, err
	}
	if err := ValidateRecipe(r); err != nil {
		return Recipe{}, errs.E(errs.ErrUserInput, "%v", err)
	}
	if IsBuiltinName(r.Metadata.Name) {
		return Recipe{}, errs.E(errs.ErrUserInput, "cannot import over built-in recipe %q", r.Metadata.Name)
	}
	key := state.RecipeKey(r.Metadata.Name, r.Metadata.Version)
	_, err = c.s.Get(ctx, key)
	exists := err == nil
	if err != nil && !state.IsNotFound(err) {
		return Recipe{}, err
	}
	if exists && !update {
		return Recipe{}, errs.E(errs.ErrUserInput, "recipe %s@%s already exists (use --update to replace)",
			r.Metadata.Name, r.Metadata.Version)
	}
	_, err = state.PutJSON(ctx, c.s, key, r, 0)
	return r, err
}

// Export returns recipe YAML for a name@version (latest builtin when version empty).
func (c *Catalog) Export(ctx context.Context, name, version string) ([]byte, error) {
	r, _, err := c.ResolveVersion(ctx, name, version)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(r)
}

// Delete removes a custom recipe version.
func (c *Catalog) Delete(ctx context.Context, name, version string) error {
	if IsBuiltinName(name) {
		return errs.E(errs.ErrUserInput, "cannot delete built-in recipe %q", name)
	}
	if version == "" {
		return errs.E(errs.ErrUserInput, "recipe version is required for delete")
	}
	return c.s.Delete(ctx, state.RecipeKey(name, version), 0)
}

// ParseNameVersion splits name@version references.
func ParseNameVersion(ref string) (name, version string) {
	return ParseIncludeRef(ref)
}
