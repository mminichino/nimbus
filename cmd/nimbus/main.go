// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"

	"github.com/mminichino/nimbus/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
