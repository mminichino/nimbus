// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/source"
)

func newSourceCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "source", Short: "Manage Git and local recipe/action/profile sources"}
	cmd.AddCommand(newSourceAddCmd(opts))
	cmd.AddCommand(newSourceListCmd(opts))
	cmd.AddCommand(newSourceUpdateCmd(opts))
	cmd.AddCommand(newSourceRemoveCmd(opts))
	cmd.AddCommand(newSourceValidateCmd())
	return cmd
}

func newSourceAddCmd(opts *RootOptions) *cobra.Command {
	var file, ref, subPath string

	cmd := &cobra.Command{
		Use:   "add [name] [url-or-path]",
		Short: "Register a Git repository or local directory source",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := source.NewManager(store)
			var rec source.SourceRecord
			if file != "" {
				data, err := os.ReadFile(file)
				if err != nil {
					return err
				}
				doc, err := source.LoadSourceDoc(data)
				if err != nil {
					return err
				}
				rec, err = mgr.Add(ctx, doc.Metadata.Name, doc.Spec.URL, doc.Spec.Ref, doc.Spec.Path, doc.Spec.Auth)
				if err != nil {
					return err
				}
			} else {
				if len(args) != 2 {
					return errs.E(errs.ErrUserInput, "usage: nimbus source add <name> <url-or-path> or -f <file>")
				}
				rec, err = mgr.Add(ctx, args[0], args[1], ref, subPath, nil)
				if err != nil {
					return err
				}
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(rec)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "Source YAML file")
	cmd.Flags().StringVar(&ref, "ref", "main", "Git branch, tag, or commit")
	cmd.Flags().StringVar(&subPath, "path", "", "subdirectory within repository")
	return cmd
}

func newSourceListCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List registered sources",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := source.NewManager(store)
			items, err := mgr.List(ctx)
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
}

func newSourceUpdateCmd(opts *RootOptions) *cobra.Command {
	var ref string
	cmd := &cobra.Command{
		Use:   "update <name>",
		Short: "Re-resolve and re-pin a registered source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := source.NewManager(store)
			rec, warn, err := mgr.Update(ctx, args[0], ref)
			if err != nil {
				return err
			}
			if warn != "" {
				fmt.Fprintln(os.Stderr, "Warning:", warn)
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(rec)
		},
	}
	cmd.Flags().StringVar(&ref, "ref", "", "switch to a new Git ref")
	return cmd
}

func newSourceRemoveCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a registered source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := source.NewManager(store)
			return mgr.Remove(ctx, args[0])
		},
	}
}

func newSourceValidateCmd() *cobra.Command {
	var baseRef string
	cmd := &cobra.Command{
		Use:   "validate [dir]",
		Short: "Validate a source repository layout and version immutability",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if err := source.ValidateDir(dir, baseRef); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "OK")
			return nil
		},
	}
	cmd.Flags().StringVar(&baseRef, "base", "", "git ref to enforce version immutability against")
	return cmd
}
