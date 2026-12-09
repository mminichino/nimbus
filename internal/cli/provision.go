// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/action"
	"github.com/mminichino/nimbus/internal/bootstrap"
	"github.com/mminichino/nimbus/internal/config"
	"github.com/mminichino/nimbus/internal/exec"
	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/progress"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/reconcile"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

type engineFlags struct {
	autoApprove   bool
	noRefresh     bool
	parallelism   int
	group         string
	skipInit      bool
	skipPreflight bool
	noProgress    bool
	forceRemove   bool
	cloudOverride string
}

func (f *engineFlags) bind(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.autoApprove, "auto-approve", false, "apply without interactive approval")
	cmd.Flags().BoolVar(&f.noRefresh, "no-refresh", false, "skip refresh before plan/apply")
	cmd.Flags().IntVar(&f.parallelism, "parallelism", 8, "max concurrent resource operations")
	cmd.Flags().StringVar(&f.group, "group", "", "limit to one instance group")
	cmd.Flags().BoolVar(&f.skipInit, "skip-init", false, "skip node initialization after deploy")
	cmd.Flags().BoolVar(&f.skipPreflight, "skip-preflight", false, "skip pre-flight cloud quota checks")
	cmd.Flags().BoolVar(&f.noProgress, "no-progress", false, "disable streaming progress output on stderr")
	cmd.Flags().BoolVar(&f.forceRemove, "force-remove", false, "proceed with node deletion even if onRemove hooks fail")
	cmd.Flags().StringVar(&f.cloudOverride, "cloud-driver", "", "override provider (default: spec cloud)")
}

func newProgressSink(noProgress bool) progress.Sink {
	if noProgress {
		return progress.Nop()
	}
	return progress.NewRenderer(os.Stderr, progress.IsTerminal(os.Stderr), false)
}

func newPlanCmd(opts *RootOptions) *cobra.Command {
	var f engineFlags
	cmd := &cobra.Command{
		Use: "plan [set]", Short: "Show planned changes (dry-run)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEngine(cmd.Context(), opts, f, args[0], "plan", false)
		},
	}
	f.bind(cmd)
	return cmd
}

func newDeployCmd(opts *RootOptions) *cobra.Command {
	var f engineFlags
	cmd := &cobra.Command{
		Use:   "deploy [set]",
		Short: "Apply changes to match the resource set spec",
		Args:  cobra.ExactArgs(1),
		Example: `  nimbus deploy my-set
  nimbus deploy my-set --auto-approve --skip-init`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEngine(cmd.Context(), opts, f, args[0], "deploy", false)
		},
	}
	f.bind(cmd)
	return cmd
}

func newDestroyCmd(opts *RootOptions) *cobra.Command {
	var f engineFlags
	cmd := &cobra.Command{
		Use:   "destroy [set]",
		Short: "Destroy all resources in a set",
		Args:  cobra.ExactArgs(1),
		Example: `  nimbus destroy my-set
  nimbus destroy my-set --auto-approve`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEngine(cmd.Context(), opts, f, args[0], "destroy", true)
		},
	}
	f.bind(cmd)
	return cmd
}

func newRefreshCmd(opts *RootOptions) *cobra.Command {
	var f engineFlags
	cmd := &cobra.Command{
		Use: "refresh [set]", Short: "Reconcile recorded state with cloud inventory", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, cloud, set, err := loadSetAndCloud(ctx, opts, args[0], f.cloudOverride)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			res, err := reconcile.Refresh(ctx, store, cloud, set)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(res)
		},
	}
	f.bind(cmd)
	return cmd
}

func newStatusCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use: "status [set]", Short: "Show set phase and resource counts", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			st, _, err := state.GetJSON[state.SetStatus](ctx, store, state.SetStatusKey(args[0]))
			if err != nil && !state.IsNotFound(err) {
				return err
			}
			records, err := state.ListResourceRecords(ctx, store, args[0])
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(map[string]any{"status": st, "resources": len(records)})
		},
	}
}

func newNodesCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use: "nodes [set]", Short: "List nodes in a set", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			store, err := opts.openStore(ctx, true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck
			nodes, err := reconcile.ListNodes(ctx, store, args[0])
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(nodes)
		},
	}
}

func runEngine(ctx context.Context, opts *RootOptions, f engineFlags, setName, op string, destroy bool) error {
	store, cloud, set, err := loadSetAndCloud(ctx, opts, setName, f.cloudOverride)
	if err != nil {
		return err
	}
	defer store.Close() //nolint:errcheck
	sink := newProgressSink(f.noProgress)
	defer sink.Close()
	cfg := exec.Config{Store: store, Cloud: cloud, SetName: setName, Set: set, Group: f.group, Parallelism: f.parallelism, SkipInit: f.skipInit, Destroy: destroy, Progress: sink}
	gcfg, err := config.Load(ctx, store)
	if err != nil {
		return err
	}
	if err := exec.Preflight(ctx, set, cloud.Catalog(), gcfg.Network); err != nil {
		return err
	}
	p, resources, err := exec.BuildPlan(ctx, cfg, !f.noRefresh, destroy)
	if err != nil {
		return err
	}
	if !destroy && !f.skipPreflight {
		preRep, preErr := plan.Preflight(ctx, set, p, cloud.Catalog())
		if preRep.Partial {
			for _, chk := range preRep.Checks {
				if chk.Status == "warn" && chk.Message != "" {
					fmt.Fprintf(os.Stderr, "Warning: %s\n", chk.Message)
				}
			}
		}
		if preErr != nil {
			return preErr
		}
	}
	enc, err := opts.encoder()
	if err != nil {
		return err
	}
	if err := plan.RenderTable(enc, p); err != nil {
		return err
	}
	if op == "plan" || !f.autoApprove {
		if op != "plan" {
			fmt.Fprintln(os.Stderr, "Dry-run: re-run with --auto-approve to apply.")
		}
		return nil
	}
	lease, err := exec.AcquireLock(ctx, store, setName, op)
	if err != nil {
		return err
	}
	sess, err := exec.NewSession(cfg, lease, op)
	if err != nil {
		return err
	}
	_ = sess.SaveOp(ctx)
	// Run onRemove hooks before deleting nodes (scale-in, or destroy when set.RunOnDestroy is true).
	if len(set.Actions) > 0 && (!destroy || set.RunOnDestroy) {
		var leaving []string
		for _, a := range p.Actions {
			if a.Kind == plan.KindNode && (a.Action == plan.ActionDelete || a.Action == plan.ActionReplace) {
				name := a.LogicalID
				if idx := strings.LastIndex(name, "/"); idx >= 0 {
					name = name[idx+1:]
				}
				leaving = append(leaving, name)
			}
		}
		if len(leaving) > 0 {
			runner := action.NewRunnerWithProgress(store, set, sink)
			if hookErr := runner.RunRemoveHooks(ctx, set, leaving, action.RunOptions{ForceRemove: f.forceRemove}); hookErr != nil {
				return sess.Finish(ctx, hookErr)
			}
		}
	}
	err = sess.Apply(ctx, p, resources)
	if err == nil && op == "deploy" {
		initErr := bootstrap.AfterDeploy(ctx, bootstrap.Config{
			Store: store, SetName: setName, Set: set, Progress: sink,
		}, f.skipInit)
		if initErr != nil {
			err = initErr
		} else if !f.skipInit && len(set.Actions) > 0 {
			runner := action.NewRunnerWithProgress(store, set, sink)
			if _, actErr := runner.RunAll(ctx, set, "", action.RunOptions{}); actErr != nil {
				err = actErr
			}
		}
	}
	return sess.Finish(ctx, err)
}

func loadSetAndCloud(ctx context.Context, opts *RootOptions, setName, driver string) (state.Store, provider.Cloud, *spec.ResourceSet, error) {
	s, err := opts.openStore(ctx, false)
	if err != nil {
		return nil, nil, nil, err
	}
	rs, err := exec.LoadSpec(ctx, s, setName)
	if err != nil {
		_ = s.Close()
		return nil, nil, nil, err
	}
	cloudName := driver
	if cloudName == "" {
		cloudName = string(rs.Cloud)
	}
	c, err := provider.Get(cloudName, provider.CloudContext{Region: rs.Region, AWSProfile: rs.AWSProfile, GCPProject: rs.GCPProject, AzureSubscriptionID: rs.AzureSubscriptionID})
	if err != nil {
		_ = s.Close()
		return nil, nil, nil, err
	}
	return s, c, rs, nil
}
