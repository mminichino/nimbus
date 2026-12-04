// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"fmt"
	"os"

	"github.com/mminichino/nimbus/internal/version"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version" || os.Args[1] == "-V") {
		info := version.Agent()
		fmt.Printf("nimbus-agent %s (commit %s, built %s)\n", info.Version, info.Commit, info.Date)
		return
	}
	fmt.Fprintln(os.Stderr, "nimbus-agent: recipe engine arrives in Phase 6")
	fmt.Fprintf(os.Stderr, "version %s\n", version.AgentVersion)
	os.Exit(0)
}
