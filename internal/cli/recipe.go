// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/action"
	"github.com/mminichino/nimbus/internal/bootstrap"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/exec"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/source"
	"github.com/mminichino/nimbus/internal/state"
)

func newRecipeCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "recipe", Short: "Manage custom and built-in recipes"}
	cmd.AddCommand(newRecipeListCmd(opts))
	cmd.AddCommand(newRecipeShowCmd(opts))
	cmd.AddCommand(newRecipeImportCmd(opts))
	cmd.AddCommand(newRecipeExportCmd(opts))
	cmd.AddCommand(newRecipeValidateCmd(opts))
	cmd.AddCommand(newRecipeRenderCmd(opts))
	cmd.AddCommand(newRecipeDeleteCmd(opts))
	return cmd
}

func newRecipeListCmd(opts *RootOptions) *cobra.Command {
	var builtinOnly, customOnly bool
	var sourceName string
	cmd := &cobra.Command{
		Use: "list", Short: "List recipes",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			if sourceName != "" {
				mgr := source.NewManager(store)
				items, err := mgr.ListItems(ctx, sourceName, "")
				if err != nil {
					return err
				}
				return enc.Encode(items)
			}
			cat := recipe.NewCatalog(store)
			items, err := cat.List(ctx, builtinOnly, customOnly)
			if err != nil {
				return err
			}
			return enc.Encode(items)
		},
	}
	cmd.Flags().BoolVar(&builtinOnly, "builtin", false, "only built-in recipes")
	cmd.Flags().BoolVar(&customOnly, "custom", false, "only custom recipes")
	cmd.Flags().StringVar(&sourceName, "source", "", "list items in a registered source")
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
			srcMgr := source.NewManager(store)
			cat := recipe.NewCatalog(store).WithSourceResolver(func(ctx context.Context, ref string) ([]byte, error) {
				item, err := srcMgr.Resolve(ctx, source.ParseRef(ref), source.KindItemRecipe)
				if err != nil {
					return nil, err
				}
				return item.Data, nil
			})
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
		Use: "validate", Short: "Validate a recipe or action file (schema, flow collections, templates, secret hygiene)",
	}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if err := recipe.LintFlowCollections(data); err != nil {
			return err
		}
		var header struct {
			Kind string `yaml:"kind"`
		}
		_ = yaml.Unmarshal(data, &header)
		if header.Kind == recipe.KindDeployAction {
			a, err := action.LoadAction(data)
			if err != nil {
				return err
			}
			if err := action.ValidateAction(a); err != nil {
				return err
			}
			for _, st := range a.Spec.Steps {
				for _, w := range recipe.LintSecretWarnings(a.Metadata.Name+"/"+st.ID, st.Resources) {
					fmt.Fprintln(os.Stderr, w.String())
				}
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "OK")
			return nil
		}
		r, err := recipe.LoadRecipe(data)
		if err != nil {
			return err
		}
		if err := recipe.ValidateRecipe(r); err != nil {
			return err
		}
		for _, w := range recipe.LintSecretWarnings(r.Metadata.Name, r.Spec.Resources) {
			fmt.Fprintln(os.Stderr, w.String())
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "OK")
		return nil
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "recipe or action YAML path (required)")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

func newRecipeRenderCmd(opts *RootOptions) *cobra.Command {
	var setName, nodeName, stepID string
	cmd := &cobra.Command{
		Use:   "render <ref>",
		Short: "Render a recipe or action step for one node (secrets masked as ***)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			rs, err := exec.LoadSpec(ctx, store, setName)
			if err != nil {
				return err
			}
			items, err := store.List(ctx, state.Key("set/"+setName+"/node/"))
			if err != nil {
				return err
			}
			var recs []state.NodeRecord
			for _, it := range items {
				var nr state.NodeRecord
				if err := json.Unmarshal(it.Value, &nr); err == nil {
					recs = append(recs, nr)
				}
			}
			snap := bootstrap.BuildSetSnapshot(rs, recs)
			nodeCtx, ok := snap.ByName[nodeName]
			if !ok {
				return errs.E(errs.ErrNotFound, "node %q not found in set %q", nodeName, setName)
			}

			var resources []recipe.ResourceSpec
			var owner string
			maskedSecrets := map[string]string{}
			params := map[string]any{}
			for k, v := range rs.Vars {
				params[k] = v
			}

			if stepID != "" {
				runner := action.NewRunner(store, rs)
				a, _, err := runner.LoadFromRef(ctx, args[0])
				if err != nil {
					return err
				}
				owner = a.Metadata.Name + "/" + stepID
				for k, ps := range a.Spec.Params {
					if ps.Default != nil {
						if _, exists := params[k]; !exists {
							params[k] = ps.Default
						}
					}
				}
				for k := range a.Spec.Secrets {
					maskedSecrets[k] = "***"
				}
				for _, st := range a.Spec.Steps {
					if st.ID == stepID {
						resources = st.Resources
						break
					}
				}
			} else {
				srcMgr := source.NewManager(store)
				cat := recipe.NewCatalog(store).WithSourceResolver(func(ctx context.Context, ref string) ([]byte, error) {
					item, err := srcMgr.Resolve(ctx, source.ParseRef(ref), source.KindItemRecipe)
					if err != nil {
						return nil, err
					}
					return item.Data, nil
				})
				name, ver := recipe.ParseNameVersion(args[0])
				r, _, err := cat.ResolveVersion(ctx, name, ver)
				if err != nil {
					return err
				}
				owner = r.Metadata.Name
				for k, ps := range r.Spec.Params {
					if ps.Default != nil {
						if _, exists := params[k]; !exists {
							params[k] = ps.Default
						}
					}
				}
				for k := range r.Spec.Secrets {
					maskedSecrets[k] = "***"
				}
				resources = r.Spec.Resources
			}

			tmplEnv := recipe.TemplateContext(recipe.Bundle{
				Params: params,
				Vars:   params,
				Node:   nodeCtx,
				Nodes:  snap.Nodes,
				Groups: snap.Groups,
				Set:    snap.Set,
			}, nodeCtx.Facts, maskedSecrets, nil, nil)

			var rendered []recipe.ResourceSpec
			for _, resSpec := range resources {
				expanded, err := recipe.ExpandLoop(resSpec, tmplEnv, owner)
				if err != nil {
					return err
				}
				for _, li := range expanded {
					renWith, err := recipe.RenderValueInContext(li.Spec.With, li.LoopEnv, owner, li.Spec.ID, "with")
					if err != nil {
						return err
					}
					if wm, ok := renWith.(map[string]any); ok {
						li.Spec.With = wm
					}
					rendered = append(rendered, li.Spec)
				}
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(rendered)
		},
	}
	cmd.Flags().StringVar(&setName, "set", "", "resource set name (required)")
	cmd.Flags().StringVar(&nodeName, "node", "", "target node name (required)")
	cmd.Flags().StringVar(&stepID, "step", "", "step ID (when rendering a DeployAction)")
	_ = cmd.MarkFlagRequired("set")
	_ = cmd.MarkFlagRequired("node")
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
