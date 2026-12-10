// SPDX-License-Identifier: GPL-3.0-only

package conformance

import (
	"os"
	"testing"
)

// RequireLiveGate skips live conformance tests unless both NIMBUS_LIVE_CONFORMANCE=1
// and the cloud-specific live env var (e.g. NIMBUS_AWS_LIVE=1) are set.
// This prevents `go test ./...` from creating live cloud resources when developers
// have NIMBUS_*_LIVE=1 exported in their shell.
func RequireLiveGate(t *testing.T, cloudEnvVar string) {
	t.Helper()
	if os.Getenv("NIMBUS_LIVE_CONFORMANCE") != "1" {
		t.Skip("set NIMBUS_LIVE_CONFORMANCE=1 and " + cloudEnvVar + "=1 to run live conformance tests")
	}
	if os.Getenv(cloudEnvVar) != "1" {
		t.Skip("set " + cloudEnvVar + "=1 to run live conformance tests")
	}
}
