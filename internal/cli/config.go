// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/config"
	"github.com/mminichino/nimbus/internal/errs"
)

func newConfigCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Get and set global configuration",
	}
	cmd.AddCommand(newConfigGetCmd(opts))
	cmd.AddCommand(newConfigSetCmd(opts))
	cmd.AddCommand(newConfigUnsetCmd(opts))
	cmd.AddCommand(newConfigListCmd(opts))
	return cmd
}

func newConfigGetCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "get <key>",
		Short: "Print a config value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			s, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer s.Close() //nolint:errcheck
			cfg, err := config.Load(ctx, s)
			if err != nil {
				return err
			}
			v, err := config.GetPath(cfg, args[0])
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), v)
			return nil
		},
	}
}

func newConfigSetCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a config value",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			s, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer s.Close() //nolint:errcheck
			cfg, err := config.Load(ctx, s)
			if err != nil {
				return err
			}
			if err := config.SetPath(&cfg, args[0], args[1]); err != nil {
				return err
			}
			if err := config.Save(ctx, s, cfg); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "set %s\n", args[0])
			return nil
		},
	}
}

func newConfigUnsetCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "unset <key>",
		Short: "Clear a config value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			s, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer s.Close() //nolint:errcheck
			cfg, err := config.Load(ctx, s)
			if err != nil {
				return err
			}
			if err := config.UnsetPath(&cfg, args[0]); err != nil {
				return err
			}
			if err := config.Save(ctx, s, cfg); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "unset %s\n", args[0])
			return nil
		},
	}
}

func newConfigListCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List config values",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			s, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer s.Close() //nolint:errcheck
			cfg, err := config.Load(ctx, s)
			if err != nil {
				return err
			}
			flat := config.Flatten(cfg)
			if len(flat) == 0 {
				return errs.E(errs.ErrNotFound, "no config values set")
			}
			keys := make([]string, 0, len(flat))
			for k := range flat {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(keys))
			for _, k := range keys {
				rows = append(rows, []string{k, flat[k]})
			}
			return enc.Table([]string{"KEY", "VALUE"}, rows)
		},
	}
}
