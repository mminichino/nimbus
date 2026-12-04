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

// ServiceConfig is the with block for service.
type ServiceConfig struct {
	Name    string `json:"name"`
	Enabled *bool  `json:"enabled,omitempty"`
	State   string `json:"state"` // started|stopped|restarted|reloaded|masked
}

// Service manages systemd units via systemctl (dbus deferred).
type Service struct {
	Meta
	Cfg    ServiceConfig
	Runner cmdrun.Runner
}

func (s *Service) Validate(_ facts.Facts) error {
	if s.Cfg.Name == "" {
		return fmt.Errorf("service: name required")
	}
	return nil
}

func (s *Service) AutoEdges(all []peer.Info) []recipe.Ref {
	var refs []recipe.Ref
	for _, r := range all {
		if r.Kind == "package" {
			refs = append(refs, recipe.Ref{Recipe: r.Recipe, ID: r.ID})
		}
	}
	return refs
}

func (s *Service) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	if f.Init != "systemd" {
		return false, fmt.Errorf("service: only systemd supported")
	}
	active, enabled, err := s.status(ctx)
	if err != nil {
		return false, err
	}
	wantEnabled := enabled
	if s.Cfg.Enabled != nil {
		wantEnabled = *s.Cfg.Enabled
	}
	wantActive := active
	switch s.Cfg.State {
	case "stopped":
		wantActive = false
	case "started", "":
		wantActive = true
	case "masked":
		wantEnabled = false
		wantActive = false
	}
	if s.Cfg.State != "restarted" && s.Cfg.State != "reloaded" {
		if active == wantActive && enabled == wantEnabled {
			return true, nil
		}
	}
	if !apply {
		return false, nil
	}
	if s.Cfg.Enabled != nil {
		if wantEnabled {
			_, _, code, err := s.Runner.Run(ctx, "systemctl", "enable", s.Cfg.Name)
			if err != nil || code != 0 {
				return false, fmt.Errorf("systemctl enable: exit %d", code)
			}
		} else {
			_, _, code, err := s.Runner.Run(ctx, "systemctl", "disable", s.Cfg.Name)
			if err != nil || code != 0 {
				return false, fmt.Errorf("systemctl disable: exit %d", code)
			}
		}
	}
	switch s.Cfg.State {
	case "stopped":
		_, _, code, err := s.Runner.Run(ctx, "systemctl", "stop", s.Cfg.Name)
		if err != nil || code != 0 {
			return false, fmt.Errorf("systemctl stop: exit %d", code)
		}
	case "restarted":
		_, _, code, err := s.Runner.Run(ctx, "systemctl", "restart", s.Cfg.Name)
		if err != nil || code != 0 {
			return false, fmt.Errorf("systemctl restart: exit %d", code)
		}
	case "reloaded":
		_, _, code, err := s.Runner.Run(ctx, "systemctl", "reload", s.Cfg.Name)
		if err != nil || code != 0 {
			return false, fmt.Errorf("systemctl reload: exit %d", code)
		}
	case "masked":
		_, _, code, err := s.Runner.Run(ctx, "systemctl", "mask", s.Cfg.Name)
		if err != nil || code != 0 {
			return false, fmt.Errorf("systemctl mask: exit %d", code)
		}
	default:
		if wantActive {
			_, _, code, err := s.Runner.Run(ctx, "systemctl", "start", s.Cfg.Name)
			if err != nil || code != 0 {
				return false, fmt.Errorf("systemctl start: exit %d", code)
			}
		}
	}
	return false, nil
}

func (s *Service) status(ctx context.Context) (active, enabled bool, err error) {
	out, _, code, err := s.Runner.Run(ctx, "systemctl", "is-active", s.Cfg.Name)
	if err != nil {
		return false, false, err
	}
	active = code == 0 && strings.TrimSpace(out) == "active"
	out, _, code, err = s.Runner.Run(ctx, "systemctl", "is-enabled", s.Cfg.Name)
	if err != nil {
		return false, false, err
	}
	enabled = code == 0 && strings.TrimSpace(out) == "enabled"
	return active, enabled, nil
}
