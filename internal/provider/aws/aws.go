// SPDX-License-Identifier: GPL-3.0-only

// Package aws registers the AWS cloud provider.
package aws

import (
	"os"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/aws/live"
	"github.com/mminichino/nimbus/internal/provider/fixture"
)

func init() {
	provider.Register("aws", open)
}

func open(ctx provider.CloudContext) (provider.Cloud, error) {
	if os.Getenv("NIMBUS_AWS_LIVE") == "1" {
		return live.Open(ctx)
	}
	return fixture.New("aws", ctx)
}
