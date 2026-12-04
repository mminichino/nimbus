// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/state"
)

func newStateCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "state",
		Short: "Export and import local state",
	}
	cmd.AddCommand(newStateExportCmd(opts))
	cmd.AddCommand(newStateImportCmd(opts))
	return cmd
}

func newStateExportCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "export <path.tgz>",
		Short: "Export state to a gzip JSON tarball",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			s, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer s.Close() //nolint:errcheck
			if err := state.Export(ctx, s, args[0]); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "exported state to %s\n", args[0])
			return nil
		},
	}
}

func newStateImportCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "import <path.tgz>",
		Short: "Import state from a gzip JSON tarball",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] == "" {
				return errs.E(errs.ErrUserInput, "path is required")
			}
			ctx := cmd.Context()
			s, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer s.Close() //nolint:errcheck
			if err := state.Import(ctx, s, args[0]); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "imported state from %s\n", args[0])
			return nil
		},
	}
}
