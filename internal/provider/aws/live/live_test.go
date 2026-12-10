// SPDX-License-Identifier: GPL-3.0-only

package live_test

import (
	"os"
	"testing"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/aws/live"
	"github.com/mminichino/nimbus/internal/provider/conformance"

	_ "github.com/mminichino/nimbus/internal/provider/aws"
)

func TestLiveAWSConformance(t *testing.T) {
	conformance.RequireLiveGate(t, "NIMBUS_AWS_LIVE")
	cloud, err := live.Open(provider.CloudContext{Region: os.Getenv("NIMBUS_AWS_REGION")})
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, cloud)
}
