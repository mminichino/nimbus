// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"

	"github.com/mminichino/nimbus/internal/cli"

	// Register cloud providers.
	_ "github.com/mminichino/nimbus/internal/provider/aws"
	_ "github.com/mminichino/nimbus/internal/provider/azure"
	_ "github.com/mminichino/nimbus/internal/provider/gcp"
)

func main() {
	os.Exit(cli.Execute())
}
