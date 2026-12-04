// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/version"
)

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print CLI and bundled agent versions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := version.Current()
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "nimbus %s (commit %s, built %s)\n", info.Version, info.Commit, info.Date)
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "nimbus-agent %s\n", info.AgentVersion)
			if info.Version == "dev" || strings.HasPrefix(info.Version, "0.") {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "pre-1.0: CLI, state schema, and recipe formats may change.")
			}
			return nil
		},
	}
}
