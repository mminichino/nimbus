// SPDX-License-Identifier: GPL-3.0-only

package wizard

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/mminichino/nimbus/internal/config"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/netcalc"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/set"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/sshkeys"
	"github.com/mminichino/nimbus/internal/state"
)

// Input holds set create answers (from flags or wizard).
type Input struct {
	Name       string
	Cloud      string
	AWSProfile string
	GCPProject string
	AzureSub   string
	Region     string
	CIDR       string
	SSHKeyPath string
	AllowCIDRs []string
	Groups     []string
	Profile    string
	TagPairs   []string
}

// Options wires dependencies for building a ResourceSet.
type Options struct {
	Input      Input
	Store      state.Store
	Config     config.GlobalConfig
	Accessible bool
	StateDir   string
}

// InputFromSpec converts a loaded spec to wizard input.
func InputFromSpec(rs spec.ResourceSet) Input {
	in := Input{
		Name:       rs.Name,
		Cloud:      string(rs.Cloud),
		AWSProfile: rs.AWSProfile,
		GCPProject: rs.GCPProject,
		AzureSub:   rs.AzureSubscriptionID,
		Region:     rs.Region,
		CIDR:       rs.CIDR,
		AllowCIDRs: append([]string(nil), rs.AllowCIDRs...),
		Profile:    rs.Profile,
	}
	if rs.SSHKey.PrivateKeyPath != "" {
		in.SSHKeyPath = rs.SSHKey.PrivateKeyPath
	}
	for _, g := range rs.InstanceGroups {
		machine := ""
		if g.Resolved != nil {
			machine = g.Resolved.MachineType
		}
		in.Groups = append(in.Groups, spec.FormatGroupFlag(g, machine))
	}
	for k, v := range rs.Tags {
		in.TagPairs = append(in.TagPairs, k+"="+v)
	}
	return in
}

// RunCreate runs an accessible huh wizard when fields are missing.
func RunCreate(ctx context.Context, opt Options) (spec.ResourceSet, set.MachineOverrides, error) {
	in := opt.Input
	if err := runAccessibleForm(&in, opt.Accessible); err != nil {
		return spec.ResourceSet{}, nil, err
	}
	opt.Input = in
	return BuildFromInput(ctx, opt)
}

// BuildFromInput constructs a validated, resolved ResourceSet from complete input.
func BuildFromInput(ctx context.Context, opt Options) (spec.ResourceSet, set.MachineOverrides, error) {
	return PrepareResourceSet(ctx, opt)
}

// PrepareResourceSet builds, resolves, and validates a ResourceSet.
func PrepareResourceSet(ctx context.Context, opt Options) (spec.ResourceSet, set.MachineOverrides, error) {
	in := opt.Input
	if strings.TrimSpace(in.Name) == "" {
		return spec.ResourceSet{}, nil, errs.E(errs.ErrUserInput, "set name is required")
	}
	cloud := spec.Cloud(strings.ToLower(strings.TrimSpace(in.Cloud)))
	switch cloud {
	case spec.CloudAWS, spec.CloudGCP, spec.CloudAzure, spec.CloudFake:
	default:
		return spec.ResourceSet{}, nil, errs.E(errs.ErrUserInput, "cloud must be aws, gcp, azure, or fake")
	}
	if in.Region == "" {
		return spec.ResourceSet{}, nil, errs.E(errs.ErrUserInput, "region is required")
	}

	rs := spec.ResourceSet{
		SchemaVersion:       spec.SchemaVersion,
		Name:                in.Name,
		Cloud:               cloud,
		Region:              in.Region,
		AWSProfile:          firstNonEmpty(in.AWSProfile, opt.Config.AWS.Profile),
		GCPProject:          firstNonEmpty(in.GCPProject, opt.Config.GCP.Project),
		AzureSubscriptionID: firstNonEmpty(in.AzureSub, opt.Config.Azure.Subscription),
		CIDR:                in.CIDR,
		AllowCIDRs:          append([]string(nil), in.AllowCIDRs...),
		Profile:             in.Profile,
	}
	if rs.Profile == "" {
		rs.Profile = "base"
	}
	if rs.Profile != "base" && rs.Profile != "none" {
		return spec.ResourceSet{}, nil, errs.E(errs.ErrUserInput, "profile must be base or none (P7 adds more)")
	}

	if rs.CIDR == "" {
		used, err := set.UsedCIDRs(ctx, opt.Store, cloud, rs.Region, rs.Name)
		if err != nil {
			return spec.ResourceSet{}, nil, err
		}
		p, err := netcalc.NextFreeNetwork(used, netcalc.DefaultSuper, 16)
		if err != nil {
			return spec.ResourceSet{}, nil, err
		}
		rs.CIDR = p.String()
	}

	sshPath := in.SSHKeyPath
	if sshPath == "" {
		sshPath = opt.Config.SSH.DefaultKey
	}
	if sshPath == "" {
		return spec.ResourceSet{}, nil, errs.E(errs.ErrUserInput, "ssh-key is required")
	}
	kp, err := sshkeys.Load(sshPath)
	if err != nil {
		return spec.ResourceSet{}, nil, err
	}
	rs.SSHKey = spec.SSHKey{
		Name:           kp.Name,
		PublicKey:      kp.PublicKey,
		PrivateKeyPath: kp.PrivateKeyPath,
	}

	overrides := set.MachineOverrides{}
	for _, gs := range in.Groups {
		gf, err := spec.ParseGroupFlag(gs)
		if err != nil {
			return spec.ResourceSet{}, nil, err
		}
		ig, machine, err := gf.ToInstanceGroup()
		if err != nil {
			return spec.ResourceSet{}, nil, err
		}
		if machine != "" {
			overrides[ig.Name] = machine
		}
		rs.InstanceGroups = append(rs.InstanceGroups, ig)
	}
	if len(rs.InstanceGroups) == 0 {
		return spec.ResourceSet{}, nil, errs.E(errs.ErrUserInput, "at least one --group is required")
	}

	rs.Tags = map[string]string{}
	for _, t := range in.TagPairs {
		k, v, err := spec.ParseTagFlag(t)
		if err != nil {
			return spec.ResourceSet{}, nil, err
		}
		rs.Tags[k] = v
	}

	pcloud, err := provider.Get(string(cloud), provider.CloudContext{
		Region:              rs.Region,
		AWSProfile:          rs.AWSProfile,
		GCPProject:          rs.GCPProject,
		AzureSubscriptionID: rs.AzureSubscriptionID,
	})
	if err != nil {
		return spec.ResourceSet{}, nil, err
	}
	if err := set.Resolve(ctx, pcloud, &rs, overrides, opt.Config.Catalog.CPUVendor); err != nil {
		return spec.ResourceSet{}, nil, err
	}
	if err := rs.Validate(); err != nil {
		return spec.ResourceSet{}, nil, err
	}
	return rs, overrides, nil
}

func runAccessibleForm(in *Input, accessible bool) error {
	if !accessible {
		return errs.E(errs.ErrUserInput, "interactive wizard requires a TTY (use --non-interactive with flags or set ACCESSIBLE=1)")
	}
	// Minimal accessible prompts for missing required fields.
	if in.Cloud == "" {
		in.Cloud = readLine("Cloud (aws|gcp|azure|fake): ")
	}
	if in.Region == "" {
		in.Region = readLine("Region: ")
	}
	if in.CIDR == "" {
		in.CIDR = readLine("CIDR (empty for auto /16): ")
	}
	if in.SSHKeyPath == "" {
		in.SSHKeyPath = readLine("SSH private key path: ")
	}
	for len(in.Groups) == 0 {
		g := readLine("Instance group (--group syntax, empty to abort): ")
		if g == "" {
			return errs.E(errs.ErrUserInput, "at least one instance group is required")
		}
		in.Groups = append(in.Groups, g)
		if readLine("Add another group? (y/N): ") != "y" {
			break
		}
	}
	return nil
}

func readLine(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	var s string
	_, _ = fmt.Fscanln(os.Stdin, &s)
	return strings.TrimSpace(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
