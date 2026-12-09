// SPDX-License-Identifier: GPL-3.0-only

package source

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/profile"
	"github.com/mminichino/nimbus/internal/recipe"
)

// ValidateDir validates a source repository directory layout, metadata/directory matching,
// and optionally enforces version immutability against baseGitRef.
func ValidateDir(dir string, baseGitRef string) error {
	var errs []string

	for _, kind := range []ItemKind{KindItemRecipe, KindItemAction, KindItemProfile} {
		kDir := filepath.Join(dir, string(kind))
		names, err := os.ReadDir(kDir)
		if err != nil {
			continue
		}
		for _, ne := range names {
			if !ne.IsDir() {
				continue
			}
			vers, err := os.ReadDir(filepath.Join(kDir, ne.Name()))
			if err != nil {
				continue
			}
			for _, ve := range vers {
				if !ve.IsDir() {
					continue
				}
				if _, err := ParseSemver(ve.Name()); err != nil {
					errs = append(errs, fmt.Sprintf("%s/%s/%s: directory name is not valid semver", kind, ne.Name(), ve.Name()))
					continue
				}
				fp := filepath.Join(kDir, ne.Name(), ve.Name(), ItemFileName(kind))
				data, err := os.ReadFile(fp)
				if err != nil {
					errs = append(errs, fmt.Sprintf("%s/%s/%s: missing %s", kind, ne.Name(), ve.Name(), ItemFileName(kind)))
					continue
				}
				if err := validateItemFile(kind, ne.Name(), ve.Name(), data); err != nil {
					errs = append(errs, fmt.Sprintf("%s/%s/%s: %v", kind, ne.Name(), ve.Name(), err))
				}
			}
		}
	}

	if baseGitRef != "" {
		if err := checkImmutability(dir, baseGitRef); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("source validation failed:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return nil
}

func validateItemFile(kind ItemKind, dirName, dirVer string, data []byte) error {
	if err := recipe.LintFlowCollections(data); err != nil {
		return err
	}
	var metaDoc struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name    string `yaml:"name"`
			Version string `yaml:"version"`
		} `yaml:"metadata"`
	}
	if err := yaml.Unmarshal(data, &metaDoc); err != nil {
		return fmt.Errorf("parse yaml: %w", err)
	}
	if metaDoc.Metadata.Name != dirName {
		return fmt.Errorf("metadata.name %q does not match directory %q", metaDoc.Metadata.Name, dirName)
	}
	if metaDoc.Metadata.Version != dirVer {
		return fmt.Errorf("metadata.version %q does not match directory %q", metaDoc.Metadata.Version, dirVer)
	}
	switch kind {
	case KindItemRecipe:
		r, err := recipe.LoadRecipe(data)
		if err != nil {
			return err
		}
		return recipe.ValidateRecipe(r)
	case KindItemProfile:
		p, err := profile.LoadProfile(data)
		if err != nil {
			return err
		}
		return profile.ValidateProfile(p)
	case KindItemAction:
		if metaDoc.APIVersion != APIVersion || metaDoc.Kind != recipe.KindDeployAction {
			return fmt.Errorf("action must have apiVersion %s and kind %s", APIVersion, recipe.KindDeployAction)
		}
	}
	return nil
}

// checkImmutability verifies that no version directory that existed at baseGitRef has changed.
func checkImmutability(dir, baseGitRef string) error {
	// List files existing at baseGitRef.
	baseOut, err := exec.Command("git", "-C", dir, "ls-tree", "-r", "--name-only", baseGitRef).Output() //nolint:gosec // local git validation
	if err != nil {
		return fmt.Errorf("immutability check: git ls-tree %s: %w", baseGitRef, err)
	}
	baseVersions := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(baseOut)), "\n") {
		if vd := versionDirOf(line); vd != "" {
			baseVersions[vd] = true
		}
	}

	// Check changed files vs baseGitRef (including working tree changes).
	diffOut, err := exec.Command("git", "-C", dir, "diff", "--name-only", baseGitRef).Output() //nolint:gosec // local git validation
	if err != nil {
		return fmt.Errorf("immutability check: git diff %s: %w", baseGitRef, err)
	}
	var violated []string
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(diffOut)), "\n") {
		vd := versionDirOf(line)
		if vd != "" && baseVersions[vd] && !seen[vd] {
			seen[vd] = true
			violated = append(violated, vd)
		}
	}
	if len(violated) > 0 {
		return fmt.Errorf("immutable published version(s) modified since %s: %s", baseGitRef, strings.Join(violated, ", "))
	}
	return nil
}

func versionDirOf(relPath string) string {
	parts := strings.Split(filepath.ToSlash(strings.TrimSpace(relPath)), "/")
	if len(parts) < 4 {
		return ""
	}
	switch ItemKind(parts[0]) {
	case KindItemRecipe, KindItemAction, KindItemProfile:
		return strings.Join(parts[:3], "/")
	default:
		return ""
	}
}
