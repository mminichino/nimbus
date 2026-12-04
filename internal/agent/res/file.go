// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/recipe"
)

// FileConfig is the with block for file/directory resources.
type FileConfig struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	State   string `json:"state,omitempty"` // present|absent
	Mode    string `json:"mode,omitempty"`
}

// File ensures file content and presence.
type File struct {
	Meta
	Cfg    FileConfig
	FS     afero.Fs
	Runner cmdrun.Runner
}

func (f *File) Validate(_ facts.Facts) error {
	if f.Cfg.Path == "" {
		return fmt.Errorf("file: path required")
	}
	return nil
}

func (f *File) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (f *File) CheckApply(ctx context.Context, fac facts.Facts, apply bool) (bool, error) {
	_ = ctx
	_ = fac
	state := f.Cfg.State
	if state == "" {
		state = "present"
	}
	if state == "absent" {
		_, err := f.FS.Stat(f.Cfg.Path)
		if os.IsNotExist(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if !apply {
			return false, nil
		}
		return false, f.FS.Remove(f.Cfg.Path)
	}
	cur, err := afero.ReadFile(f.FS, f.Cfg.Path)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, err
		}
		if !apply {
			return false, nil
		}
		return false, f.writeAtomic(f.Cfg.Content)
	}
	if sha256Hex(cur) == sha256Hex([]byte(f.Cfg.Content)) {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	return false, f.writeAtomic(f.Cfg.Content)
}

func (f *File) writeAtomic(content string) error {
	tmp := f.Cfg.Path + ".nimbus-tmp"
	if err := afero.WriteFile(f.FS, tmp, []byte(content), 0o644); err != nil {
		return err
	}
	if f.Cfg.Mode != "" {
		// Mode parsing skipped in v1 slice; default 0644.
	}
	return f.FS.Rename(tmp, f.Cfg.Path)
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Directory ensures a directory exists.
type Directory struct {
	Meta
	Cfg FileConfig
	FS  afero.Fs
}

func (d *Directory) Validate(_ facts.Facts) error {
	if d.Cfg.Path == "" {
		return fmt.Errorf("directory: path required")
	}
	return nil
}

func (d *Directory) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (d *Directory) CheckApply(ctx context.Context, _ facts.Facts, apply bool) (bool, error) {
	_ = ctx
	state := d.Cfg.State
	if state == "" {
		state = "present"
	}
	if state == "absent" {
		_, err := d.FS.Stat(d.Cfg.Path)
		if os.IsNotExist(err) {
			return true, nil
		}
		if !apply {
			return false, nil
		}
		return false, d.FS.RemoveAll(d.Cfg.Path)
	}
	if _, err := d.FS.Stat(d.Cfg.Path); err == nil {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	return false, d.FS.MkdirAll(d.Cfg.Path, 0o755)
}