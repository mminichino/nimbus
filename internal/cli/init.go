// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/action"
	"github.com/mminichino/nimbus/internal/bootstrap"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/exec"
)

func newInitCmd(opts *RootOptions) *cobra.Command {
	var group, node, profile string
	var vars []string
	var dryRun, force, skipActions, noProgress bool
	var parallelism int

	cmd := &cobra.Command{
		Use: "init [set]", Short: "Initialize nodes with profile recipes over SSH, then run set actions", Args: cobra.ExactArgs(1),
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
			sink := newProgressSink(noProgress)
			defer sink.Close()
			cfg := bootstrap.Config{Store: store, SetName: args[0], Set: set, Progress: sink}
			results, err := bootstrap.Run(ctx, cfg, bootstrap.Options{
				Group: group, Node: node, Profile: profile, Vars: varMap,
				DryRun: dryRun, Force: force, Parallelism: parallelism,
			})
			if err != nil {
				return err
			}

			var actionResults []action.ActionRecord
			if !skipActions && !dryRun && len(set.Actions) > 0 {
				runner := action.NewRunnerWithProgress(store, set, sink)
				actionResults, err = runner.RunAll(ctx, set, "", action.RunOptions{
					Force: force,
					Vars:  varMap,
				})
				if err != nil {
					return err
				}
			}

			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			if len(actionResults) > 0 {
				return enc.Encode(map[string]any{"nodes": results, "actions": actionResults})
			}
			return enc.Encode(results)
		},
	}
	cmd.Flags().StringVar(&group, "group", "", "limit to instance group")
	cmd.Flags().StringVar(&node, "node", "", "limit to one node")
	cmd.Flags().StringVar(&profile, "profile", "", "override profile for this run")
	cmd.Flags().StringArrayVar(&vars, "var", nil, "override variable (k=v)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show targets without connecting")
	cmd.Flags().BoolVar(&force, "force", false, "re-run even when bundle and agent are unchanged")
	cmd.Flags().BoolVar(&skipActions, "skip-actions", false, "stop after node init without running set actions")
	cmd.Flags().BoolVar(&noProgress, "no-progress", false, "disable streaming progress output on stderr")
	cmd.Flags().IntVar(&parallelism, "parallelism", 8, "max concurrent node inits")
	return cmd
}

func parseKV(pairs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, errs.E(errs.ErrUserInput, "invalid --var %q (want key=value)", p)
		}
		out[k] = v
	}
	return out, nil
}
