// SPDX-License-Identifier: GPL-3.0-only

package azure

import (
	"os"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/azure/live"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

func init() {
	provider.Register("azure", open)
}

func open(ctx provider.CloudContext) (provider.Cloud, error) {
	if os.Getenv("NIMBUS_AZURE_LIVE") == "1" {
		return live.Open(ctx)
	}
	return fixture.New("azure", ctx)
}
