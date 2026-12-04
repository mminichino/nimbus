// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"context"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// Resource is one convergent step in a recipe run.
type Resource interface {
	Kind() string
	ID() string
	Recipe() string
	Validate(f facts.Facts) error
	Requires() []recipe.Ref
	AutoEdges(peers []peer.Info) []recipe.Ref
	CheckApply(ctx context.Context, f facts.Facts, apply bool) (converged bool, err error)
	OnFailureContinue() bool
	NotifyRefs() []recipe.Ref
}

// RefKey returns a stable dependency key.
func RefKey(r Resource) recipe.Ref {
	return recipe.Ref{Recipe: r.Recipe(), ID: r.ID()}
}
