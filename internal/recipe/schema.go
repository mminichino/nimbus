// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"encoding/json"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	APIVersion         = "nimbus.dev/v1alpha1"
	APIVersionV1Alpha1 = "nimbus.dev/v1alpha1"
	APIVersionV1Alpha2 = "nimbus.dev/v1alpha2"
	KindRecipe         = "Recipe"
	KindNodeRecipe     = "NodeRecipe"
	KindDeployAction   = "DeployAction"
)

// Bundle is the artifact sent by node init or deploy action step execution.
type Bundle struct {
	RunID       string                  `json:"runID" yaml:"runID"`
	Vars        map[string]any          `json:"vars,omitempty" yaml:"vars,omitempty"`
	Params      map[string]any          `json:"params,omitempty" yaml:"params,omitempty"`
	Node        NodeContext             `json:"node" yaml:"node"`
	Nodes       []NodeContext           `json:"nodes,omitempty" yaml:"nodes,omitempty"`
	Groups      map[string]GroupContext `json:"groups,omitempty" yaml:"groups,omitempty"`
	Targets     []NodeContext           `json:"targets,omitempty" yaml:"targets,omitempty"`
	Primary     *NodeContext            `json:"primary,omitempty" yaml:"primary,omitempty"`
	Others      []NodeContext           `json:"others,omitempty" yaml:"others,omitempty"`
	Removed     []NodeContext           `json:"removed,omitempty" yaml:"removed,omitempty"`
	Set         SetContext              `json:"set,omitempty" yaml:"set,omitempty"`
	Steps       map[string]StepOutput   `json:"steps,omitempty" yaml:"steps,omitempty"`
	Run         RunContext              `json:"run,omitempty" yaml:"run,omitempty"`
	Recipes     []Recipe                `json:"recipes" yaml:"recipes"`
	Files       []BundleFile            `json:"files,omitempty" yaml:"files,omitempty"`
	SecretNames []string                `json:"secretNames,omitempty" yaml:"secretNames,omitempty"`
	OnceMarkers map[string]OnceMarker   `json:"onceMarkers,omitempty" yaml:"onceMarkers,omitempty"`
	IsAction    bool                    `json:"isAction,omitempty" yaml:"isAction,omitempty"`
}

// BundleFile describes an uploaded artifact referenced by resources.
type BundleFile struct {
	Name    string `json:"name" yaml:"name"`
	Path    string `json:"path" yaml:"path"`
	SHA256  string `json:"sha256,omitempty" yaml:"sha256,omitempty"`
	Content []byte `json:"content,omitempty" yaml:"content,omitempty"`
}

// NodeShape captures resolved CPU and memory for a node.
type NodeShape struct {
	CPU       int `json:"cpu,omitempty" yaml:"cpu,omitempty"`
	MemoryGiB int `json:"memoryGiB,omitempty" yaml:"memoryGiB,omitempty"`
}

// NodeContext is cluster/node metadata from the operator.
type NodeContext struct {
	SetName     string            `json:"setName,omitempty" yaml:"setName,omitempty"`
	Group       string            `json:"group,omitempty" yaml:"group,omitempty"`
	Name        string            `json:"name,omitempty" yaml:"name,omitempty"`
	Index       int               `json:"index" yaml:"index"`
	GlobalIndex int               `json:"globalIndex" yaml:"globalIndex"`
	InstanceID  string            `json:"instanceID,omitempty" yaml:"instanceID,omitempty"`
	PrivateIP   string            `json:"privateIP,omitempty" yaml:"privateIP,omitempty"`
	PublicIP    string            `json:"publicIP,omitempty" yaml:"publicIP,omitempty"`
	Zone        string            `json:"zone,omitempty" yaml:"zone,omitempty"`
	Shape       NodeShape         `json:"shape,omitempty" yaml:"shape,omitempty"`
	Vars        map[string]any    `json:"vars,omitempty" yaml:"vars,omitempty"`
	Disks       map[string]string `json:"disks,omitempty" yaml:"disks,omitempty"` // logical -> cloud id
	Facts       map[string]any    `json:"facts,omitempty" yaml:"facts,omitempty"`
	Primary     bool              `json:"primary,omitempty" yaml:"primary,omitempty"`
}

// GroupContext exposes per-group metadata and nodes in template context.
type GroupContext struct {
	Name    string         `json:"name" yaml:"name"`
	Count   int            `json:"count" yaml:"count"`
	Profile string         `json:"profile,omitempty" yaml:"profile,omitempty"`
	Vars    map[string]any `json:"vars,omitempty" yaml:"vars,omitempty"`
	Nodes   []NodeContext  `json:"nodes,omitempty" yaml:"nodes,omitempty"`
	First   *NodeContext   `json:"first,omitempty" yaml:"first,omitempty"`
}

// SetContext exposes resource set metadata in template context.
type SetContext struct {
	Name   string            `json:"name,omitempty" yaml:"name,omitempty"`
	ID     string            `json:"id,omitempty" yaml:"id,omitempty"`
	Cloud  string            `json:"cloud,omitempty" yaml:"cloud,omitempty"`
	Region string            `json:"region,omitempty" yaml:"region,omitempty"`
	CIDR   string            `json:"cidr,omitempty" yaml:"cidr,omitempty"`
	Tags   map[string]string `json:"tags,omitempty" yaml:"tags,omitempty"`
	Vars   map[string]any    `json:"vars,omitempty" yaml:"vars,omitempty"`
}

// ResourceResult is the registered output of a resource.
type ResourceResult struct {
	RC        int    `json:"rc" yaml:"rc"`
	Stdout    string `json:"stdout,omitempty" yaml:"stdout,omitempty"`
	Stderr    string `json:"stderr,omitempty" yaml:"stderr,omitempty"`
	Changed   bool   `json:"changed" yaml:"changed"`
	Sensitive bool   `json:"sensitive,omitempty" yaml:"sensitive,omitempty"`
}

// StepNodeOutput captures registered outputs from one node in an earlier step.
type StepNodeOutput struct {
	Node    NodeContext               `json:"node" yaml:"node"`
	Results map[string]ResourceResult `json:"results,omitempty" yaml:"results,omitempty"`
}

// StepOutput holds outputs from all nodes that ran an earlier step.
type StepOutput struct {
	Nodes []StepNodeOutput `json:"nodes,omitempty" yaml:"nodes,omitempty"`
}

// RunContext identifies the current execution.
type RunContext struct {
	ID     string `json:"id,omitempty" yaml:"id,omitempty"`
	Kind   string `json:"kind,omitempty" yaml:"kind,omitempty"`
	Recipe string `json:"recipe,omitempty" yaml:"recipe,omitempty"`
	Action string `json:"action,omitempty" yaml:"action,omitempty"`
	Step   string `json:"step,omitempty" yaml:"step,omitempty"`
}

// OnceMarker records a completed once resource and its registered output.
type OnceMarker struct {
	Key       string          `json:"key" yaml:"key"`
	InputHash string          `json:"inputHash,omitempty" yaml:"inputHash,omitempty"`
	Result    *ResourceResult `json:"result,omitempty" yaml:"result,omitempty"`
}

// ParamSpec declares a typed input parameter for a recipe or action.
type ParamSpec struct {
	Type        string `json:"type" yaml:"type"` // string|int|bool|list|map
	Default     any    `json:"default,omitempty" yaml:"default,omitempty"`
	Required    bool   `json:"required,omitempty" yaml:"required,omitempty"`
	Pattern     string `json:"pattern,omitempty" yaml:"pattern,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// SecretGenerateSpec configures auto-generation for an unbound secret.
type SecretGenerateSpec struct {
	Length  int    `json:"length,omitempty" yaml:"length,omitempty"`
	Charset string `json:"charset,omitempty" yaml:"charset,omitempty"` // alnum|hex|ascii
}

// SecretDecl declares a secret input for a recipe or action.
type SecretDecl struct {
	Required    bool                `json:"required,omitempty" yaml:"required,omitempty"`
	Description string              `json:"description,omitempty" yaml:"description,omitempty"`
	Generate    *SecretGenerateSpec `json:"generate,omitempty" yaml:"generate,omitempty"`
}

// OnceMode represents once: true | inputs (or empty/false).
type OnceMode string

const (
	OnceNone   OnceMode = ""
	OnceTrue   OnceMode = "true"
	OnceInputs OnceMode = "inputs"
)

// UnmarshalYAML accepts bool (true/false) or string ("true"/"inputs").
func (o *OnceMode) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.ScalarNode {
		return fmt.Errorf("once must be boolean or string (true|inputs)")
	}
	v := strings.ToLower(strings.TrimSpace(value.Value))
	switch v {
	case "", "false":
		*o = OnceNone
	case "true":
		*o = OnceTrue
	case "inputs":
		*o = OnceInputs
	default:
		return fmt.Errorf("invalid once value %q (want true or inputs)", value.Value)
	}
	return nil
}

// UnmarshalJSON accepts JSON bool or string.
func (o *OnceMode) UnmarshalJSON(data []byte) error {
	trim := strings.TrimSpace(string(data))
	switch trim {
	case "null", "false", `""`, `"false"`:
		*o = OnceNone
	case "true", `"true"`:
		*o = OnceTrue
	case `"inputs"`:
		*o = OnceInputs
	default:
		return fmt.Errorf("invalid once value %s (want true or inputs)", trim)
	}
	return nil
}

// Recipe is a versioned declarative resource list (NodeRecipe or v1alpha1 Recipe).
type Recipe struct {
	APIVersion string     `json:"apiVersion" yaml:"apiVersion"`
	Kind       string     `json:"kind" yaml:"kind"`
	Metadata   RecipeMeta `json:"metadata" yaml:"metadata"`
	Spec       RecipeSpec `json:"spec" yaml:"spec"`
}

// IsV1Alpha2 reports whether the recipe uses the v1alpha2 schema.
func (r Recipe) IsV1Alpha2() bool {
	return r.APIVersion == APIVersionV1Alpha2
}

// RecipeMeta names and versions a recipe.
type RecipeMeta struct {
	Name        string `json:"name" yaml:"name"`
	Version     string `json:"version" yaml:"version"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Deprecated  string `json:"deprecated,omitempty" yaml:"deprecated,omitempty"`
}

// RecipeSpec holds includes, typed params, secrets, env, pathPrepend, vars, and resources.
type RecipeSpec struct {
	Include     []string              `json:"include,omitempty" yaml:"include,omitempty"`
	Params      map[string]ParamSpec  `json:"params,omitempty" yaml:"params,omitempty"`
	Secrets     map[string]SecretDecl `json:"secrets,omitempty" yaml:"secrets,omitempty"`
	Env         map[string]string     `json:"env,omitempty" yaml:"env,omitempty"`
	PathPrepend []string              `json:"pathPrepend,omitempty" yaml:"pathPrepend,omitempty"`
	Vars        map[string]any        `json:"vars,omitempty" yaml:"vars,omitempty"`
	Resources   []ResourceSpec        `json:"resources" yaml:"resources"`
}

// ResourceSpec is one declarative step in a recipe or action step.
type ResourceSpec struct {
	ID         string         `json:"id" yaml:"id"`
	Type       string         `json:"type" yaml:"type"`
	When       string         `json:"when,omitempty" yaml:"when,omitempty"`
	Requires   []string       `json:"requires,omitempty" yaml:"requires,omitempty"`
	Loop       any            `json:"loop,omitempty" yaml:"loop,omitempty"`
	LoopKey    string         `json:"loopKey,omitempty" yaml:"loopKey,omitempty"`
	Register   string         `json:"register,omitempty" yaml:"register,omitempty"`
	Once       OnceMode       `json:"once,omitempty" yaml:"once,omitempty"`
	Handler    bool           `json:"handler,omitempty" yaml:"handler,omitempty"`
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
