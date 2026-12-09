// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/mminichino/nimbus/internal/secret"
)

func newSecretCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "secret", Short: "Manage Nimbus-encrypted secrets"}
	cmd.AddCommand(newSecretSetCmd(opts))
	cmd.AddCommand(newSecretGenerateCmd(opts))
	cmd.AddCommand(newSecretListCmd(opts))
	cmd.AddCommand(newSecretShowCmd(opts))
	cmd.AddCommand(newSecretRotateCmd(opts))
	cmd.AddCommand(newSecretDeleteCmd(opts))
	return cmd
}

func newSecretSetCmd(opts *RootOptions) *cobra.Command {
	var setName, fromFile string
	var fromStdin bool

	cmd := &cobra.Command{
		Use:   "set <name>",
		Short: "Store an encrypted secret value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			var val string
			switch {
			case fromFile != "":
				b, err := os.ReadFile(fromFile)
				if err != nil {
					return err
				}
				val = strings.TrimRight(string(b), "\r\n")
			case fromStdin:
				b, err := io.ReadAll(os.Stdin)
				if err != nil {
					return err
				}
				val = strings.TrimRight(string(b), "\r\n")
			default:
				fmt.Fprint(os.Stderr, "Secret value: ")
				b, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Fprintln(os.Stderr)
				if err != nil {
					return err
				}
				val = string(b)
			}

			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := secret.NewManager(store)
			if _, err := mgr.Set(ctx, setName, args[0], val); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Stored secret %s\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&setName, "set", "", "scope secret to a resource set")
	cmd.Flags().StringVar(&fromFile, "from-file", "", "read secret value from file")
	cmd.Flags().BoolVar(&fromStdin, "stdin", false, "read secret value from stdin")
	return cmd
}

func newSecretGenerateCmd(opts *RootOptions) *cobra.Command {
	var setName, charset string
	var length int

	cmd := &cobra.Command{
		Use:   "generate <name>",
		Short: "Generate and store a random secret",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := secret.NewManager(store)
			if _, err := mgr.Generate(ctx, setName, args[0], length, charset); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Generated secret %s\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&setName, "set", "", "scope secret to a resource set")
	cmd.Flags().IntVar(&length, "length", 24, "secret length")
	cmd.Flags().StringVar(&charset, "charset", "alnum", "character set: alnum|hex|ascii")
	return cmd
}

func newSecretListCmd(opts *RootOptions) *cobra.Command {
	var setName string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List stored secrets (never prints values)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := secret.NewManager(store)
			items, err := mgr.List(ctx, setName)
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
	cmd.Flags().StringVar(&setName, "set", "", "filter to a resource set")
	return cmd
}

func newSecretShowCmd(opts *RootOptions) *cobra.Command {
	var setName string
	var reveal bool

	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Show a secret (use --reveal to print value)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := secret.NewManager(store)
			val, err := mgr.Get(ctx, setName, args[0])
			if err != nil {
				return err
			}
			if reveal {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), val)
				return nil
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s: *** (pass --reveal to print value)\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&setName, "set", "", "scope secret to a resource set")
	cmd.Flags().BoolVar(&reveal, "reveal", false, "print plaintext secret value")
	return cmd
}

func newSecretRotateCmd(opts *RootOptions) *cobra.Command {
	var setName, charset string
	var length int

	cmd := &cobra.Command{
		Use:   "rotate <name>",
		Short: "Rotate a Nimbus-managed secret to a new random value",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := secret.NewManager(store)
			if _, err := mgr.Rotate(ctx, setName, args[0], length, charset); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Rotated secret %s\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&setName, "set", "", "scope secret to a resource set")
	cmd.Flags().IntVar(&length, "length", 24, "secret length")
	cmd.Flags().StringVar(&charset, "charset", "alnum", "character set: alnum|hex|ascii")
	return cmd
}

func newSecretDeleteCmd(opts *RootOptions) *cobra.Command {
	var setName string
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a Nimbus-managed secret",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			mgr := secret.NewManager(store)
			return mgr.Delete(ctx, setName, args[0])
		},
	}
	cmd.Flags().StringVar(&setName, "set", "", "scope secret to a resource set")
	return cmd
}
