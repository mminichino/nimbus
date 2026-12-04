// SPDX-License-Identifier: GPL-3.0-only

// TODO(phase7): go:embed the linux/amd64 nimbus-agent artifact built by make build-agent,
// with a --agent-binary flag override for development (see Phase 6 spec §6.1).

package main

import (
	"os"

	"github.com/mminichino/nimbus/internal/cli"

	// Register cloud providers.
	_ "github.com/mminichino/nimbus/internal/provider/aws"
	_ "github.com/mminichino/nimbus/internal/provider/azure"
	_ "github.com/mminichino/nimbus/internal/provider/gcp"

	_ "github.com/mminichino/nimbus/test/fakes"
)

func main() {
	os.Exit(cli.Execute())
}
