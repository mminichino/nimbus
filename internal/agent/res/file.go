// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// FileConfig is the with block for file/directory resources.
type FileConfig struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Source  string `json:"source,omitempty"`
	State   string `json:"state,omitempty"` // present|absent
	Mode    string `json:"mode,omitempty"`
}

// File ensures file content and presence.
type File struct {
	Meta
	Cfg         FileConfig
	FS          afero.Fs
	Runner      cmdrun.Runner
	BundleFiles map[string][]byte
}

func (f *File) Validate(_ facts.Facts) error {
	if f.Cfg.Path == "" {
		return fmt.Errorf("file: path required")
	}
	if f.Cfg.Mode != "" {
		if _, err := parseFileMode(f.Cfg.Mode); err != nil {
			return fmt.Errorf("file: invalid mode %q: %w", f.Cfg.Mode, err)
		}
	}
	return nil
}

func (f *File) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (f *File) desiredContent() ([]byte, error) {
	if f.Cfg.Source != "" {
		if data, ok := f.BundleFiles[f.Cfg.Source]; ok {
			return data, nil
		}
		return nil, fmt.Errorf("file: source %q not found in bundle files", f.Cfg.Source)
	}
	return []byte(f.Cfg.Content), nil
}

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
	want, err := f.desiredContent()
	if err != nil {
		return false, err
	}
	cur, err := afero.ReadFile(f.FS, f.Cfg.Path)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, err
		}
		if !apply {
			return false, nil
		}
		return false, f.writeAtomic(want)
	}
	if sha256Hex(cur) == sha256Hex(want) {
		return true, nil
	}
	if !apply {
		return false, nil
	}
	return false, f.writeAtomic(want)
}

func (f *File) writeAtomic(content []byte) error {
	mode := os.FileMode(0o644)
	if f.Cfg.Mode != "" {
		if parsed, err := parseFileMode(f.Cfg.Mode); err == nil {
			mode = parsed
		}
	}
	if dir := filepath.Dir(f.Cfg.Path); dir != "" && dir != "." && dir != "/" {
		_ = f.FS.MkdirAll(dir, 0o755)
	}
	tmp := f.Cfg.Path + ".nimbus-tmp"
	if err := afero.WriteFile(f.FS, tmp, content, mode); err != nil {
		return err
	}
	_ = f.FS.Chmod(tmp, mode)
	return f.FS.Rename(tmp, f.Cfg.Path)
}

func parseFileMode(s string) (os.FileMode, error) {
	v, err := strconv.ParseUint(s, 8, 32)
	if err != nil {
		return 0, err
	}
	return os.FileMode(v), nil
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
	mode := os.FileMode(0o755)
	if d.Cfg.Mode != "" {
		if parsed, err := parseFileMode(d.Cfg.Mode); err == nil {
			mode = parsed
		}
	}
	return false, d.FS.MkdirAll(d.Cfg.Path, mode)
}
