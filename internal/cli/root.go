// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/output"
	"github.com/mminichino/nimbus/internal/state"
)

// GlobalFlags holds root-persistent flags.
type GlobalFlags struct {
	StateDir  string
	Verbose   bool
	Debug     bool
	LogFormat string
	Output    string
	Color     bool
}

// RootOptions is shared command context.
type RootOptions struct {
	Flags GlobalFlags
}

// NewRoot builds the nimbus command tree.
func NewRoot() *cobra.Command {
	opts := &RootOptions{
		Flags: GlobalFlags{Color: true, LogFormat: "text", Output: "table"},
	}

	cmd := &cobra.Command{
		Use:           "nimbus",
		Short:         "Cloud instance automation for AWS, GCP, and Azure",
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(_ *cobra.Command, _ []string) error {
			_, err := log.Setup(log.Options{
				Verbose: opts.Flags.Verbose,
				Debug:   opts.Flags.Debug,
				Format:  opts.Flags.LogFormat,
			})
			return err
		},
	}

	pf := cmd.PersistentFlags()
	pf.StringVar(&opts.Flags.StateDir, "state-dir", "", "state directory (env NIMBUS_STATE_DIR)")
	pf.BoolVarP(&opts.Flags.Verbose, "verbose", "v", false, "verbose logging")
	pf.BoolVar(&opts.Flags.Debug, "debug", false, "debug logging")
	pf.StringVar(&opts.Flags.LogFormat, "log-format", "text", "log format: text|json")
	pf.StringVarP(&opts.Flags.Output, "output", "o", "table", "output format: table|json|yaml")
	pf.BoolVar(&opts.Flags.Color, "color", true, "colorize table output")

	cmd.AddCommand(newVersionCmd())
	cmd.AddCommand(newConfigCmd(opts))
	cmd.AddCommand(newStateCmd(opts))
	cmd.AddCommand(newCatalogCmd(opts))
	cmd.AddCommand(newSetCmd(opts))
	cmd.AddCommand(newPlanCmd(opts))
	cmd.AddCommand(newDeployCmd(opts))
	cmd.AddCommand(newDestroyCmd(opts))
	cmd.AddCommand(newRefreshCmd(opts))
	cmd.AddCommand(newStatusCmd(opts))
	cmd.AddCommand(newNodesCmd(opts))
	cmd.AddCommand(newInitCmd(opts))
	cmd.AddCommand(newActionCmd(opts))
	cmd.AddCommand(newRecipeCmd(opts))
	cmd.AddCommand(newProfileCmd(opts))
	cmd.AddCommand(newSourceCmd(opts))
	cmd.AddCommand(newSecretCmd(opts))
	cmd.AddCommand(newWhoamiCmd(opts))
	cmd.AddCommand(newCompletionCmd(cmd))

	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	return cmd
}

// Execute runs the root command and maps errors to exit codes.
func Execute() int {
	root := NewRoot()
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return errs.ExitCode(err)
	}
	return 0
}

func (o *RootOptions) openStore(ctx context.Context, readOnly bool) (state.Store, error) {
	dir := o.Flags.StateDir
	if dir == "" {
		var err error
		dir, err = state.DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	s, err := state.Open(ctx, state.OpenOptions{Dir: dir, ReadOnly: readOnly})
	if err != nil && readOnly {
		// Empty dirs cannot be opened read-only with Badger; fall back.
		return state.Open(ctx, state.OpenOptions{Dir: dir, ReadOnly: false})
	}
	return s, err
}

func (o *RootOptions) encoder() (*output.Encoder, error) {
	return o.encoderFor(o.Flags.Output)
}

func (o *RootOptions) encoderFor(format string) (*output.Encoder, error) {
	f, err := output.ParseFormat(format)
	if err != nil {
		return nil, errs.E(errs.ErrUserInput, "%v", err)
	}
	return output.New(f, o.Flags.Color), nil
}
