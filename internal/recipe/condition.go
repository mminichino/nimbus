// SPDX-License-Identifier: GPL-3.0-only

package recipe

import (
	"fmt"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"
)

// EvalCondition evaluates a when expression against env (facts, vars, node).
func EvalCondition(when string, env map[string]any) (bool, error) {
	when = stringsTrim(when)
	if when == "" {
		return true, nil
	}
	program, err := expr.Compile(when, expr.Env(env))
	if err != nil {
		return false, fmt.Errorf("compile when %q: %w", when, err)
	}
	out, err := vm.Run(program, env)
	if err != nil {
		return false, fmt.Errorf("eval when %q: %w", when, err)
	}
	b, ok := out.(bool)
	if !ok {
		return false, fmt.Errorf("when %q must return bool, got %T", when, out)
	}
	return b, nil
}

func stringsTrim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

// ConditionEnv builds the evaluation environment for expressions and templates.
func ConditionEnv(facts map[string]any, vars map[string]any, node NodeContext) map[string]any {
	v := map[string]any{}
	for k, val := range vars {
		v[k] = val
	}
	return map[string]any{
		"facts": facts,
		"vars":  v,
		"node":  nodeToMap(node),
		"os":    nestedGet(facts, "os"),
	}
}

func nodeToMap(n NodeContext) map[string]any {
	return map[string]any{
		"setName":   n.SetName,
		"group":     n.Group,
		"name":      n.Name,
		"privateIP": n.PrivateIP,
		"publicIP":  n.PublicIP,
		"zone":      n.Zone,
		"disks":     n.Disks,
	}
}

func nestedGet(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}
