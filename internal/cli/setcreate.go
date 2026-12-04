// SPDX-License-Identifier: GPL-3.0-only

package cli

import (
	"context"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/config"
	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/netcalc"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/set"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/sshkeys"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/internal/tags"
	"github.com/mminichino/nimbus/internal/wizard"
)

type createOpts struct {
	name           string
	specFile       string
	nonInteractive bool
	accessible     bool
	cloud          string
	awsProfile     string
	gcpProject     string
	azureSub       string
	region         string
	cidr           string
	sshKeyPath     string
	allowCIDRs     []string
	groups         []string
	profile        string
	tagPairs       []string
}

func (o *createOpts) missingForNonInteractive() []string {
	var miss []string
	if o.cloud == "" {
		miss = append(miss, "--cloud")
	}
	if o.region == "" {
		miss = append(miss, "--region")
	}
	if o.cidr == "" {
		miss = append(miss, "--cidr")
	}
	if o.sshKeyPath == "" {
		miss = append(miss, "--ssh-key")
	}
	if len(o.groups) == 0 {
		miss = append(miss, "--group (at least one)")
	}
	switch strings.ToLower(o.cloud) {
	case "gcp":
		if o.gcpProject == "" {
			miss = append(miss, "--project")
		}
	}
	return miss
}

func runSetCreate(ctx context.Context, ro *RootOptions, o *createOpts) error {
	store, err := ro.openStore(ctx, false)
	if err != nil {
		return err
	}
	defer store.Close() //nolint:errcheck

	cfg, err := config.Load(ctx, store)
	if err != nil {
		return err
	}

	if o.specFile != "" {
		return createFromFile(ctx, store, cfg, o)
	}

	if o.name == "" {
		if wantInteractive(cfg, o.nonInteractive, o.specFile) {
			return errs.E(errs.ErrUserInput, "set name is required (or run interactively)")
		}
		return errs.E(errs.ErrUserInput, "set name is required")
	}

	if _, _, err := set.Load(ctx, store, o.name); err == nil {
		return errs.E(errs.ErrConflict, "set %q already exists", o.name)
	} else if !state.IsNotFound(err) {
		return err
	}

	if wantInteractive(cfg, o.nonInteractive, o.specFile) {
		win := wizard.Input{Name: o.name}
		applyCreateFlags(&win, o)
		cloud, overrides, err := wizard.RunCreate(ctx, wizard.Options{
			Input:      win,
			Store:      store,
			Config:     cfg,
			Accessible: o.accessible || os.Getenv("ACCESSIBLE") == "1",
			StateDir:   ro.Flags.StateDir,
		})
		if err != nil {
			return err
		}
		return persistNewSet(ctx, store, cfg, cloud, overrides)
	}

	if miss := o.missingForNonInteractive(); len(miss) > 0 {
		return errs.E(errs.ErrUserInput, "missing required flags: %s", strings.Join(miss, ", "))
	}

	win := wizard.Input{Name: o.name}
	applyCreateFlags(&win, o)
	cloud, overrides, err := wizard.BuildFromInput(ctx, wizard.Options{
		Input:    win,
		Store:    store,
		Config:   cfg,
		StateDir: ro.Flags.StateDir,
	})
	if err != nil {
		return err
	}
	return persistNewSet(ctx, store, cfg, cloud, overrides)
}

func applyCreateFlags(win *wizard.Input, o *createOpts) {
	if o.cloud != "" {
		win.Cloud = o.cloud
	}
	win.AWSProfile = o.awsProfile
	win.GCPProject = o.gcpProject
	win.AzureSub = o.azureSub
	win.Region = o.region
	win.CIDR = o.cidr
	win.SSHKeyPath = o.sshKeyPath
	win.AllowCIDRs = append([]string(nil), o.allowCIDRs...)
	win.Groups = append([]string(nil), o.groups...)
	win.Profile = o.profile
	win.TagPairs = append([]string(nil), o.tagPairs...)
}

func createFromFile(ctx context.Context, store state.Store, cfg config.GlobalConfig, o *createOpts) error {
	raw, err := os.ReadFile(o.specFile)
	if err != nil {
		return errs.E(errs.ErrUserInput, "read spec file: %v", err)
	}
	var rs spec.ResourceSet
	if err := yaml.Unmarshal(raw, &rs); err != nil {
		return errs.E(errs.ErrUserInput, "parse spec yaml: %v", err)
	}
	if o.name != "" {
		rs.Name = o.name
	}
	if rs.Name == "" {
		return errs.E(errs.ErrUserInput, "spec file missing name")
	}
	if _, _, err := set.Load(ctx, store, rs.Name); err == nil {
		return errs.E(errs.ErrConflict, "set %q already exists", rs.Name)
	} else if !state.IsNotFound(err) {
		return err
	}
	cloud, overrides, err := wizard.PrepareResourceSet(ctx, wizard.Options{
		Input: wizard.InputFromSpec(rs),
		Store: store, Config: cfg,
	})
	if err != nil {
		return err
	}
	rs = cloud
	return persistNewSet(ctx, store, cfg, rs, overrides)
}

func persistNewSet(ctx context.Context, store state.Store, cfg config.GlobalConfig, rs spec.ResourceSet, overrides set.MachineOverrides) error {
	rs.Tags = tags.Merge(cfg.Tags.Global, rs.Tags)
	if err := rs.Validate(); err != nil {
		return err
	}
	if other, used, err := set.SSHFingerprintInUse(ctx, store, rs.SSHKey.PublicKey, rs.Name); err != nil {
		return err
	} else if used {
		return errs.E(errs.ErrConflict, "ssh key already used by set %q", other)
	}
	if err := set.Save(ctx, store, rs, 0); err != nil {
		return err
	}
	return set.SaveStatus(ctx, store, rs.Name)
}

// resolveSSHKey loads or accepts public key path.
func resolveSSHKey(path string) (spec.SSHKey, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return spec.SSHKey{}, errs.E(errs.ErrUserInput, "ssh-key is required")
	}
	kp, err := sshkeys.Load(path)
	if err != nil {
		return spec.SSHKey{}, err
	}
	return spec.SSHKey{
		Name:           kp.Name,
		PublicKey:      kp.PublicKey,
		PrivateKeyPath: kp.PrivateKeyPath,
	}, nil
}

func allocateCIDR(ctx context.Context, store state.Store, cloud spec.Cloud, region, skip, explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	used, err := set.UsedCIDRs(ctx, store, cloud, region, skip)
	if err != nil {
		return "", err
	}
	p, err := netcalc.NextFreeNetwork(used, netcalc.DefaultSuper, 16)
	if err != nil {
		return "", err
	}
	return p.String(), nil
}

func openCloudForSet(rs spec.ResourceSet, refresh bool) (provider.Cloud, error) {
	ctx := provider.CloudContext{
		Region:              rs.Region,
		AWSProfile:          rs.AWSProfile,
		GCPProject:          rs.GCPProject,
		AzureSubscriptionID: rs.AzureSubscriptionID,
		RefreshCatalog:      refresh,
	}
	name := string(rs.Cloud)
	return provider.Get(name, ctx)
}

func nodeCount(rs spec.ResourceSet) int {
	n := 0
	for _, g := range rs.InstanceGroups {
		n += g.Count
	}
	return n
}

func overlapWarn(rs spec.ResourceSet, others []spec.ResourceSet) []string {
	p, err := netip.ParsePrefix(rs.CIDR)
	if err != nil {
		return nil
	}
	var warns []string
	for _, o := range others {
		op, err := netip.ParsePrefix(o.CIDR)
		if err != nil {
			continue
		}
		if p.Overlaps(op) {
			warns = append(warns, fmt.Sprintf("CIDR overlaps set %q (%s)", o.Name, o.CIDR))
		}
	}
	return warns
}
