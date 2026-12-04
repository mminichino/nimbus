// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
)

// RenderString expands a template with facts, vars, and node in scope.
func RenderString(tmpl string, env map[string]any) (string, error) {
	if !strings.Contains(tmpl, "{{") {
		return tmpl, nil
	}
	t, err := template.New("nimbus").Funcs(restrictedFuncs()).Parse(tmpl)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, env); err != nil {
		return "", fmt.Errorf("execute template: %w", err)
	}
	return buf.String(), nil
}

func restrictedFuncs() template.FuncMap {
	return template.FuncMap{
		"default": func(def any, val any) any {
			if val == nil {
				return def
			}
			if s, ok := val.(string); ok && s == "" {
				return def
			}
			return val
		},
		"join": strings.Join,
	}
}
