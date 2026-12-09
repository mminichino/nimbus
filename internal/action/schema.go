// SPDX-License-Identifier: GPL-3.0-only

package action

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/agent"
	"github.com/mminichino/nimbus/internal/recipe"
)

const (
	APIVersion = recipe.APIVersionV1Alpha2
	Kind       = recipe.KindDeployAction
)

// DeployAction defines an ordered post-deploy and pre-remove orchestration on a ResourceSet.
type DeployAction struct {
	APIVersion string            `json:"apiVersion" yaml:"apiVersion"`
	Kind       string            `json:"kind" yaml:"kind"`
	Metadata   recipe.RecipeMeta `json:"metadata" yaml:"metadata"`
	Spec       DeployActionSpec  `json:"spec" yaml:"spec"`
}

// DeployActionSpec is the spec body of a DeployAction.
type DeployActionSpec struct {
	Requires    []string                     `json:"requires,omitempty" yaml:"requires,omitempty"`
	Params      map[string]recipe.ParamSpec  `json:"params,omitempty" yaml:"params,omitempty"`
	Secrets     map[string]recipe.SecretDecl `json:"secrets,omitempty" yaml:"secrets,omitempty"`
	Env         map[string]string            `json:"env,omitempty" yaml:"env,omitempty"`
	PathPrepend []string                     `json:"pathPrepend,omitempty" yaml:"pathPrepend,omitempty"`
	Facts       string                       `json:"facts,omitempty" yaml:"facts,omitempty"` // stored (default) | refresh
	Primary     *TargetSelector              `json:"primary,omitempty" yaml:"primary,omitempty"`
	Steps       []StepSpec                   `json:"steps" yaml:"steps"`
	OnRemove    *RemoveSpec                  `json:"onRemove,omitempty" yaml:"onRemove,omitempty"`
}

// RemoveSpec defines steps executed before nodes are removed from a set.
type RemoveSpec struct {
	Steps []StepSpec `json:"steps" yaml:"steps"`
}

// StepSpec is one ordered step in a DeployAction.
type StepSpec struct {
	ID        string                `json:"id" yaml:"id"`
	On        TargetSelector        `json:"on,omitempty" yaml:"on,omitempty"`
	Required  bool                  `json:"required,omitempty" yaml:"required,omitempty"`
	Resources []recipe.ResourceSpec `json:"resources" yaml:"resources"`
}

// TargetSelector selects nodes for a step or primary override.
// Accepts short form ("primary", "all", "others", "group:<name>", "node:<name>")
// or long form ({groups, nodes, where, select}).
type TargetSelector struct {
	Short  string   `json:"short,omitempty" yaml:"short,omitempty"`
	Groups []string `json:"groups,omitempty" yaml:"groups,omitempty"`
	Nodes  []string `json:"nodes,omitempty" yaml:"nodes,omitempty"`
	Where  string   `json:"where,omitempty" yaml:"where,omitempty"`
	Select string   `json:"select,omitempty" yaml:"select,omitempty"` // all|first|last|primary|others|index:N
}

// IsEmpty reports whether no selector fields were provided.
func (t TargetSelector) IsEmpty() bool {
	return t.Short == "" && len(t.Groups) == 0 && len(t.Nodes) == 0 && t.Where == "" && t.Select == ""
}

// UnmarshalYAML accepts a scalar string (short form) or a mapping (long form).
func (t *TargetSelector) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		t.Short = strings.TrimSpace(value.Value)
		return nil
	}
	type plain TargetSelector
	var p plain
	if err := value.Decode(&p); err != nil {
		return err
	}
	*t = TargetSelector(p)
	return nil
}

// UnmarshalJSON accepts a JSON string or object.
func (t *TargetSelector) UnmarshalJSON(data []byte) error {
	trim := bytes.TrimSpace(data)
	if len(trim) > 0 && trim[0] == '"' {
		var s string
		if err := json.Unmarshal(trim, &s); err != nil {
			return err
		}
		t.Short = strings.TrimSpace(s)
		return nil
	}
	type plain TargetSelector
	var p plain
	if err := json.Unmarshal(trim, &p); err != nil {
		return err
	}
	*t = TargetSelector(p)
	return nil
}

// ActionRecord is persisted at action/<set>/<name> in the state store.
type ActionRecord struct {
	Set         string                       `json:"set" yaml:"set"`
	Name        string                       `json:"name" yaml:"name"`
	Version     string                       `json:"version,omitempty" yaml:"version,omitempty"`
	SourceSHA   string                       `json:"sourceSHA,omitempty" yaml:"sourceSHA,omitempty"`
	Status      string                       `json:"status" yaml:"status"` // ok|blocked|failed|skipped
	Message     string                       `json:"message,omitempty" yaml:"message,omitempty"`
	InputHash   string                       `json:"inputHash,omitempty" yaml:"inputHash,omitempty"`
	Primary     string                       `json:"primary,omitempty" yaml:"primary,omitempty"`
	BlockedBy   []string                     `json:"blockedBy,omitempty" yaml:"blockedBy,omitempty"`
	StepReports map[string][]StepNodeReport  `json:"stepReports,omitempty" yaml:"stepReports,omitempty"`
	Steps       map[string]recipe.StepOutput `json:"steps,omitempty" yaml:"steps,omitempty"`
	OnceMarkers map[string]recipe.OnceMarker `json:"onceMarkers,omitempty" yaml:"onceMarkers,omitempty"`
	UpdatedAt   time.Time                    `json:"updatedAt" yaml:"updatedAt"`
}

// StepNodeReport records one node's run report within a step.
type StepNodeReport struct {
	Node    string           `json:"node" yaml:"node"`
	Skipped bool             `json:"skipped,omitempty" yaml:"skipped,omitempty"`
	Reason  string           `json:"reason,omitempty" yaml:"reason,omitempty"`
	Report  *agent.RunReport `json:"report,omitempty" yaml:"report,omitempty"`
}

// LoadAction decodes a DeployAction from YAML or JSON.
func LoadAction(data []byte) (DeployAction, error) {
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 {
		return DeployAction{}, fmt.Errorf("empty action")
	}
	var a DeployAction
	if trim[0] == '{' {
		if err := json.Unmarshal(trim, &a); err != nil {
			return DeployAction{}, err
		}
	} else {
		if err := yaml.Unmarshal(trim, &a); err != nil {
			return DeployAction{}, err
		}
	}
	return a, nil
}

// ValidateAction checks structural constraints, templates, and selectors on a DeployAction.
func ValidateAction(a DeployAction) error {
	if a.APIVersion != APIVersion {
		return fmt.Errorf("unsupported apiVersion %q (want %s)", a.APIVersion, APIVersion)
	}
	if a.Kind != Kind {
		return fmt.Errorf("unsupported kind %q (want %s)", a.Kind, Kind)
	}
	if strings.TrimSpace(a.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if strings.TrimSpace(a.Metadata.Version) == "" {
		return fmt.Errorf("metadata.version is required")
	}
	if a.Spec.Facts != "" && a.Spec.Facts != "stored" && a.Spec.Facts != "refresh" {
		return fmt.Errorf("spec.facts must be stored or refresh, got %q", a.Spec.Facts)
	}
	if err := recipe.ValidateParamSpecs(a.Spec.Params); err != nil {
		return err
	}
	if err := recipe.ValidatePathPrepend(a.Spec.PathPrepend); err != nil {
		return err
	}
	if a.Spec.Primary != nil && a.Spec.Primary.Where != "" {
		if err := recipe.ParseExprCheck(a.Spec.Primary.Where); err != nil {
			return fmt.Errorf("spec.primary.where: %w", err)
		}
	}
	if len(a.Spec.Steps) == 0 {
		return fmt.Errorf("spec.steps must have at least one step")
	}
	if err := validateSteps(a.Metadata.Name, a.Spec.Steps); err != nil {
		return err
	}
	if a.Spec.OnRemove != nil && len(a.Spec.OnRemove.Steps) > 0 {
		if err := validateSteps(a.Metadata.Name+"/onRemove", a.Spec.OnRemove.Steps); err != nil {
			return err
		}
	}
	return nil
}

func validateSteps(owner string, steps []StepSpec) error {
	seen := map[string]bool{}
	for i, s := range steps {
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("%s: steps[%d]: id is required", owner, i)
		}
		if seen[s.ID] {
			return fmt.Errorf("%s: duplicate step id %q", owner, s.ID)
		}
		seen[s.ID] = true
		if s.On.Where != "" {
			if err := recipe.ParseExprCheck(s.On.Where); err != nil {
				return fmt.Errorf("%s/%s: on.where: %w", owner, s.ID, err)
			}
		}
		if err := recipe.ValidateResources(owner+"/"+s.ID, s.Resources, true); err != nil {
			return err
		}
	}
	return nil
}
