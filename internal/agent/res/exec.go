// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// ExecConfig is the with block for exec.
type ExecConfig struct {
	Command string `json:"command"`
	Creates string `json:"creates,omitempty"`
	Unless  string `json:"unless,omitempty"`
	OnlyIf  string `json:"onlyIf,omitempty"`
}

// Exec runs a guarded shell command.
type Exec struct {
	Meta
	Cfg    ExecConfig
	Runner cmdrun.Runner
	FS     afero.Fs
}

func (e *Exec) Validate(_ facts.Facts) error {
	if strings.TrimSpace(e.Cfg.Command) == "" {
		return fmt.Errorf("exec: command required")
	}
	return nil
}

func (e *Exec) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (e *Exec) CheckApply(ctx context.Context, _ facts.Facts, apply bool) (bool, error) {
	if e.Cfg.Creates != "" {
		if _, err := e.FS.Stat(e.Cfg.Creates); err == nil {
			return true, nil
		}
	}
	if e.Cfg.Unless != "" {
		_, _, code, err := e.Runner.Run(ctx, "sh", "-c", e.Cfg.Unless)
		if err != nil {
			return false, err
		}
		if code == 0 {
			return true, nil
		}
	}
	if e.Cfg.OnlyIf != "" {
		_, _, code, err := e.Runner.Run(ctx, "sh", "-c", e.Cfg.OnlyIf)
		if err != nil {
			return false, err
		}
		if code != 0 {
			return true, nil
		}
	}
	if !apply {
		return false, nil
	}
	_, stderr, code, err := e.Runner.Run(ctx, "sh", "-c", e.Cfg.Command)
	if err != nil {
		return false, err
	}
	if code != 0 {
		return false, fmt.Errorf("exec failed (exit %d): %s", code, strings.TrimSpace(stderr))
	}
	return false, nil
}

// GuardFileExists helper for tests.
func GuardFileExists(fs afero.Fs, path string) bool {
	_, err := fs.Stat(path)
	return err == nil && !os.IsNotExist(err)
}
