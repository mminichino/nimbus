// SPDX-License-Identifier: GPL-3.0-only

package gcp

import (
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

func init() {
	provider.Register("gcp", func(ctx provider.CloudContext) (provider.Cloud, error) {
		return fixture.New("gcp", ctx)
	})
}
