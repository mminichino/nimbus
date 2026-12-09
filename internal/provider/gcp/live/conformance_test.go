// SPDX-License-Identifier: GPL-3.0-only

package live_test

import (
	"os"
	"testing"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/conformance"
	"github.com/mminichino/nimbus/internal/provider/gcp/live"
)

func TestLiveGCPConformance(t *testing.T) {
	conformance.RequireLiveGate(t, "NIMBUS_GCP_LIVE")
	cloud, err := live.Open(provider.CloudContext{
		Region:     os.Getenv("NIMBUS_GCP_REGION"),
		GCPProject: os.Getenv("GOOGLE_CLOUD_PROJECT"),
	})
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, cloud)
}
