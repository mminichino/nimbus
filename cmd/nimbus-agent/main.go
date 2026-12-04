// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"

	"github.com/mminichino/nimbus/internal/agent/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
