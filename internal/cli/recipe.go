// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/recipe"
)

func newRecipeCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "recipe", Short: "Manage custom and built-in recipes"}
	cmd.AddCommand(newRecipeListCmd(opts))
	cmd.AddCommand(newRecipeShowCmd(opts))
	cmd.AddCommand(newRecipeImportCmd(opts))
	cmd.AddCommand(newRecipeExportCmd(opts))
	cmd.AddCommand(newRecipeValidateCmd(opts))
	cmd.AddCommand(newRecipeDeleteCmd(opts))
	return cmd
}

func newRecipeListCmd(opts *RootOptions) *cobra.Command {
	var builtinOnly, customOnly bool
	cmd := &cobra.Command{
		Use: "list", Short: "List recipes",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			cat := recipe.NewCatalog(store)
			items, err := cat.List(ctx, builtinOnly, customOnly)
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
	cmd.Flags().BoolVar(&builtinOnly, "builtin", false, "only built-in recipes")
	cmd.Flags().BoolVar(&customOnly, "custom", false, "only custom recipes")
	return cmd
}

func newRecipeShowCmd(opts *RootOptions) *cobra.Command {
	var asYAML bool
	cmd := &cobra.Command{
		Use: "show [name[@version]]", Short: "Show a recipe", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			name, ver := recipe.ParseNameVersion(args[0])
			cat := recipe.NewCatalog(store)
			if asYAML {
				out, err := cat.Export(ctx, name, ver)
				if err != nil {
					return err
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), string(out))
				return err
			}
			r, src, err := cat.ResolveVersion(ctx, name, ver)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(map[string]any{"source": src, "recipe": r})
		},
	}
	cmd.Flags().BoolVar(&asYAML, "yaml", false, "emit YAML")
	return cmd
}

func newRecipeImportCmd(opts *RootOptions) *cobra.Command {
	var file string
	var update bool
	cmd := &cobra.Command{
		Use: "import", Short: "Import a recipe from YAML",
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
			cat := recipe.NewCatalog(store)
			r, err := cat.Import(ctx, data, update)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(r)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "recipe YAML path (required)")
	cmd.Flags().BoolVar(&update, "update", false, "replace existing version")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func newRecipeExportCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use: "export [name[@version]]", Short: "Export recipe YAML", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			name, ver := recipe.ParseNameVersion(args[0])
			cat := recipe.NewCatalog(store)
			out, err := cat.Export(ctx, name, ver)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), string(out))
			return err
		},
	}
	return cmd
}

func newRecipeValidateCmd(_ *RootOptions) *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use: "validate", Short: "Validate a recipe file",
	}
	cmd.RunE = func(_ *cobra.Command, _ []string) error {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		r, err := recipe.LoadRecipe(data)
		if err != nil {
			return err
		}
		if err := recipe.ValidateRecipe(r); err != nil {
			return err
		}
		fmt.Println("OK")
		return nil
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "recipe YAML path (required)")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func newRecipeDeleteCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use: "delete [name@version]", Short: "Delete a custom recipe version", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			name, ver := recipe.ParseNameVersion(args[0])
			cat := recipe.NewCatalog(store)
			return cat.Delete(ctx, name, ver)
		},
	}
	return cmd
}
