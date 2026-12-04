// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// THPConfig is the with block for thp.
type THPConfig struct {
	Enabled string `json:"enabled"` // never|madvise|always
	Defrag  string `json:"defrag"`
}

// THP configures transparent huge pages.
type THP struct {
	Meta
	Cfg    THPConfig
	FS     afero.Fs
	Runner cmdrun.Runner
}

func (t *THP) Validate(_ facts.Facts) error {
	if t.Cfg.Enabled == "" {
		t.Cfg.Enabled = "never"
	}
	if t.Cfg.Defrag == "" {
		t.Cfg.Defrag = t.Cfg.Enabled
	}
	return nil
}

func (t *THP) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

const thpUnit = `/etc/systemd/system/nimbus-thp.service`

func (t *THP) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	if ok, _ := ContainerSkip(f, "thp"); ok {
		return true, nil
	}
	curEn, curDef, err := t.readCurrent(ctx)
	if err != nil {
		return false, err
	}
	if curEn == t.Cfg.Enabled && curDef == t.Cfg.Defrag {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	unit := thpUnitContent(t.Cfg.Enabled, t.Cfg.Defrag)
	if err := afero.WriteFile(t.FS, thpUnit, []byte(unit), 0o644); err != nil {
		return false, err
	}
	_, _, code, err := t.Runner.Run(ctx, "systemctl", "daemon-reload")
	if err != nil || code != 0 {
		return false, fmt.Errorf("daemon-reload: exit %d", code)
	}
	_, _, code, err = t.Runner.Run(ctx, "systemctl", "enable", "--now", "nimbus-thp.service")
	if err != nil || code != 0 {
		return false, fmt.Errorf("enable nimbus-thp: exit %d", code)
	}
	return false, nil
}

func (t *THP) readCurrent(ctx context.Context) (enabled, defrag string, err error) {
	en, err := afero.ReadFile(t.FS, "/sys/kernel/mm/transparent_hugepage/enabled")
	if err != nil {
		en = []byte("[never]")
	}
	def, err2 := afero.ReadFile(t.FS, "/sys/kernel/mm/transparent_hugepage/defrag")
	if err2 != nil {
		def = []byte("[never]")
	}
	return parseTHPVal(string(en)), parseTHPVal(string(def)), nil
}

func parseTHPVal(s string) string {
	if i := strings.Index(s, "["); i >= 0 {
		if j := strings.Index(s[i:], "]"); j > 0 {
			return s[i+1 : i+j]
		}
	}
	return strings.TrimSpace(s)
}

func thpUnitContent(enabled, defrag string) string {
	return fmt.Sprintf(`[Unit]
Description=Nimbus transparent huge pages
After=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -c 'echo %s > /sys/kernel/mm/transparent_hugepage/enabled && echo %s > /sys/kernel/mm/transparent_hugepage/defrag'

[Install]
WantedBy=multi-user.target
`, enabled, defrag)
}
