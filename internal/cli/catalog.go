// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mminichino/nimbus/internal/catalog"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
)

type catalogFlags struct {
	cloud, profile, project, sub, region string
	zone                                 string
	multiAZ                              bool
	refresh                              bool
	os                                   string
	shape                                string
	machine                              string
	root                                 int
	data                                 string
}

func newCatalogCmd(opts *RootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "catalog",
		Short: "Query cloud regions, images, shapes and storage plans",
	}
	cmd.AddCommand(newCatalogRegionsCmd(opts))
	cmd.AddCommand(newCatalogZonesCmd(opts))
	cmd.AddCommand(newCatalogOSCmd(opts))
	cmd.AddCommand(newCatalogImageCmd(opts))
	cmd.AddCommand(newCatalogShapesCmd(opts))
	cmd.AddCommand(newCatalogMachineCmd(opts))
	cmd.AddCommand(newCatalogStorageCmd(opts))
	return cmd
}

func (f *catalogFlags) bindCloud(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.cloud, "cloud", "", "aws|gcp|azure")
	cmd.Flags().StringVar(&f.profile, "aws-profile", "", "AWS profile")
	cmd.Flags().StringVar(&f.project, "project", "", "GCP project")
	cmd.Flags().StringVar(&f.sub, "subscription", "", "Azure subscription")
	cmd.Flags().BoolVar(&f.refresh, "refresh-catalog", false, "bypass catalog cache")
}

func (f *catalogFlags) openCloud(ctx provider.CloudContext) (provider.Cloud, error) {
	if f.cloud == "" {
		return nil, errs.E(errs.ErrUserInput, "--cloud is required")
	}
	ctx.AWSProfile = f.profile
	ctx.GCPProject = f.project
	ctx.AzureSubscriptionID = f.sub
	ctx.RefreshCatalog = f.refresh
	return provider.Get(f.cloud, ctx)
}

func newCatalogRegionsCmd(opts *RootOptions) *cobra.Command {
	var f catalogFlags
	cmd := &cobra.Command{
		Use:   "regions",
		Short: "List regions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.openCloud(provider.CloudContext{})
			if err != nil {
				return err
			}
			regs, err := c.Catalog().Regions(cmd.Context())
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(regs))
			for _, r := range regs {
				rows = append(rows, []string{r.Name, r.DisplayName, strconv.FormatBool(r.HasZones)})
			}
			return enc.Table([]string{"NAME", "DISPLAY", "ZONES"}, rows)
		},
	}
	f.bindCloud(cmd)
	return cmd
}

func newCatalogZonesCmd(opts *RootOptions) *cobra.Command {
	var f catalogFlags
	cmd := &cobra.Command{
		Use:   "zones",
		Short: "List zones in a region",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.region == "" {
				return errs.E(errs.ErrUserInput, "--region is required")
			}
			c, err := f.openCloud(provider.CloudContext{Region: f.region})
			if err != nil {
				return err
			}
			zones, err := c.Catalog().Zones(cmd.Context(), f.region)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(zones))
			for _, z := range zones {
				rows = append(rows, []string{z.Name, strconv.FormatBool(z.Available)})
			}
			return enc.Table([]string{"NAME", "AVAILABLE"}, rows)
		},
	}
	f.bindCloud(cmd)
	cmd.Flags().StringVar(&f.region, "region", "", "region")
	return cmd
}

func newCatalogOSCmd(opts *RootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "os",
		Short: "List supported OS matrix",
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := catalog.OSEntries()
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(entries))
			for _, e := range entries {
				rows = append(rows, []string{e.Distro, e.Version, e.Arch, strconv.FormatBool(e.RequiresX86v3)})
			}
			return enc.Table([]string{"DISTRO", "VERSION", "ARCH", "X86V3"}, rows)
		},
	}
}

func newCatalogImageCmd(opts *RootOptions) *cobra.Command {
	var f catalogFlags
	cmd := &cobra.Command{
		Use:   "image",
		Short: "Resolve an OS image",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.region == "" || f.os == "" {
				return errs.E(errs.ErrUserInput, "--region and --os are required (e.g. ubuntu-24.04)")
			}
			osSpec, err := parseOS(f.os)
			if err != nil {
				return err
			}
			c, err := f.openCloud(provider.CloudContext{Region: f.region})
			if err != nil {
				return err
			}
			img, err := c.Catalog().ResolveImage(cmd.Context(), f.region, osSpec)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			if opts.Flags.Output == "table" || opts.Flags.Output == "" {
				return enc.Table([]string{"FIELD", "VALUE"}, [][]string{
					{"id", img.ID}, {"name", img.Name}, {"sshUser", img.SSHUser}, {"arch", img.Arch},
				})
			}
			return enc.Encode(img)
		},
	}
	f.bindCloud(cmd)
	cmd.Flags().StringVar(&f.region, "region", "", "region")
	cmd.Flags().StringVar(&f.os, "os", "", "distro-version (ubuntu-24.04)")
	return cmd
}

func newCatalogShapesCmd(opts *RootOptions) *cobra.Command {
	var f catalogFlags
	cmd := &cobra.Command{
		Use:   "shapes",
		Short: "List available shape grid cells",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.region == "" {
				return errs.E(errs.ErrUserInput, "--region is required")
			}
			c, err := f.openCloud(provider.CloudContext{Region: f.region})
			if err != nil {
				return err
			}
			zones, err := resolveZones(cmd, c, f)
			if err != nil {
				return err
			}
			shapes, err := c.Catalog().Shapes(cmd.Context(), f.region, zones, provider.ShapeQuery{})
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(shapes))
			for _, s := range shapes {
				rows = append(rows, []string{
					strconv.Itoa(s.CPU), strconv.Itoa(s.MemoryGiB), strconv.FormatBool(s.Available),
				})
			}
			return enc.Table([]string{"CPU", "MEM_GIB", "AVAILABLE"}, rows)
		},
	}
	f.bindCloud(cmd)
	cmd.Flags().StringVar(&f.region, "region", "", "region")
	cmd.Flags().StringVar(&f.zone, "zone", "", "single AZ")
	cmd.Flags().BoolVar(&f.multiAZ, "multi-az", false, "require multi-AZ")
	return cmd
}

func newCatalogMachineCmd(opts *RootOptions) *cobra.Command {
	var f catalogFlags
	cmd := &cobra.Command{
		Use:   "machine",
		Short: "Select a machine type for a shape",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.region == "" || f.shape == "" || f.os == "" {
				return errs.E(errs.ErrUserInput, "--region, --shape and --os are required")
			}
			shape, err := parseShape(f.shape)
			if err != nil {
				return err
			}
			osSpec, err := parseOS(f.os)
			if err != nil {
				return err
			}
			c, err := f.openCloud(provider.CloudContext{Region: f.region})
			if err != nil {
				return err
			}
			zones, err := resolveZones(cmd, c, f)
			if err != nil {
				return err
			}
			sel, err := c.Catalog().SelectMachine(cmd.Context(), f.region, zones, shape, osSpec)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			if opts.Flags.Output == "table" || opts.Flags.Output == "" {
				rows := [][]string{
					{"selected", sel.Selected.Name},
					{"family", sel.Selected.Family},
					{"cpu", strconv.Itoa(sel.Selected.CPU)},
					{"memMiB", strconv.Itoa(sel.Selected.MemMiB)},
				}
				for i, a := range sel.Alternates {
					rows = append(rows, []string{fmt.Sprintf("alt%d", i+1), a.Name})
				}
				return enc.Table([]string{"FIELD", "VALUE"}, rows)
			}
			return enc.Encode(sel)
		},
	}
	f.bindCloud(cmd)
	cmd.Flags().StringVar(&f.region, "region", "", "region")
	cmd.Flags().StringVar(&f.zone, "zone", "", "single AZ")
	cmd.Flags().BoolVar(&f.multiAZ, "multi-az", false, "multi-AZ")
	cmd.Flags().StringVar(&f.shape, "shape", "", "CxR e.g. 8x32")
	cmd.Flags().StringVar(&f.os, "os", "", "ubuntu-24.04")
	return cmd
}

func newCatalogStorageCmd(opts *RootOptions) *cobra.Command {
	var f catalogFlags
	cmd := &cobra.Command{
		Use:   "storage",
		Short: "Plan root and data disk types",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.region == "" || f.machine == "" {
				return errs.E(errs.ErrUserInput, "--region and --machine are required")
			}
			if f.root == 0 {
				f.root = 128
			}
			c, err := f.openCloud(provider.CloudContext{Region: f.region})
			if err != nil {
				return err
			}
			mt := provider.MachineType{Name: f.machine, Family: guessFamily(f.cloud, f.machine), Capabilities: provider.MachineCapabilities{
				PremiumIO: true, MaxDataDisks: 16, NVMe: true, EBSBandwidthMbps: 10000,
			}}
			if strings.HasPrefix(strings.ToLower(f.machine), "n4") || strings.HasPrefix(strings.ToLower(f.machine), "c4") || strings.HasPrefix(strings.ToLower(f.machine), "c3") {
				mt.Capabilities.HyperdiskOnly = true
			}
			st := spec.Storage{RootGiB: f.root}
			if f.data != "" {
				count, size, err := parseData(f.data)
				if err != nil {
					return err
				}
				st.DataDisks = spec.DataDisks{Count: count, SizeGiB: size}
			}
			plan, err := c.Catalog().StoragePlan(cmd.Context(), f.region, nil, mt, st)
			if err != nil {
				return err
			}
			enc, err := opts.encoder()
			if err != nil {
				return err
			}
			return enc.Encode(plan)
		},
	}
	f.bindCloud(cmd)
	cmd.Flags().StringVar(&f.region, "region", "", "region")
	cmd.Flags().StringVar(&f.machine, "machine", "", "machine type name")
	cmd.Flags().IntVar(&f.root, "root", 128, "root disk GiB")
	cmd.Flags().StringVar(&f.data, "data", "", "NxSize e.g. 2x512")
	return cmd
}

func resolveZones(cmd *cobra.Command, c provider.Cloud, f catalogFlags) ([]string, error) {
	if f.zone != "" {
		return []string{f.zone}, nil
	}
	if f.multiAZ || f.zone == "" {
		zs, err := c.Catalog().Zones(cmd.Context(), f.region)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, z := range zs {
			if z.Available {
				names = append(names, z.Name)
			}
		}
		if !f.multiAZ && f.zone == "" && len(names) > 0 {
			// default single-AZ: first zone unless --multi-az
			if !f.multiAZ {
				return []string{names[0]}, nil
			}
		}
		return names, nil
	}
	return nil, errs.E(errs.ErrUserInput, "provide --zone or --multi-az")
}

func parseOS(s string) (spec.OS, error) {
	parts := strings.SplitN(s, "-", 2)
	if len(parts) != 2 {
		return spec.OS{}, errs.E(errs.ErrUserInput, "os must be distro-version (ubuntu-24.04)")
	}
	return spec.OS{Distro: parts[0], Version: parts[1], Arch: spec.ArchAMD64}, nil
}

func parseShape(s string) (spec.Shape, error) {
	parts := strings.SplitN(strings.ToLower(s), "x", 2)
	if len(parts) != 2 {
		return spec.Shape{}, errs.E(errs.ErrUserInput, "shape must be CxR (8x32)")
	}
	cpu, err1 := strconv.Atoi(parts[0])
	mem, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return spec.Shape{}, errs.E(errs.ErrUserInput, "shape must be CxR (8x32)")
	}
	return spec.Shape{CPU: cpu, MemoryGiB: mem}, nil
}

func parseData(s string) (int, int, error) {
	parts := strings.SplitN(strings.ToLower(s), "x", 2)
	if len(parts) != 2 {
		return 0, 0, errs.E(errs.ErrUserInput, "data must be NxSize (2x512)")
	}
	n, err1 := strconv.Atoi(parts[0])
	sz, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return 0, 0, errs.E(errs.ErrUserInput, "data must be NxSize (2x512)")
	}
	return n, sz, nil
}

func guessFamily(cloud, machine string) string {
	m := strings.ToLower(machine)
	switch cloud {
	case "aws":
		if i := strings.IndexByte(m, '.'); i > 0 {
			return m[:i]
		}
	case "gcp":
		if i := strings.LastIndexByte(m, '-'); i > 0 {
			return m[:i]
		}
	case "azure":
		return machine
	}
	return machine
}
