// SPDX-License-Identifier: GPL-3.0-only

package azure

import (
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

func init() {
	provider.Register("azure", func(ctx provider.CloudContext) (provider.Cloud, error) {
		return fixture.New("azure", ctx)
	})
}
