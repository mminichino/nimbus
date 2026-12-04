// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/provider"
)

func newWhoamiCmd(opts *RootOptions) *cobra.Command {
	var cloud, profile, project, sub string
	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Show the authenticated cloud identity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cloud == "" {
				return errs.E(errs.ErrUserInput, "--cloud is required")
			}
			c, err := provider.Get(cloud, provider.CloudContext{
				AWSProfile: profile, GCPProject: project, AzureSubscriptionID: sub,
			})
			if err != nil {
				return err
			}
			id, err := c.Auth(cmd.Context())
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			if opts.Flags.Output == "table" || opts.Flags.Output == "" {
				return enc.Table([]string{"FIELD", "VALUE"}, [][]string{
					{"cloud", id.Cloud},
					{"account", id.Account},
					{"principal", id.Principal},
					{"tenant", id.Tenant},
				})
			}
			return enc.Encode(id)
		},
	}
	cmd.Flags().StringVar(&cloud, "cloud", "", "aws|gcp|azure")
	cmd.Flags().StringVar(&profile, "aws-profile", "", "AWS shared config profile")
	cmd.Flags().StringVar(&project, "project", "", "GCP project")
	cmd.Flags().StringVar(&sub, "subscription", "", "Azure subscription ID")
	return cmd
}
