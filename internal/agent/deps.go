// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/recipe"
)

// Deps holds shared runtime dependencies for resources.
type Deps struct {
	Runner cmdrun.Runner
	FS     afero.Fs
	Bundle *recipe.Bundle
	Vars   map[string]any
}

// MergeVars combines bundle vars with recipe-level vars.
func MergeVars(bundle recipe.Bundle, r recipe.Recipe) map[string]any {
	out := map[string]any{}
	for k, v := range bundle.Vars {
		out[k] = v
	}
	for k, v := range r.Spec.Vars {
		out[k] = v
	}
	return out
}
