// SPDX-License-Identifier: GPL-3.0-only

// Package aws registers the AWS cloud provider.
// Phase 2 ships a fixture-backed catalog; live SDK wiring lands as credentials allow.
package aws

import (
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

func init() {
	provider.Register("aws", func(ctx provider.CloudContext) (provider.Cloud, error) {
		return fixture.New("aws", ctx)
	})
}
