// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"strings"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// PackageConfig is the with block for type package.
type PackageConfig struct {
	Names       []string `json:"names"`
	State       string   `json:"state"` // present|latest|absent
	UpdateCache bool     `json:"updateCache"`
}

// Package resource manages distro packages.
type Package struct {
	Meta
	Cfg    PackageConfig
	Runner cmdrun.Runner
}

// Validate implements agent.Resource.
func (p *Package) Validate(f facts.Facts) error {
	if len(p.Cfg.Names) == 0 {
		return fmt.Errorf("package: names required")
	}
	if f.PkgManager != "apt" && f.PkgManager != "dnf" {
		return fmt.Errorf("package: unsupported pkg manager %q", f.PkgManager)
	}
	return nil
}

func (p *Package) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

// CheckApply implements agent.Resource.
func (p *Package) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	missing, err := p.missingPackages(ctx, f)
	if err != nil {
		return false, err
	}
	if p.Cfg.State == "absent" {
		installed, err := p.anyInstalled(ctx, f)
		if err != nil {
			return false, err
		}
		if !installed {
			return true, nil
		}
		if !apply {
			return false, nil
		}
		return false, p.remove(ctx, f)
	}
	if len(missing) == 0 && p.Cfg.State != "latest" {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	if p.Cfg.UpdateCache && f.PkgManager == "apt" {
		if _, _, code, err := p.Runner.Run(ctx, "apt-get", "update"); err != nil || code != 0 {
			return false, fmt.Errorf("apt-get update: exit %d %v", code, err)
		}
	}
	return false, p.install(ctx, f, missing)
}

func (p *Package) missingPackages(ctx context.Context, f facts.Facts) ([]string, error) {
	var missing []string
	for _, name := range p.Cfg.Names {
		ok, err := p.isInstalled(ctx, f, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

func (p *Package) anyInstalled(ctx context.Context, f facts.Facts) (bool, error) {
	for _, name := range p.Cfg.Names {
		ok, err := p.isInstalled(ctx, f, name)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func (p *Package) isInstalled(ctx context.Context, f facts.Facts, name string) (bool, error) {
	switch f.PkgManager {
	case "apt":
		out, _, code, err := p.Runner.Run(ctx, "dpkg-query", "-W", "-f=${Status}", name)
		if err != nil {
			return false, err
		}
		return code == 0 && strings.Contains(out, "install ok installed"), nil
	case "dnf":
		_, _, code, err := p.Runner.Run(ctx, "rpm", "-q", name)
		if err != nil {
			return false, err
		}
		return code == 0, nil
	default:
		return false, fmt.Errorf("unknown pkg manager")
	}
}

func (p *Package) install(ctx context.Context, f facts.Facts, names []string) error {
	if len(names) == 0 && p.Cfg.State == "latest" {
		names = p.Cfg.Names
	}
	switch f.PkgManager {
	case "apt":
		args := []string{"install", "-y", "-o", "Dpkg::Options::=--force-confold"}
		args = append(args, names...)
		_, _, code, err := p.Runner.Run(ctx, "apt-get", args...)
		if err != nil || code != 0 {
			return fmt.Errorf("apt-get install: exit %d", code)
		}
	case "dnf":
		args := []string{"install", "-y", "--setopt=install_weak_deps=False"}
		args = append(args, names...)
		_, _, code, err := p.Runner.Run(ctx, "dnf", args...)
		if err != nil || code != 0 {
			return fmt.Errorf("dnf install: exit %d", code)
		}
	}
	return nil
}

func (p *Package) remove(ctx context.Context, f facts.Facts) error {
	switch f.PkgManager {
	case "apt":
		args := append([]string{"remove", "-y"}, p.Cfg.Names...)
		_, _, code, err := p.Runner.Run(ctx, "apt-get", args...)
		if err != nil || code != 0 {
			return fmt.Errorf("apt-get remove: exit %d", code)
		}
	case "dnf":
		args := append([]string{"remove", "-y"}, p.Cfg.Names...)
		_, _, code, err := p.Runner.Run(ctx, "dnf", args...)
		if err != nil || code != 0 {
			return fmt.Errorf("dnf remove: exit %d", code)
		}
	}
	return nil
}
