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

// FirewallConfig is the with block for firewall.
type FirewallConfig struct {
	State string `json:"state"` // disabled|enabled
}

// Firewall manages ufw or firewalld.
type Firewall struct {
	Meta
	Cfg    FirewallConfig
	Runner cmdrun.Runner
}

func (f *Firewall) Validate(_ facts.Facts) error {
	if f.Cfg.State != "disabled" && f.Cfg.State != "enabled" {
		return fmt.Errorf("firewall: state must be disabled or enabled")
	}
	return nil
}

func (f *Firewall) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (f *Firewall) CheckApply(ctx context.Context, fac facts.Facts, apply bool) (bool, error) {
	disabled, backend, err := f.isDisabled(ctx, fac)
	if err != nil {
		return false, err
	}
	wantDisabled := f.Cfg.State == "disabled"
	if disabled == wantDisabled {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	if wantDisabled {
		switch backend {
		case "ufw":
			_, _, code, err := f.Runner.Run(ctx, "ufw", "disable")
			if err != nil || code != 0 {
				return false, fmt.Errorf("ufw disable: exit %d", code)
			}
		case "firewalld":
			_, _, code, err := f.Runner.Run(ctx, "systemctl", "stop", "firewalld")
			if err != nil || code != 0 {
				return false, fmt.Errorf("stop firewalld: exit %d", code)
			}
			_, _, code, err = f.Runner.Run(ctx, "systemctl", "disable", "firewalld")
			if err != nil || code != 0 {
				return false, fmt.Errorf("disable firewalld: exit %d", code)
			}
		default:
			return true, nil
		}
	}
	return false, nil
}

func (f *Firewall) isDisabled(ctx context.Context, fac facts.Facts) (disabled bool, backend string, err error) {
	_, _, code, err := f.Runner.Run(ctx, "which", "ufw")
	if err == nil && code == 0 {
		out, _, code, err := f.Runner.Run(ctx, "ufw", "status")
		if err != nil {
			return false, "ufw", err
		}
		if code != 0 || containsDisabled(out) {
			return true, "ufw", nil
		}
		return false, "ufw", nil
	}
	_, _, code, err = f.Runner.Run(ctx, "systemctl", "is-active", "firewalld")
	if err != nil {
		return false, "", err
	}
	if code != 0 {
		return true, "firewalld", nil
	}
	_ = fac
	return false, "firewalld", nil
}

func containsDisabled(out string) bool {
	low := strings.ToLower(out)
	return strings.Contains(low, "inactive") || strings.Contains(low, "disabled")
}
