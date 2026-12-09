// SPDX-License-Identifier: GPL-3.0-only

package conformance_test

import (
	"testing"

	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/provider/conformance"

	_ "github.com/mminichino/nimbus/internal/provider/aws"
	_ "github.com/mminichino/nimbus/internal/provider/azure"
	_ "github.com/mminichino/nimbus/internal/provider/gcp"
)

func TestFixtureAWS(t *testing.T) {
	t.Setenv("NIMBUS_AWS_LIVE", "")
	cloud, err := provider.Get("aws", provider.CloudContext{Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, cloud)
}

func TestFixtureGCP(t *testing.T) {
	t.Setenv("NIMBUS_GCP_LIVE", "")
	cloud, err := provider.Get("gcp", provider.CloudContext{Region: "us-central1"})
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, cloud)
}

func TestFixtureAzure(t *testing.T) {
	t.Setenv("NIMBUS_AZURE_LIVE", "")
	cloud, err := provider.Get("azure", provider.CloudContext{Region: "eastus"})
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, cloud)
}
