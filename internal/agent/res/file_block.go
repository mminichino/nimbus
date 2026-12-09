// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// FileBlockConfig is the with block for file.block.
type FileBlockConfig struct {
	Path    string `json:"path"`
	Marker  string `json:"marker"`
	Content string `json:"content,omitempty"`
	State   string `json:"state,omitempty"` // present|absent
}

// FileBlock manages a single marked block inside a file idempotently.
type FileBlock struct {
	Meta
	Cfg FileBlockConfig
	FS  afero.Fs
}

func (fb *FileBlock) Validate(_ facts.Facts) error {
	if strings.TrimSpace(fb.Cfg.Path) == "" {
		return fmt.Errorf("file.block: path required")
	}
	if strings.TrimSpace(fb.Cfg.Marker) == "" {
		return fmt.Errorf("file.block: marker required")
	}
	return nil
}

func (fb *FileBlock) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (fb *FileBlock) CheckApply(_ context.Context, _ facts.Facts, apply bool) (bool, error) {
	state := fb.Cfg.State
	if state == "" {
		state = "present"
	}
	beginLine := "# BEGIN " + fb.Cfg.Marker
	endLine := "# END " + fb.Cfg.Marker

	existing, err := afero.ReadFile(fb.FS, fb.Cfg.Path)
	fileExists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	cur := string(existing)

	var desired string
	if state == "absent" {
		if !fileExists {
			return true, nil
		}
		desired = removeMarkedBlock(cur, beginLine, endLine)
		if desired == cur {
			return true, nil
		}
	} else {
		blockBody := strings.TrimRight(fb.Cfg.Content, "\n")
		block := beginLine + "\n" + blockBody + "\n" + endLine + "\n"
		desired = upsertMarkedBlock(cur, beginLine, endLine, block)
		if fileExists && desired == cur {
			return true, nil
		}
	}

	if !apply {
		return false, nil
	}
	if dir := filepath.Dir(fb.Cfg.Path); dir != "" && dir != "." && dir != "/" {
		_ = fb.FS.MkdirAll(dir, 0o755)
	}
	tmp := fb.Cfg.Path + ".nimbus-tmp"
	if err := afero.WriteFile(fb.FS, tmp, []byte(desired), 0o644); err != nil {
		return false, err
	}
	return false, fb.FS.Rename(tmp, fb.Cfg.Path)
}

func upsertMarkedBlock(cur, beginLine, endLine, block string) string {
	startIdx := strings.Index(cur, beginLine)
	if startIdx >= 0 {
		rest := cur[startIdx:]
		endOffset := strings.Index(rest, endLine)
		if endOffset >= 0 {
			endIdx := startIdx + endOffset + len(endLine)
			if endIdx < len(cur) && cur[endIdx] == '\n' {
				endIdx++
			}
			return cur[:startIdx] + block + cur[endIdx:]
		}
	}
	if cur != "" && !strings.HasSuffix(cur, "\n") {
		cur += "\n"
	}
	return cur + block
}

func removeMarkedBlock(cur, beginLine, endLine string) string {
	startIdx := strings.Index(cur, beginLine)
	if startIdx < 0 {
		return cur
	}
	rest := cur[startIdx:]
	endOffset := strings.Index(rest, endLine)
	if endOffset < 0 {
		return cur
	}
	endIdx := startIdx + endOffset + len(endLine)
	if endIdx < len(cur) && cur[endIdx] == '\n' {
		endIdx++
	}
	return cur[:startIdx] + cur[endIdx:]
}
