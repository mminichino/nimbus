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

// TimeConfig is the with block for time.
type TimeConfig struct {
	Sync     string   `json:"sync"` // ensure|chrony
	Servers  []string `json:"servers,omitempty"`
	Timezone string   `json:"timezone,omitempty"`
}

// Time ensures NTP synchronization.
type Time struct {
	Meta
	Cfg    TimeConfig
	Runner cmdrun.Runner
}

func (t *Time) Validate(_ facts.Facts) error {
	if t.Cfg.Sync == "" {
		t.Cfg.Sync = "ensure"
	}
	return nil
}

func (t *Time) AutoEdges(all []peer.Info) []recipe.Ref {
	var refs []recipe.Ref
	for _, r := range all {
		if r.Kind == "package" {
			refs = append(refs, recipe.Ref{Recipe: r.Recipe, ID: r.ID})
		}
	}
	return refs
}

func (t *Time) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	if t.Cfg.Timezone != "" {
		out, _, code, _ := t.Runner.Run(ctx, "timedatectl", "show", "-p", "Timezone", "--value")
		if code != 0 || strings.TrimSpace(out) != t.Cfg.Timezone {
			if !apply {
				return false, nil
			}
			_, _, code, err := t.Runner.Run(ctx, "timedatectl", "set-timezone", t.Cfg.Timezone)
			if err != nil || code != 0 {
				return false, fmt.Errorf("timedatectl set-timezone: exit %d", code)
			}
		}
	}
	synced, activeUnit, err := t.ntpOK(ctx)
	if err != nil {
		return false, err
	}
	if synced && activeUnit != "" && t.Cfg.Sync == "ensure" {
		return true, nil
	}
	if t.Cfg.Sync == "ensure" && activeUnit != "" {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	return false, t.installChrony(ctx, f)
}

func (t *Time) ntpOK(ctx context.Context) (synced bool, activeUnit string, err error) {
	out, _, code, err := t.Runner.Run(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value")
	if err != nil {
		return false, "", err
	}
	synced = code == 0 && strings.TrimSpace(out) == "yes"
	for _, unit := range []string{"chronyd.service", "chrony.service", "systemd-timesyncd.service", "ntpsec.service"} {
		out, _, code, err := t.Runner.Run(ctx, "systemctl", "is-active", unit)
		if err != nil {
			return false, "", err
		}
		if code == 0 && strings.TrimSpace(out) == "active" {
			en, _, ec, err := t.Runner.Run(ctx, "systemctl", "is-enabled", unit)
			if err != nil {
				return false, "", err
			}
			if ec == 0 && strings.TrimSpace(en) == "enabled" {
				return synced, unit, nil
			}
		}
	}
	return synced, "", nil
}

func (t *Time) installChrony(ctx context.Context, f facts.Facts) error {
	switch f.PkgManager {
	case "apt":
		_, _, code, err := t.Runner.Run(ctx, "apt-get", "install", "-y", "chrony")
		if err != nil || code != 0 {
			return fmt.Errorf("install chrony: exit %d", code)
		}
		unit := "chrony.service"
		_, _, code, err = t.Runner.Run(ctx, "systemctl", "enable", "--now", unit)
		if err != nil || code != 0 {
			return fmt.Errorf("enable chrony: exit %d", code)
		}
	case "dnf":
		_, _, code, err := t.Runner.Run(ctx, "dnf", "install", "-y", "chrony")
		if err != nil || code != 0 {
			return fmt.Errorf("install chrony: exit %d", code)
		}
		_, _, code, err = t.Runner.Run(ctx, "systemctl", "enable", "--now", "chronyd.service")
		if err != nil || code != 0 {
			return fmt.Errorf("enable chronyd: exit %d", code)
		}
	default:
		return fmt.Errorf("time: unsupported pkg manager %q", f.PkgManager)
	}
	return nil
}
