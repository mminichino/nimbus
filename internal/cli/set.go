// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/set"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

func newSetCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Manage resource set specifications",
	}
	cmd.AddCommand(newSetCreateCmd(opts))
	cmd.AddCommand(newSetListCmd(opts))
	cmd.AddCommand(newSetShowCmd(opts))
	cmd.AddCommand(newSetDeleteCmd(opts))
	cmd.AddCommand(newSetCLICmd(opts))
	cmd.AddCommand(newSetEditCmd(opts))
	return cmd
}

func newSetCreateCmd(opts *RootOptions) *cobra.Command {
	var o createOpts
	cmd := &cobra.Command{
		Use:   "create [name]",
		Short: "Create a new resource set (wizard, flags, or -f spec file)",
		Args:  cobra.MaximumNArgs(1),
		Example: `  nimbus set create web -n --cloud fake --region fake-1 --cidr 10.0.0.0/16 \
    --ssh-key ~/.ssh/id_ed25519 --group name=app,count=2,az=multi,os=ubuntu-24.04,shape=4x16
  nimbus set create -f set.yaml`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				o.name = args[0]
			}
			return runSetCreate(cmd.Context(), opts, &o)
		},
	}
	cmd.Flags().StringVarP(&o.specFile, "file", "f", "", "spec YAML file (always non-interactive)")
	cmd.Flags().BoolVarP(&o.nonInteractive, "non-interactive", "n", false, "require all flags; no wizard")
	cmd.Flags().BoolVar(&o.accessible, "accessible", false, "accessible plain-prompt wizard")
	cmd.Flags().StringVar(&o.cloud, "cloud", "", "cloud provider")
	cmd.Flags().StringVar(&o.awsProfile, "aws-profile", "", "AWS profile")
	cmd.Flags().StringVar(&o.gcpProject, "project", "", "GCP project")
	cmd.Flags().StringVar(&o.azureSub, "subscription", "", "Azure subscription")
	cmd.Flags().StringVar(&o.region, "region", "", "region")
	cmd.Flags().StringVar(&o.cidr, "cidr", "", "set network CIDR")
	cmd.Flags().StringVar(&o.sshKeyPath, "ssh-key", "", "SSH private key path")
	cmd.Flags().StringArrayVar(&o.allowCIDRs, "allow-cidr", nil, "allowed SSH source CIDR (repeatable; accepts 'self')")
	cmd.Flags().BoolVar(&o.allowSelf, "allow-self", false, "detect operator public IP and add <ip>/32 to allowCIDRs")
	cmd.Flags().StringArrayVar(&o.groups, "group", nil, "instance group spec (repeatable)")
	cmd.Flags().StringVar(&o.profile, "profile", "", "node profile (base|none)")
	cmd.Flags().StringArrayVar(&o.tagPairs, "tag", nil, "set tag key=value (repeatable)")
	return cmd
}

func newSetListCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List resource sets",
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := opts.openStore(cmd.Context(), true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			names, err := set.ListNames(cmd.Context(), store)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			var rows [][]string
			for _, name := range names {
				rs, _, err := set.Load(cmd.Context(), store, name)
				if err != nil {
					continue
				}
				st, _ := set.Status(cmd.Context(), store, name)
				rows = append(rows, []string{
					name, string(rs.Cloud), rs.Region,
					strconv.Itoa(len(rs.InstanceGroups)), strconv.Itoa(nodeCount(rs)), st.Phase,
				})
			}
			return enc.Table([]string{"NAME", "CLOUD", "REGION", "GROUPS", "NODES", "STATUS"}, rows)
		},
	}
	return cmd
}

func newSetShowCmd(opts *RootOptions) *cobra.Command {
	var outFmt string
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Show a resource set spec and status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := opts.openStore(cmd.Context(), true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			rs, _, err := set.Load(cmd.Context(), store, args[0])
			if err != nil {
				return err
			}
			st, err := set.Status(cmd.Context(), store, args[0])
			if err != nil {
				return err
			}
			f := outFmt
			if f == "" {
				f = opts.Flags.Output
			}
			if f == "table" || f == "" {
				return printSetTable(rs, st)
			}
			type view struct {
				Spec   spec.ResourceSet `json:"spec" yaml:"spec"`
				Status state.SetStatus  `json:"status" yaml:"status"`
			}
			enc, err := opts.encoderFor(f)
			if err != nil {
				return err
			}
			return enc.Encode(view{Spec: rs, Status: st})
		},
	}
	cmd.Flags().StringVarP(&outFmt, "output", "o", "", "table|json|yaml")
	return cmd
}

func newSetDeleteCmd(opts *RootOptions) *cobra.Command {
	var forceForget bool
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a resource set spec",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := opts.openStore(cmd.Context(), false)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			has, err := set.HasCloudResources(cmd.Context(), store, args[0])
			if err != nil {
				return err
			}
			if has && !forceForget {
				return errs.E(errs.ErrConflict, "set %q has cloud resources; destroy them first or use --force-forget", args[0])
			}
			if has && forceForget {
				fmt.Fprintf(os.Stderr, "Warning: forgetting tracked resources for set %q\n", args[0])
			}
			if _, _, err := set.Load(cmd.Context(), store, args[0]); err != nil {
				return err
			}
			return set.Delete(cmd.Context(), store, args[0])
		},
	}
	cmd.Flags().BoolVar(&forceForget, "force-forget", false, "delete spec even if cloud resources exist")
	return cmd
}

func newSetCLICmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "cli <name>",
		Short: "Print equivalent non-interactive create command",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := opts.openStore(cmd.Context(), true)
			if err != nil {
				return err
			}
			defer store.Close() //nolint:errcheck

			rs, _, err := set.Load(cmd.Context(), store, args[0])
			if err != nil {
				return err
			}
			fmt.Println(set.CLICommand(rs))
			return nil
		},
	}
}

func newSetEditCmd(_ *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "edit <name>",
		Short: "Edit a resource set (wizard)",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, _ []string) error {
			return errs.E(errs.ErrUserInput, "set edit is not implemented yet; use show -o yaml and create -f")
		},
	}
}

func printSetTable(rs spec.ResourceSet, st state.SetStatus) error {
	fmt.Printf("Set: %s (%s)\n", rs.Name, rs.ID)
	fmt.Printf("Cloud: %s  Region: %s  CIDR: %s\n", rs.Cloud, rs.Region, rs.CIDR)
	fmt.Printf("Status: %s\n", st.Phase)
	for _, g := range rs.InstanceGroups {
		resolved := ""
		if g.Resolved != nil {
			resolved = fmt.Sprintf(" image=%s machine=%s", g.Resolved.ImageRef.ID, g.Resolved.MachineType)
		}
		fmt.Printf("  group %s: count=%d%s\n", g.Name, g.Count, resolved)
	}
	return nil
}
