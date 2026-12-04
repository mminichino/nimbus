// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"fmt"
	"strings"
)

// ValidateRecipe checks structural constraints on a recipe.
func ValidateRecipe(r Recipe) error {
	if r.APIVersion != APIVersion {
		return fmt.Errorf("unsupported apiVersion %q (want %s)", r.APIVersion, APIVersion)
	}
	if r.Kind != KindRecipe {
		return fmt.Errorf("unsupported kind %q (want %s)", r.Kind, KindRecipe)
	}
	if strings.TrimSpace(r.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if strings.TrimSpace(r.Metadata.Version) == "" {
		return fmt.Errorf("metadata.version is required")
	}
	ids := map[string]struct{}{}
	for i, res := range r.Spec.Resources {
		if strings.TrimSpace(res.ID) == "" {
			return fmt.Errorf("resource[%d]: id is required", i)
		}
		if strings.TrimSpace(res.Type) == "" {
			return fmt.Errorf("resource %q: type is required", res.ID)
		}
		if res.With == nil {
			return fmt.Errorf("resource %q: with is required", res.ID)
		}
		if _, dup := ids[res.ID]; dup {
			return fmt.Errorf("duplicate resource id %q", res.ID)
		}
		ids[res.ID] = struct{}{}
		for _, req := range res.Requires {
			if strings.TrimSpace(req) == "" {
				return fmt.Errorf("resource %q: empty requires entry", res.ID)
			}
		}
	}
	return nil
}

// ValidateBundle checks a bundle and nested recipes.
func ValidateBundle(b Bundle) error {
	if strings.TrimSpace(b.RunID) == "" {
		return fmt.Errorf("bundle runID is required")
	}
	if len(b.Recipes) == 0 {
		return fmt.Errorf("bundle must include at least one recipe")
	}
	for _, r := range b.Recipes {
		if err := ValidateRecipe(r); err != nil {
			return fmt.Errorf("recipe %q: %w", r.Metadata.Name, err)
		}
	}
	return nil
}
