// SPDX-License-Identifier: GPL-3.0-only

package profile

import (
	"encoding/json"
	"fmt"

	"go.yaml.in/yaml/v3"
)

const (
	APIVersion         = "nimbus.dev/v1alpha1"
	APIVersionV1Alpha1 = "nimbus.dev/v1alpha1"
	APIVersionV1Alpha2 = "nimbus.dev/v1alpha2"
	KindProfile        = "Profile"
)

// Profile is a declarative ordered list of recipes plus variables.
type Profile struct {
	APIVersion string      `json:"apiVersion" yaml:"apiVersion"`
	Kind       string      `json:"kind" yaml:"kind"`
	Metadata   ProfileMeta `json:"metadata" yaml:"metadata"`
	Spec       ProfileSpec `json:"spec" yaml:"spec"`
}

// ProfileMeta names, versions, and describes a profile.
type ProfileMeta struct {
	Name        string `json:"name" yaml:"name"`
	Version     string `json:"version,omitempty" yaml:"version,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Deprecated  string `json:"deprecated,omitempty" yaml:"deprecated,omitempty"`
}

// ProfileSpec holds recipe references and profile-wide vars.
type ProfileSpec struct {
	Recipes []RecipeEntry  `json:"recipes" yaml:"recipes"`
	Vars    map[string]any `json:"vars,omitempty" yaml:"vars,omitempty"`
}

// RecipeEntry references one recipe with optional version, vars, and params.
type RecipeEntry struct {
	Name    string         `json:"name" yaml:"name"`
	Version string         `json:"version,omitempty" yaml:"version,omitempty"`
	Vars    map[string]any `json:"vars,omitempty" yaml:"vars,omitempty"`
	Params  map[string]any `json:"params,omitempty" yaml:"params,omitempty"`
}

// EffectiveParams returns params merged over vars (params take precedence).
func (e RecipeEntry) EffectiveParams() map[string]any {
	if len(e.Vars) == 0 && len(e.Params) == 0 {
		return nil
	}
	out := make(map[string]any, len(e.Vars)+len(e.Params))
	for k, v := range e.Vars {
		out[k] = v
	}
	for k, v := range e.Params {
		out[k] = v
	}
	return out
}

// UnmarshalYAML accepts a plain string ("base@^0.1") or a mapping.
func (e *RecipeEntry) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		name, ver := parseRecipeRef(value.Value)
		e.Name = name
		e.Version = ver
		return nil
	}
	type plain RecipeEntry
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	if p.Version == "" {
		name, ver := parseRecipeRef(p.Name)
		p.Name = name
		p.Version = ver
	}
	*e = RecipeEntry(p)
	return nil
}

// UnmarshalJSON accepts a plain string or object.
func (e *RecipeEntry) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		name, ver := parseRecipeRef(s)
		e.Name = name
		e.Version = ver
		return nil
	}
	type plain RecipeEntry
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if p.Version == "" {
		name, ver := parseRecipeRef(p.Name)
		p.Name = name
		p.Version = ver
	}
	*e = RecipeEntry(p)
	return nil
}

func parseRecipeRef(ref string) (name, version string) {
	for i := 0; i < len(ref); i++ {
		if ref[i] == '@' {
			return ref[:i], ref[i+1:]
		}
	}
	return ref, ""
}

// LoadProfile decodes profile YAML or JSON.
func LoadProfile(data []byte) (Profile, error) {
	trim := trimSpace(data)
	if len(trim) == 0 {
		return Profile{}, fmt.Errorf("empty profile")
	}
	var p Profile
	if trim[0] == '{' {
		if err := json.Unmarshal(trim, &p); err != nil {
			return Profile{}, err
		}
	} else if err := yaml.Unmarshal(trim, &p); err != nil {
		return Profile{}, err
	}
	return p, nil
}

func trimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\n' || b[0] == '\t') {
		b = b[1:]
	}
	return b
}
