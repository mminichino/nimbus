// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/profile"
)

func newProfileCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "profile", Short: "Manage node profiles"}
	cmd.AddCommand(newProfileListCmd(opts))
	cmd.AddCommand(newProfileShowCmd(opts))
	cmd.AddCommand(newProfileImportCmd(opts))
	cmd.AddCommand(newProfileExportCmd(opts))
	cmd.AddCommand(newProfileDeleteCmd(opts))
	return cmd
}

func newProfileListCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use: "list", Short: "List profiles",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			st := profile.NewStore(store)
			items, err := st.List(ctx)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(items)
		},
	}
	return cmd
}

func newProfileShowCmd(opts *RootOptions) *cobra.Command {
	var asYAML bool
	cmd := &cobra.Command{
		Use: "show [name]", Short: "Show a profile", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			st := profile.NewStore(store)
			if asYAML {
				out, err := st.Export(ctx, args[0])
				if err != nil {
					return err
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), string(out))
				return err
			}
			p, src, err := st.Get(ctx, args[0])
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(map[string]any{"source": src, "profile": p})
		},
	}
	cmd.Flags().BoolVar(&asYAML, "yaml", false, "emit YAML")
	return cmd
}

func newProfileImportCmd(opts *RootOptions) *cobra.Command {
	var file string
	var update bool
	cmd := &cobra.Command{
		Use: "import", Short: "Import a profile from YAML",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			data, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			st := profile.NewStore(store)
			p, err := st.Import(ctx, data, update)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(p)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "profile YAML path (required)")
	cmd.Flags().BoolVar(&update, "update", false, "replace existing profile")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func newProfileExportCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use: "export [name]", Short: "Export profile YAML", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			st := profile.NewStore(store)
			out, err := st.Export(ctx, args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), string(out))
			return err
		},
	}
	return cmd
}

func newProfileDeleteCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use: "delete [name]", Short: "Delete a custom profile", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			st := profile.NewStore(store)
			return st.Delete(ctx, args[0])
		},
	}
	return cmd
}
