// SPDX-License-Identifier: GPL-3.0-only

package gcp

import (
	"os"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/fixture"
	"github.com/mminichino/nimbus/internal/provider/gcp/live"
)

func init() {
	provider.Register("gcp", open)
}

func open(ctx provider.CloudContext) (provider.Cloud, error) {
	if os.Getenv("NIMBUS_GCP_LIVE") == "1" {
		return live.Open(ctx)
	}
	return fixture.New("gcp", ctx)
}
