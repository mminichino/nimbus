// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// AssertConfig is the with block for assert.
type AssertConfig struct {
	That    string `json:"that"`
	Message string `json:"message,omitempty"`
}

// Assert evaluates a bare template expression and fails early when false.
type Assert struct {
	Meta
	Cfg AssertConfig
	Env map[string]any
}

func (a *Assert) Validate(_ facts.Facts) error {
	if strings.TrimSpace(a.Cfg.That) == "" {
		return fmt.Errorf("assert: that expression is required")
	}
	return recipe.ParseExprCheck(a.Cfg.That)
}

func (a *Assert) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (a *Assert) CheckApply(_ context.Context, _ facts.Facts, _ bool) (bool, error) {
	ok, err := recipe.EvalBoolExpr(a.Cfg.That, a.Env)
	if err != nil {
		return false, fmt.Errorf("assert %s/%s: %w", a.RecipeName, a.ResID, err)
	}
	if !ok {
		msg := a.Cfg.Message
		if msg == "" {
			msg = fmt.Sprintf("assertion failed: %s", a.Cfg.That)
		}
		return false, fmt.Errorf("%s", msg)
	}
	return true, nil
}
