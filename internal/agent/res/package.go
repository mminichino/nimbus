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
	Names       []string       `json:"names"`
	State       string         `json:"state"`             // present|latest|absent
	Manager     string         `json:"manager,omitempty"` // auto|apt|dnf|snap
	Options     map[string]any `json:"options,omitempty"`
	UpdateCache bool           `json:"updateCache"`
}

// Package resource manages distro and snap packages.
type Package struct {
	Meta
	Cfg    PackageConfig
	Runner cmdrun.Runner
}

func (p *Package) resolvedManager(f facts.Facts) string {
	if p.Cfg.Manager != "" && p.Cfg.Manager != "auto" {
		return p.Cfg.Manager
	}
	return f.PkgManager
}

// Validate implements agent.Resource.
func (p *Package) Validate(f facts.Facts) error {
	if len(p.Cfg.Names) == 0 {
		return fmt.Errorf("package: names required")
	}
	mgr := p.resolvedManager(f)
	if mgr != "apt" && mgr != "dnf" && mgr != "snap" {
		return fmt.Errorf("package: unsupported pkg manager %q", mgr)
	}
	return nil
}

func (p *Package) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

// CheckApply implements agent.Resource.
func (p *Package) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	mgr := p.resolvedManager(f)
	missing, err := p.missingPackages(ctx, mgr)
	if err != nil {
		return false, err
	}
	if p.Cfg.State == "absent" {
		installed, err := p.anyInstalled(ctx, mgr)
		if err != nil {
			return false, err
		}
		if !installed {
			return true, nil
		}
		if !apply {
			return false, nil
		}
		return false, p.remove(ctx, mgr)
	}
	if len(missing) == 0 && p.Cfg.State != "latest" {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	if p.Cfg.UpdateCache && mgr == "apt" {
		if _, stderr, code, err := cmdrun.RunOptsExec(ctx, p.Runner, cmdrun.RunOpts{
			Name: "apt-get",
			Args: []string{"-o", "DPkg::Lock::Timeout=120", "update"},
			Env:  aptNonInteractiveEnv(),
		}); err != nil || code != 0 {
			return false, fmt.Errorf("apt-get update: exit %d %v %s", code, err, strings.TrimSpace(stderr))
		}
	}
	return false, p.install(ctx, mgr, missing)
}

func (p *Package) missingPackages(ctx context.Context, mgr string) ([]string, error) {
	var missing []string
	for _, name := range p.Cfg.Names {
		ok, err := p.isInstalled(ctx, mgr, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

func (p *Package) anyInstalled(ctx context.Context, mgr string) (bool, error) {
	for _, name := range p.Cfg.Names {
		ok, err := p.isInstalled(ctx, mgr, name)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func (p *Package) isInstalled(ctx context.Context, mgr, name string) (bool, error) {
	switch mgr {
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
	case "snap":
		_, _, code, err := p.Runner.Run(ctx, "snap", "list", name)
		if err != nil {
			return false, err
		}
		return code == 0, nil
	default:
		return false, fmt.Errorf("unknown pkg manager %q", mgr)
	}
}

func aptNonInteractiveEnv() map[string]string {
	return map[string]string{
		"DEBIAN_FRONTEND":  "noninteractive",
		"NEEDRESTART_MODE": "a",
	}
}

func (p *Package) install(ctx context.Context, mgr string, names []string) error {
	if len(names) == 0 && p.Cfg.State == "latest" {
		names = p.Cfg.Names
	}
	switch mgr {
	case "apt":
		args := []string{"-o", "DPkg::Lock::Timeout=120", "install", "-y", "-o", "Dpkg::Options::=--force-confold"}
		args = append(args, names...)
		_, stderr, code, err := cmdrun.RunOptsExec(ctx, p.Runner, cmdrun.RunOpts{
			Name: "apt-get",
			Args: args,
			Env:  aptNonInteractiveEnv(),
		})
		if err != nil || code != 0 {
			return fmt.Errorf("apt-get install: exit %d: %s", code, strings.TrimSpace(stderr))
		}
	case "dnf":
		args := []string{"install", "-y", "--setopt=install_weak_deps=False"}
		args = append(args, names...)
		_, stderr, code, err := p.Runner.Run(ctx, "dnf", args...)
		if err != nil || code != 0 {
			return fmt.Errorf("dnf install: exit %d: %s", code, strings.TrimSpace(stderr))
		}
	case "snap":
		for _, name := range names {
			args := []string{"install", name}
			if classic, ok := p.Cfg.Options["classic"].(bool); ok && classic {
				args = append(args, "--classic")
			}
			if channel, ok := p.Cfg.Options["channel"].(string); ok && channel != "" {
				args = append(args, "--channel="+channel)
			}
			_, stderr, code, err := p.Runner.Run(ctx, "snap", args...)
			if err != nil || code != 0 {
				return fmt.Errorf("snap install %s: exit %d: %s", name, code, strings.TrimSpace(stderr))
			}
		}
	}
	return nil
}

func (p *Package) remove(ctx context.Context, mgr string) error {
	switch mgr {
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
	case "snap":
		for _, name := range p.Cfg.Names {
			_, _, code, err := p.Runner.Run(ctx, "snap", "remove", name)
			if err != nil || code != 0 {
				return fmt.Errorf("snap remove %s: exit %d", name, code)
			}
		}
	}
	return nil
}
