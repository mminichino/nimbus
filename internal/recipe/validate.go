// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"fmt"
	"regexp"
	"strings"
)

// ValidationWarning is a non-fatal diagnostic returned by LintRecipe.
type ValidationWarning struct {
	Recipe   string
	Resource string
	Field    string
	Message  string
}

func (w ValidationWarning) String() string {
	loc := w.Recipe
	if w.Resource != "" {
		loc += "/" + w.Resource
	}
	if w.Field != "" {
		loc += ": " + w.Field
	}
	return fmt.Sprintf("warning: %s: %s", loc, w.Message)
}

// ValidateRecipe checks structural constraints on a v1alpha1 Recipe or v1alpha2 NodeRecipe.
func ValidateRecipe(r Recipe) error {
	switch r.APIVersion {
	case APIVersionV1Alpha1:
		if r.Kind != KindRecipe {
			return fmt.Errorf("unsupported kind %q for %s (want %s)", r.Kind, r.APIVersion, KindRecipe)
		}
	case APIVersionV1Alpha2:
		if r.Kind != KindNodeRecipe && r.Kind != KindRecipe {
			return fmt.Errorf("unsupported kind %q for %s (want %s)", r.Kind, r.APIVersion, KindNodeRecipe)
		}
	default:
		return fmt.Errorf("unsupported apiVersion %q (want %s or %s)", r.APIVersion, APIVersionV1Alpha1, APIVersionV1Alpha2)
	}
	if strings.TrimSpace(r.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if strings.TrimSpace(r.Metadata.Version) == "" {
		return fmt.Errorf("metadata.version is required")
	}
	if err := ValidateParamSpecs(r.Spec.Params); err != nil {
		return err
	}
	if err := ValidatePathPrepend(r.Spec.PathPrepend); err != nil {
		return err
	}
	return ValidateResources(r.Metadata.Name, r.Spec.Resources, r.IsV1Alpha2())
}

// ValidatePathPrepend checks that each pathPrepend entry is a clean absolute path
// (or a v1alpha2 template string) without colons or NUL bytes.
func ValidatePathPrepend(paths []string) error {
	for i, p := range paths {
		s := strings.TrimSpace(p)
		if s == "" {
			return fmt.Errorf("spec.pathPrepend[%d]: must not be empty", i)
		}
		if strings.ContainsRune(s, 0) {
			return fmt.Errorf("spec.pathPrepend[%d]: must not contain NUL", i)
		}
		if strings.Contains(s, tmplDelimLeft) {
			if err := ParseTemplateCheck(s); err != nil {
				return fmt.Errorf("spec.pathPrepend[%d]: %w", i, err)
			}
			continue
		}
		if !strings.HasPrefix(s, "/") {
			return fmt.Errorf("spec.pathPrepend[%d]: %q must be an absolute path starting with /", i, p)
		}
		if strings.Contains(s, ":") {
			return fmt.Errorf("spec.pathPrepend[%d]: %q must not contain ':'", i, p)
		}
	}
	return nil
}

// ValidateParamSpecs validates declared parameter schemas.
func ValidateParamSpecs(params map[string]ParamSpec) error {
	for name, p := range params {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("params: empty param name")
		}
		switch p.Type {
		case "", "string", "int", "bool", "list", "map":
		default:
			return fmt.Errorf("param %q: unsupported type %q (want string|int|bool|list|map)", name, p.Type)
		}
		if p.Pattern != "" {
			if _, err := regexp.Compile(p.Pattern); err != nil {
				return fmt.Errorf("param %q: invalid pattern %q: %w", name, p.Pattern, err)
			}
		}
	}
	return nil
}

// ValidateParamValues checks resolved param values against their ParamSpec declarations.
func ValidateParamValues(owner string, specs map[string]ParamSpec, values map[string]any, levels string) error {
	for name, ps := range specs {
		val, ok := values[name]
		if !ok || val == nil {
			if ps.Required && ps.Default == nil {
				return fmt.Errorf("%s: missing required param %q (set via %s)", owner, name, levels)
			}
			continue
		}
		if err := checkParamType(name, ps, val); err != nil {
			return fmt.Errorf("%s: %w", owner, err)
		}
	}
	return nil
}

func checkParamType(name string, ps ParamSpec, val any) error {
	switch ps.Type {
	case "", "string":
		s, ok := val.(string)
		if !ok {
			return fmt.Errorf("param %q: expected string, got %T", name, val)
		}
		if ps.Pattern != "" {
			re, err := regexp.Compile(ps.Pattern)
			if err != nil {
				return fmt.Errorf("param %q: invalid pattern: %w", name, err)
			}
			if !re.MatchString(s) {
				return fmt.Errorf("param %q: value %q does not match pattern %q", name, s, ps.Pattern)
			}
		}
	case "int":
		switch val.(type) {
		case int, int64, int32, float64:
		default:
			return fmt.Errorf("param %q: expected int, got %T", name, val)
		}
	case "bool":
		if _, ok := val.(bool); !ok {
			return fmt.Errorf("param %q: expected bool, got %T", name, val)
		}
	case "list":
		switch val.(type) {
		case []any, []string:
		default:
			return fmt.Errorf("param %q: expected list, got %T", name, val)
		}
	case "map":
		if _, ok := val.(map[string]any); !ok {
			return fmt.Errorf("param %q: expected map, got %T", name, val)
		}
	}
	return nil
}

// ValidateResources validates a list of ResourceSpecs.
func ValidateResources(owner string, resources []ResourceSpec, v2 bool) error {
	ids := map[string]struct{}{}
	for i, res := range resources {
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
		if v2 {
			if err := validateResourceTemplates(owner, res); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateResourceTemplates(owner string, res ResourceSpec) error {
	if res.When != "" {
		if err := ParseExprCheck(res.When); err != nil {
			return fmt.Errorf("%s/%s: when: %w", owner, res.ID, err)
		}
	}
	if s, ok := res.Loop.(string); ok && s != "" {
		if err := ParseExprCheck(s); err != nil {
			return fmt.Errorf("%s/%s: loop: %w", owner, res.ID, err)
		}
	}
	if res.LoopKey != "" {
		if strings.Contains(res.LoopKey, tmplDelimLeft) {
			if err := ParseTemplateCheck(res.LoopKey); err != nil {
				return fmt.Errorf("%s/%s: loopKey: %w", owner, res.ID, err)
			}
		} else {
			if err := ParseExprCheck(res.LoopKey); err != nil {
				return fmt.Errorf("%s/%s: loopKey: %w", owner, res.ID, err)
			}
		}
	}
	if res.Type == "assert" {
		if that, ok := res.With["that"].(string); ok && that != "" {
			if err := ParseExprCheck(that); err != nil {
				return fmt.Errorf("%s/%s: with.that: %w", owner, res.ID, err)
			}
		}
	}
	if res.Type == "exec" {
		if retries, ok := res.With["retries"].(map[string]any); ok {
			if until, ok := retries["until"].(string); ok && until != "" {
				if err := ParseExprCheck(until); err != nil {
					return fmt.Errorf("%s/%s: with.retries.until: %w", owner, res.ID, err)
				}
			}
		}
	}
	return checkTemplatesInValue(res.With, owner, res.ID, "with")
}

func checkTemplatesInValue(val any, owner, resID, field string) error {
	switch v := val.(type) {
	case string:
		if err := ParseTemplateCheck(v); err != nil {
			return fmt.Errorf("%s/%s: %s: %w", owner, resID, field, err)
		}
	case map[string]any:
		for k, item := range v {
			if err := checkTemplatesInValue(item, owner, resID, field+"."+k); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range v {
			if err := checkTemplatesInValue(item, owner, resID, fmt.Sprintf("%s[%d]", field, i)); err != nil {
				return err
			}
		}
	case []string:
		for i, item := range v {
			if err := checkTemplatesInValue(item, owner, resID, fmt.Sprintf("%s[%d]", field, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

// LintFlowCollections detects ${{ ... }} templates placed inside YAML flow collections ([ ] or { }),
// which breaks YAML parsing because braces are syntax inside flow collections.
func LintFlowCollections(raw []byte) error {
	lines := strings.Split(string(raw), "\n")
	for idx, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if !strings.Contains(line, tmplDelimLeft) {
			continue
		}
		// Strip quoted strings? If unquoted ${{ appears inside unquoted [...] or {...} after ':'.
		colon := strings.Index(line, ":")
		if colon < 0 {
			continue
		}
		rhs := strings.TrimSpace(line[colon+1:])
		if (strings.HasPrefix(rhs, "[") || strings.HasPrefix(rhs, "{")) && strings.Contains(rhs, tmplDelimLeft) {
			return fmt.Errorf("line %d: template %s inside YAML flow collection is not allowed; use block style", idx+1, tmplDelimLeft)
		}
	}
	return nil
}

// LintSecretWarnings warns when .secrets.* is referenced directly inside exec command, argv, or script.
func LintSecretWarnings(owner string, resources []ResourceSpec) []ValidationWarning {
	var warnings []ValidationWarning
	for _, res := range resources {
		if res.Type != "exec" || res.With == nil {
			continue
		}
		for _, field := range []string{"command", "script", "argv"} {
			v, ok := res.With[field]
			if !ok {
				continue
			}
			if containsSecretRef(v) {
				warnings = append(warnings, ValidationWarning{
					Recipe:   owner,
					Resource: res.ID,
					Field:    "with." + field,
					Message:  "references .secrets.* in command/argv/script; pass secrets via env instead to keep them out of ps output",
				})
			}
		}
	}
	return warnings
}

func containsSecretRef(v any) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, ".secrets.")
	case []any:
		for _, item := range x {
			if containsSecretRef(item) {
				return true
			}
		}
	case []string:
		for _, item := range x {
			if strings.Contains(item, ".secrets.") {
				return true
			}
		}
	}
	return false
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
