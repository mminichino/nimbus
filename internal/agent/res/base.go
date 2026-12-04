// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/recipe"
)

// Meta is shared resource metadata.
type Meta struct {
	KindName       string
	ResID          string
	RecipeName     string
	Req            []recipe.Ref
	Notify         []recipe.Ref
	ContinueOnFail bool
}

func (m Meta) Kind() string             { return m.KindName }
func (m Meta) ID() string               { return m.ResID }
func (m Meta) Recipe() string           { return m.RecipeName }
func (m Meta) Requires() []recipe.Ref   { return m.Req }
func (m Meta) OnFailureContinue() bool  { return m.ContinueOnFail }
func (m Meta) NotifyRefs() []recipe.Ref { return m.Notify }

// ContainerSkip returns converged=true when running in a container for host-only ops.
func ContainerSkip(f facts.Facts, kind string) (bool, string) {
	if f.Container {
		return true, kind + " skipped in container"
	}
	return false, ""
}
