// SPDX-License-Identifier: GPL-3.0-only

package live_test

import (
	"os"
	"testing"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/azure/live"
	"github.com/mminichino/nimbus/internal/provider/conformance"
)

func TestLiveAzureConformance(t *testing.T) {
	conformance.RequireLiveGate(t, "NIMBUS_AZURE_LIVE")
	cloud, err := live.Open(provider.CloudContext{
		Region:              os.Getenv("NIMBUS_AZURE_REGION"),
		AzureSubscriptionID: os.Getenv("AZURE_SUBSCRIPTION_ID"),
	})
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, cloud)
}
