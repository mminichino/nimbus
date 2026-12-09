// SPDX-License-Identifier: GPL-3.0-only

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/agent"
	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/recipe"
	"github.com/mminichino/nimbus/internal/version"
)

// Execute runs the nimbus-agent command tree.
func Execute() int {
	if err := NewRoot().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	return 0
}

// NewRoot builds cobra commands for the agent binary.
func NewRoot() *cobra.Command {
	root := &cobra.Command{
		Use:           "nimbus-agent",
		Short:         "Declarative node recipe engine",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(newRunCmd())
	root.AddCommand(newFactsCmd())
	root.AddCommand(newValidateCmd())
	root.AddCommand(newVersionCmd())
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Run: func(_ *cobra.Command, _ []string) {
			info := version.Agent()
			fmt.Printf("nimbus-agent %s (commit %s, built %s)\n", info.Version, info.Commit, info.Date)
		},
	}
}

func newFactsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "facts",
		Short: "Print detected host facts as JSON",
		RunE: func(_ *cobra.Command, _ []string) error {
			f, err := facts.DefaultCollect()
			if err != nil {
				return err
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(f)
		},
	}
}

func newRunCmd() *cobra.Command {
	var bundlePath string
	var dryRun bool
	var onlyRecipe string
	var output string
	var lockPath string
	var skipLock bool
	var reportPath string
	var streamEvents bool

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a recipe bundle",
		RunE: func(_ *cobra.Command, _ []string) error {
			if !dryRun && os.Geteuid() != 0 {
				return fmt.Errorf("run requires root (use --dry-run, facts, or validate without root)")
			}
			bundle, err := recipe.LoadBundle(bundlePath)
			if err != nil {
				return err
			}
			if err := recipe.ValidateBundle(bundle); err != nil {
				return err
			}
			f, err := facts.DefaultCollect()
			if err != nil {
				return err
			}
			human := output == "human" || (output == "" && isTTY(os.Stdout))
			if output == "json" {
				human = false
			}
			var streamOut io.Writer
			if streamEvents {
				streamOut = os.Stderr
			}
			events := agent.NewEventWriterWithStream(os.Stdout, streamOut, human)
			secretsPath := filepath.Join(recipe.RecipeDir(bundlePath), "secrets.json")
			report, err := agent.Run(context.Background(), agent.RunOptions{
				Bundle:      bundle,
				Facts:       f,
				Deps:        agent.Deps{Runner: cmdrun.Exec{}, Vars: bundle.Vars},
				SecretsPath: secretsPath,
				DryRun:      dryRun,
				OnlyRecipe:  onlyRecipe,
				Events:      events,
				ReportPath:  reportPath,
				LockPath:    lockPath,
				SkipLock:    dryRun || skipLock,
			})
			if err != nil {
				return err
			}
			if human {
				status := "success"
				if !report.Success {
					status = "failed"
				}
				fmt.Printf("run %s: %s (changed=%d failed=%d skipped=%d)\n",
					report.RunID, status, report.Changed, report.Failed, report.Skipped)
			}
			if !report.Success {
				return fmt.Errorf("run failed")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&bundlePath, "bundle", "", "path to bundle JSON/YAML (required)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "check only, do not apply")
	cmd.Flags().StringVar(&onlyRecipe, "only", "", "run a single recipe by name")
	cmd.Flags().StringVar(&output, "output", "", "output mode: json|human")
	cmd.Flags().StringVar(&lockPath, "lock-file", "", "agent flock path")
	cmd.Flags().BoolVar(&skipLock, "skip-lock", false, "do not acquire agent lock")
	cmd.Flags().StringVar(&reportPath, "report", "", "write run report JSON here")
	cmd.Flags().BoolVar(&streamEvents, "stream-events", false, "stream JSONL progress events to stderr")
	_ = cmd.MarkFlagRequired("bundle")
	return cmd
}

func newValidateCmd() *cobra.Command {
	var bundlePath string
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Validate a recipe bundle",
		RunE: func(_ *cobra.Command, _ []string) error {
			bundle, err := recipe.LoadBundle(bundlePath)
			if err != nil {
				return err
			}
			if err := recipe.ValidateBundle(bundle); err != nil {
				return err
			}
			f := facts.Facts{PkgManager: "apt", Init: "systemd", OS: facts.OSInfo{ID: "ubuntu", Family: "debian", Major: 24}}
			resources, err := agent.FlattenBundle(bundle, agent.Deps{Runner: cmdrun.Exec{}})
			if err != nil {
				return err
			}
			if err := agent.ValidateAll(resources, f); err != nil {
				return err
			}
			if _, err := agent.BuildGraph(resources); err != nil {
				return err
			}
			fmt.Println("OK")
			return nil
		},
	}
	cmd.Flags().StringVar(&bundlePath, "bundle", "", "path to bundle JSON/YAML (required)")
	_ = cmd.MarkFlagRequired("bundle")
	return cmd
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}
