// SPDX-License-Identifier: GPL-3.0-only

package recipe

import "encoding/json"

const (
	APIVersion = "nimbus.dev/v1alpha1"
	KindRecipe = "Recipe"
)

// Bundle is the artifact sent by node init (P7).
type Bundle struct {
	RunID   string                 `json:"runID" yaml:"runID"`
	Vars    map[string]any         `json:"vars,omitempty" yaml:"vars,omitempty"`
	Node    NodeContext            `json:"node" yaml:"node"`
	Recipes []Recipe               `json:"recipes" yaml:"recipes"`
	Files   []BundleFile           `json:"files,omitempty" yaml:"files,omitempty"`
}

// BundleFile describes an uploaded artifact referenced by resources.
type BundleFile struct {
	Name     string `json:"name" yaml:"name"`
	Path     string `json:"path" yaml:"path"`
	SHA256   string `json:"sha256,omitempty" yaml:"sha256,omitempty"`
}

// NodeContext is cluster/node metadata from the operator.
type NodeContext struct {
	SetName    string            `json:"setName,omitempty" yaml:"setName,omitempty"`
	Group      string            `json:"group,omitempty" yaml:"group,omitempty"`
	Name       string            `json:"name,omitempty" yaml:"name,omitempty"`
	PrivateIP  string            `json:"privateIP,omitempty" yaml:"privateIP,omitempty"`
	PublicIP   string            `json:"publicIP,omitempty" yaml:"publicIP,omitempty"`
	Zone       string            `json:"zone,omitempty" yaml:"zone,omitempty"`
	Disks      map[string]string `json:"disks,omitempty" yaml:"disks,omitempty"` // logical → cloud id
}

// Recipe is a versioned declarative resource list.
type Recipe struct {
	APIVersion string         `json:"apiVersion" yaml:"apiVersion"`
	Kind       string         `json:"kind" yaml:"kind"`
	Metadata   RecipeMeta     `json:"metadata" yaml:"metadata"`
	Spec       RecipeSpec     `json:"spec" yaml:"spec"`
}

// RecipeMeta names and versions a recipe.
type RecipeMeta struct {
	Name        string `json:"name" yaml:"name"`
	Version     string `json:"version" yaml:"version"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// RecipeSpec holds includes, vars, and resources.
type RecipeSpec struct {
	Include   []string       `json:"include,omitempty" yaml:"include,omitempty"`
	Vars      map[string]any `json:"vars,omitempty" yaml:"vars,omitempty"`
	Resources []ResourceSpec `json:"resources" yaml:"resources"`
}

// ResourceSpec is one declarative step in a recipe.
type ResourceSpec struct {
	ID         string         `json:"id" yaml:"id"`
	Type       string         `json:"type" yaml:"type"`
	When       string         `json:"when,omitempty" yaml:"when,omitempty"`
	Requires   []string       `json:"requires,omitempty" yaml:"requires,omitempty"`
	OnFailure  string         `json:"onFailure,omitempty" yaml:"onFailure,omitempty"` // stop|continue
	Notify     []string       `json:"notify,omitempty" yaml:"notify,omitempty"`
	With       map[string]any `json:"with" yaml:"with"`
	RecipeName string         `json:"-" yaml:"-"` // set when flattened
}

// Ref identifies a resource dependency.
type Ref struct {
	Recipe string
	ID     string
}

func (r Ref) String() string {
	if r.Recipe == "" {
		return r.ID
	}
	return r.Recipe + "/" + r.ID
}

// WithMap returns the with block as JSON-friendly map (for unmarshaling into typed configs).
func (rs ResourceSpec) WithMap() map[string]any {
	if rs.With == nil {
		return map[string]any{}
	}
	return rs.With
}

// DecodeWith unmarshals the with block into dest.
func (rs ResourceSpec) DecodeWith(dest any) error {
	b, err := json.Marshal(rs.WithMap())
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dest)
}