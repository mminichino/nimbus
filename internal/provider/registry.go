// SPDX-License-Identifier: GPL-3.0-only

package provider

import (
	"fmt"
	"sync"

	"github.com/mminichino/nimbus/internal/errs"
)

// Factory constructs a Cloud for a context. Factories are registered by
// provider packages via init() or Explicit Register calls.
type Factory func(ctx CloudContext) (Cloud, error)

var (
	regMu     sync.RWMutex
	factories = map[string]Factory{}
)

// Register adds a cloud factory (aws|gcp|azure|fake).
func Register(name string, fn Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	factories[name] = fn
}

// Get lazily constructs a Cloud. It does not touch the network until a method is called.
func Get(name string, ctx CloudContext) (Cloud, error) {
	regMu.RLock()
	fn, ok := factories[name]
	regMu.RUnlock()
	if !ok {
		return nil, errs.E(errs.ErrUserInput, "unknown cloud %q (want aws|gcp|azure)", name)
	}
	c, err := fn(ctx)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Names returns registered provider names.
func Names() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(factories))
	for k := range factories {
		out = append(out, k)
	}
	return out
}

// MustGet is Get that panics — tests only.
func MustGet(name string, ctx CloudContext) Cloud {
	c, err := Get(name, ctx)
	if err != nil {
		panic(fmt.Sprintf("provider.MustGet: %v", err))
	}
	return c
}
