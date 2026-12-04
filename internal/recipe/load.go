// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// LoadRecipe reads a single recipe from YAML or JSON bytes.
func LoadRecipe(data []byte) (Recipe, error) {
	var r Recipe
	if err := decodeRecipe(data, &r); err != nil {
		return Recipe{}, err
	}
	return r, nil
}

// LoadRecipeFile reads a recipe from a file path.
func LoadRecipeFile(path string) (Recipe, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Recipe{}, err
	}
	return LoadRecipe(data)
}

// LoadBundle reads a bundle JSON/YAML file.
func LoadBundle(path string) (Bundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Bundle{}, err
	}
	var b Bundle
	if err := decodeBundle(data, &b); err != nil {
		return Bundle{}, err
	}
	return b, nil
}

func decodeRecipe(data []byte, r *Recipe) error {
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 {
		return fmt.Errorf("empty recipe")
	}
	if trim[0] == '{' {
		return json.Unmarshal(trim, r)
	}
	return yaml.Unmarshal(trim, r)
}

func decodeBundle(data []byte, b *Bundle) error {
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 {
		return fmt.Errorf("empty bundle")
	}
	if trim[0] == '{' {
		return json.Unmarshal(trim, b)
	}
	return yaml.Unmarshal(trim, b)
}

// LoadBundleReader decodes a bundle from an io.Reader.
func LoadBundleReader(r io.Reader) (Bundle, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Bundle{}, err
	}
	var b Bundle
	if err := decodeBundle(data, &b); err != nil {
		return Bundle{}, err
	}
	return b, nil
}

// ParseIncludeRef splits name@version include strings.
func ParseIncludeRef(ref string) (name, version string) {
	parts := strings.SplitN(ref, "@", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return ref, ""
}

// RecipeDir returns the directory containing recipe files (for uploads).
func RecipeDir(bundlePath string) string {
	return filepath.Dir(bundlePath)
}
