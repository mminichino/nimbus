// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/action"
	"github.com/mminichino/nimbus/internal/exec"
	"github.com/mminichino/nimbus/internal/state"
)

func newActionCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "action", Short: "Run and inspect DeployActions on a resource set"}
	cmd.AddCommand(newActionRunCmd(opts))
	cmd.AddCommand(newActionListCmd(opts))
	cmd.AddCommand(newActionShowCmd(opts))
	cmd.AddCommand(newActionStatusCmd(opts))
	return cmd
}

func newActionRunCmd(opts *RootOptions) *cobra.Command {
	var force, dryRun, noProgress bool
	var primary string
	var vars, resetOnce []string

	cmd := &cobra.Command{
		Use:   "run <set> [name]",
		Short: "Run one or all actions configured on a resource set",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			set, err := exec.LoadSpec(ctx, store, args[0])
			if err != nil {
				return err
			}
			varMap, err := parseKV(vars)
			if err != nil {
				return err
			}
			filter := ""
			if len(args) == 2 {
				filter = args[1]
			}
			sink := newProgressSink(noProgress)
			defer sink.Close()
			runner := action.NewRunnerWithProgress(store, set, sink)
			records, err := runner.RunAll(ctx, set, filter, action.RunOptions{
				Force:     force,
				DryRun:    dryRun,
				Primary:   primary,
				Vars:      varMap,
				ResetOnce: resetOnce,
			})
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(records)
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "re-run even when input hash is unchanged")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "render resources and run read-only guards")
	cmd.Flags().BoolVar(&noProgress, "no-progress", false, "disable streaming progress output on stderr")
	cmd.Flags().StringVar(&primary, "primary", "", "override primary node name")
	cmd.Flags().StringArrayVar(&vars, "var", nil, "override parameter (key=value)")
	cmd.Flags().StringArrayVar(&resetOnce, "reset-once", nil, "clear once marker for a resource id")
	return cmd
}

func newActionListCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List actions in the local catalog",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			items, err := store.List(ctx, state.Key("action-catalog/"))
			if err != nil {
				return err
			}
			type row struct {
				Name        string `json:"name" yaml:"name"`
				Version     string `json:"version" yaml:"version"`
				Description string `json:"description,omitempty" yaml:"description,omitempty"`
			}
			var out []row
			for _, it := range items {
				var a action.DeployAction
				if err := json.Unmarshal(it.Value, &a); err != nil {
					continue
				}
				out = append(out, row{Name: a.Metadata.Name, Version: a.Metadata.Version, Description: a.Metadata.Description})
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(out)
		},
	}
}

func newActionShowCmd(opts *RootOptions) *cobra.Command {
	var asYAML bool
	cmd := &cobra.Command{
		Use:   "show <ref>",
		Short: "Show a DeployAction definition",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			runner := &action.Runner{Store: store}
			a, _, err := runner.LoadFromRef(ctx, args[0])
			if err != nil {
				return err
			}
			if asYAML {
				b, err := yaml.Marshal(a)
				if err != nil {
					return err
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), string(b))
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(a)
		},
	}
	cmd.Flags().BoolVar(&asYAML, "yaml", false, "emit YAML")
	return cmd
}

func newActionStatusCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "status <set>",
		Short: "Show per-set action execution records",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			items, err := store.List(ctx, state.Key("action/"+args[0]+"/"))
			if err != nil {
				return err
			}
			var out []action.ActionRecord
			for _, it := range items {
				var rec action.ActionRecord
				if err := json.Unmarshal(it.Value, &rec); err != nil {
					continue
				}
				out = append(out, rec)
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(out)
		},
	}
}
