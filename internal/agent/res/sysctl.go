// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// SysctlConfig is the with block for sysctl.
type SysctlConfig struct {
	RecipeName string            `json:"recipeName,omitempty"`
	Settings   map[string]string `json:"settings"`
}

// Sysctl writes /etc/sysctl.d and applies live.
type Sysctl struct {
	Meta
	Cfg    SysctlConfig
	FS     afero.Fs
	Runner cmdrun.Runner
}

func (s *Sysctl) Validate(_ facts.Facts) error {
	if len(s.Cfg.Settings) == 0 {
		return fmt.Errorf("sysctl: settings required")
	}
	return nil
}

func (s *Sysctl) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (s *Sysctl) confPath() string {
	name := s.Cfg.RecipeName
	if name == "" {
		name = s.Recipe()
	}
	if name == "" {
		name = "recipe"
	}
	return fmt.Sprintf("/etc/sysctl.d/90-nimbus-%s.conf", name)
}

func (s *Sysctl) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	if ok, msg := ContainerSkip(f, "sysctl"); ok {
		if apply {
			_ = msg
		}
		return true, nil
	}
	want := renderSysctl(s.Cfg.Settings)
	cur, err := afero.ReadFile(s.FS, s.confPath())
	if err == nil && string(cur) == want {
		liveOK, err := s.liveMatches(ctx, s.Cfg.Settings)
		if err != nil {
			return false, err
		}
		if liveOK {
			return true, nil
		}
	}
	if !apply {
		return false, nil
	}
	if err := s.FS.MkdirAll("/etc/sysctl.d", 0o755); err != nil {
		return false, err
	}
	if err := afero.WriteFile(s.FS, s.confPath(), []byte(want), 0o644); err != nil {
		return false, err
	}
	for k, v := range s.Cfg.Settings {
		_, _, code, err := s.Runner.Run(ctx, "sysctl", "-w", k+"="+v)
		if err != nil || code != 0 {
			return false, fmt.Errorf("sysctl -w %s=%s: exit %d", k, v, code)
		}
	}
	return false, nil
}

func renderSysctl(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(" = ")
		b.WriteString(m[k])
		b.WriteString("\n")
	}
	return b.String()
}

func (s *Sysctl) liveMatches(ctx context.Context, settings map[string]string) (bool, error) {
	for k, want := range settings {
		out, _, code, err := s.Runner.Run(ctx, "sysctl", "-n", k)
		if err != nil || code != 0 {
			return false, err
		}
		if strings.TrimSpace(out) != want {
			return false, nil
		}
	}
	return true, nil
}
