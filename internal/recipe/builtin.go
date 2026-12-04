// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"fmt"
	"io/fs"
	"strings"

	"github.com/mminichino/nimbus/recipes"
)

// LoadBuiltin returns an embedded recipe by name (without extension).
func LoadBuiltin(name string) (Recipe, error) {
	name = strings.TrimSuffix(name, ".yaml")
	name = strings.TrimSuffix(name, ".yml")
	path := name + ".yaml"
	data, err := recipes.FS.ReadFile(path)
	if err != nil {
		return Recipe{}, fmt.Errorf("builtin recipe %q: %w", name, err)
	}
	r, err := LoadRecipe(data)
	if err != nil {
		return Recipe{}, err
	}
	return r, nil
}

// ListBuiltinNames returns embedded recipe basenames.
func ListBuiltinNames() ([]string, error) {
	var names []string
	err := fs.WalkDir(recipes.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".yaml") {
			return nil
		}
		base := strings.TrimSuffix(path, ".yaml")
		names = append(names, base)
		return nil
	})
	return names, err
}
