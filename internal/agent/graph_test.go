// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

type stubRes struct {
	kind   string
	id     string
	recipe string
	req    []recipe.Ref
}

func (s stubRes) Kind() string                       { return s.kind }
func (s stubRes) ID() string                         { return s.id }
func (s stubRes) Recipe() string                     { return s.recipe }
func (s stubRes) Validate(facts.Facts) error         { return nil }
func (s stubRes) Requires() []recipe.Ref             { return s.req }
func (s stubRes) AutoEdges([]peer.Info) []recipe.Ref { return nil }
func (s stubRes) CheckApply(context.Context, facts.Facts, bool) (bool, error) {
	return true, nil
}
func (s stubRes) OnFailureContinue() bool  { return false }
func (s stubRes) NotifyRefs() []recipe.Ref { return nil }

func TestBuildGraphCycle(t *testing.T) {
	a := stubRes{kind: "file", id: "a", recipe: "r", req: []recipe.Ref{{ID: "b"}}}
	b := stubRes{kind: "file", id: "b", recipe: "r", req: []recipe.Ref{{ID: "a"}}}
	_, err := BuildGraph([]Resource{a, b})
	require.Error(t, err)
}

func TestBuildGraphOrder(t *testing.T) {
	b := stubRes{kind: "file", id: "b", recipe: "r"}
	a := stubRes{kind: "file", id: "a", recipe: "r", req: []recipe.Ref{{ID: "b"}}}
	order, err := BuildGraph([]Resource{a, b})
	require.NoError(t, err)
	require.Equal(t, "b", order[0].ID())
	require.Equal(t, "a", order[1].ID())
}
