// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// PackageUpdateConfig is the with block for package.update.
type PackageUpdateConfig struct {
	MaxAgeHours *int `json:"maxAgeHours,omitempty"`
	Upgrade     bool `json:"upgrade,omitempty"`
}

// PackageUpdate refreshes package indexes when stale and optionally upgrades packages.
type PackageUpdate struct {
	Meta
	Cfg       PackageUpdateConfig
	Runner    cmdrun.Runner
	FS        afero.Fs
	StampPath string
}

func (p *PackageUpdate) Validate(f facts.Facts) error {
	if f.PkgManager != "apt" && f.PkgManager != "dnf" {
		return fmt.Errorf("package.update: unsupported pkg manager %q", f.PkgManager)
	}
	return nil
}

func (p *PackageUpdate) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (p *PackageUpdate) stampFile() string {
	if p.StampPath != "" {
		return p.StampPath
	}
	return "/var/lib/nimbus/pkg-cache.stamp"
}

func (p *PackageUpdate) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	maxAge := 24 * time.Hour
	if p.Cfg.MaxAgeHours != nil {
		maxAge = time.Duration(*p.Cfg.MaxAgeHours) * time.Hour
	}
	if maxAge > 0 {
		fi, err := p.FS.Stat(p.stampFile())
		if err == nil && time.Since(fi.ModTime()) < maxAge {
			return true, nil
		}
	}
	if !apply {
		return false, nil
	}
	switch f.PkgManager {
	case "apt":
		_, stderr, code, err := cmdrun.RunOptsExec(ctx, p.Runner, cmdrun.RunOpts{
			Name: "apt-get",
			Args: []string{"-o", "DPkg::Lock::Timeout=120", "update"},
			Env:  aptNonInteractiveEnv(),
		})
		if err != nil || code != 0 {
			return false, fmt.Errorf("apt-get update: exit %d: %s", code, strings.TrimSpace(stderr))
		}
		if p.Cfg.Upgrade {
			_, stderr, code, err := cmdrun.RunOptsExec(ctx, p.Runner, cmdrun.RunOpts{
				Name: "apt-get",
				Args: []string{"-o", "DPkg::Lock::Timeout=120", "upgrade", "-y", "-o", "Dpkg::Options::=--force-confold"},
				Env:  aptNonInteractiveEnv(),
			})
			if err != nil || code != 0 {
				return false, fmt.Errorf("apt-get upgrade: exit %d: %s", code, strings.TrimSpace(stderr))
			}
		}
	case "dnf":
		_, stderr, code, err := p.Runner.Run(ctx, "dnf", "makecache", "-y")
		if err != nil || code != 0 {
			return false, fmt.Errorf("dnf makecache: exit %d: %s", code, strings.TrimSpace(stderr))
		}
		if p.Cfg.Upgrade {
			_, stderr, code, err := p.Runner.Run(ctx, "dnf", "upgrade", "-y")
			if err != nil || code != 0 {
				return false, fmt.Errorf("dnf upgrade: exit %d: %s", code, strings.TrimSpace(stderr))
			}
		}
	}
	if err := p.FS.MkdirAll("/var/lib/nimbus", 0o755); err != nil {
		return false, err
	}
	fh, err := p.FS.Create(p.stampFile())
	if err != nil {
		return false, err
	}
	_ = fh.Close()
	return false, nil
}
