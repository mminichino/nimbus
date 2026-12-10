// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// MountConfig is the with block for the native mount resource.
type MountConfig struct {
	Source    string `json:"source"`              // UUID=..., LABEL=..., /dev/..., or disk:<id>
	Path      string `json:"path"`                // absolute mountpoint path
	FSType    string `json:"fsType,omitempty"`    // ext4 | xfs | auto (default)
	Options   string `json:"options,omitempty"`   // default "defaults,nofail"
	Owner     string `json:"owner,omitempty"`     // optional user or user:group
	Mode      string `json:"mode,omitempty"`      // optional octal mode, e.g. "0755"
	State     string `json:"state,omitempty"`     // mounted (default) | unmounted | absent
	Optional  bool   `json:"optional,omitempty"`  // no-op if disk:<id> was skipped/optional
	FstabPath string `json:"fstabPath,omitempty"` // test override; default /etc/fstab
}

// Mount manages mountpoints and /etc/fstab entries idempotently.
type Mount struct {
	Meta
	Cfg    MountConfig
	Runner cmdrun.Runner
	FS     afero.Fs
}

func (m *Mount) Validate(_ facts.Facts) error {
	if strings.TrimSpace(m.Cfg.Path) == "" || !strings.HasPrefix(m.Cfg.Path, "/") {
		return fmt.Errorf("mount: path %q must be an absolute path", m.Cfg.Path)
	}
	st := m.state()
	if st != "mounted" && st != "unmounted" && st != "absent" {
		return fmt.Errorf("mount: state must be mounted, unmounted, or absent, got %q", st)
	}
	if st == "mounted" && strings.TrimSpace(m.Cfg.Source) == "" {
		return fmt.Errorf("mount: source is required when state=mounted")
	}
	if m.Cfg.Mode != "" {
		if _, err := strconv.ParseUint(m.Cfg.Mode, 8, 32); err != nil {
			return fmt.Errorf("mount: invalid mode %q: %w", m.Cfg.Mode, err)
		}
	}
	return nil
}

// AutoEdges links mount resources referencing "disk:<id>" to the corresponding disk resource.
func (m *Mount) AutoEdges(peers []peer.Info) []recipe.Ref {
	if !strings.HasPrefix(m.Cfg.Source, "disk:") {
		return nil
	}
	diskID := strings.TrimPrefix(m.Cfg.Source, "disk:")
	var refs []recipe.Ref
	for _, p := range peers {
		if p.Kind == "disk" && p.ID == diskID {
			refs = append(refs, recipe.Ref{Recipe: p.Recipe, ID: p.ID})
		}
	}
	return refs
}

func (m *Mount) state() string {
	if strings.TrimSpace(m.Cfg.State) == "" {
		return "mounted"
	}
	return strings.ToLower(strings.TrimSpace(m.Cfg.State))
}

func (m *Mount) fsType(f facts.Facts) string {
	if strings.TrimSpace(m.Cfg.FSType) != "" {
		return strings.TrimSpace(m.Cfg.FSType)
	}
	if strings.HasPrefix(m.Cfg.Source, "disk:") {
		diskID := strings.TrimPrefix(m.Cfg.Source, "disk:")
		if v, ok := f.Custom["disk."+diskID+".fstype"].(string); ok && v != "" {
			return v
		}
	}
	return "auto"
}

func (m *Mount) options() string {
	if strings.TrimSpace(m.Cfg.Options) == "" {
		return "defaults,nofail"
	}
	return strings.TrimSpace(m.Cfg.Options)
}

func (m *Mount) fstabPath() string {
	if strings.TrimSpace(m.Cfg.FstabPath) != "" {
		return m.Cfg.FstabPath
	}
	return "/etc/fstab"
}

func (m *Mount) resolveSource(f facts.Facts) (string, bool) {
	src := strings.TrimSpace(m.Cfg.Source)
	if !strings.HasPrefix(src, "disk:") {
		return src, src != ""
	}
	diskID := strings.TrimPrefix(src, "disk:")
	if uuid, ok := f.Custom["disk."+diskID+".uuid"].(string); ok && uuid != "" {
		return "UUID=" + uuid, true
	}
	if dev, ok := f.Custom["disk."+diskID+".device"].(string); ok && dev != "" {
		return dev, true
	}
	return "", false
}

func (m *Mount) CheckApply(ctx context.Context, f facts.Facts, apply bool) (bool, error) {
	if skip, _ := ContainerSkip(f, "mount"); skip {
		return true, nil
	}
	fs := m.FS
	if fs == nil {
		fs = afero.NewOsFs()
	}
	mp := path.Clean(m.Cfg.Path)
	st := m.state()
	mounted := m.isMounted(ctx, fs, mp)

	if st == "unmounted" || st == "absent" {
		fstabHas := m.fstabHasMountpoint(fs, mp)
		if !mounted && (st == "unmounted" || !fstabHas) {
			return true, nil
		}
		if !apply {
			return false, nil
		}
		if mounted {
			_, stderr, code, err := m.Runner.Run(ctx, "umount", mp)
			if err != nil || code != 0 {
				return false, fmt.Errorf("mount: umount %s failed (exit %d): %s %v", mp, code, strings.TrimSpace(stderr), err)
			}
		}
		if st == "absent" && fstabHas {
			if err := m.removeFstabEntry(fs, mp); err != nil {
				return false, err
			}
		}
		return false, nil
	}

	// state == "mounted"
	source, ok := m.resolveSource(f)
	if !ok {
		if m.Cfg.Optional {
			return true, nil
		}
		return false, fmt.Errorf("mount: could not resolve source %q (did disk resource run?)", m.Cfg.Source)
	}

	desiredLine := fmt.Sprintf("%s %s %s %s 0 2", source, mp, m.fsType(f), m.options())
	fstabOK := m.fstabMatches(fs, mp, desiredLine)

	if mounted && fstabOK {
		return true, nil
	}
	if !apply {
		return false, nil
	}

	mode := os.FileMode(0o755)
	if m.Cfg.Mode != "" {
		if parsed, err := strconv.ParseUint(m.Cfg.Mode, 8, 32); err == nil {
			mode = os.FileMode(parsed)
		}
	}
	if err := fs.MkdirAll(mp, mode); err != nil {
		return false, fmt.Errorf("mount: mkdir %s: %w", mp, err)
	}
	if !fstabOK {
		if err := m.upsertFstabEntry(fs, mp, desiredLine); err != nil {
			return false, err
		}
	}
	if !mounted {
		_, stderr, code, err := m.Runner.Run(ctx, "mount", mp)
		if err != nil || code != 0 {
			return false, fmt.Errorf("mount: mount %s failed (exit %d): %s %v", mp, code, strings.TrimSpace(stderr), err)
		}
	}
	if m.Cfg.Mode != "" {
		_ = fs.Chmod(mp, mode)
	}
	if m.Cfg.Owner != "" {
		_, stderr, code, err := m.Runner.Run(ctx, "chown", m.Cfg.Owner, mp)
		if err != nil || code != 0 {
			return false, fmt.Errorf("mount: chown %s %s failed (exit %d): %s %v", m.Cfg.Owner, mp, code, strings.TrimSpace(stderr), err)
		}
	}
	return false, nil
}

func (m *Mount) isMounted(ctx context.Context, fs afero.Fs, mp string) bool {
	if m.Runner != nil {
		_, _, code, err := m.Runner.Run(ctx, "mountpoint", "-q", mp)
		if err == nil && code == 0 {
			return true
		}
	}
	data, err := afero.ReadFile(fs, "/proc/mounts")
	if err != nil {
		return false
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && path.Clean(fields[1]) == mp {
			return true
		}
	}
	return false
}

func (m *Mount) fstabMatches(fs afero.Fs, mp, desiredLine string) bool {
	data, err := afero.ReadFile(fs, m.fstabPath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		fields := strings.Fields(trim)
		if len(fields) >= 2 && path.Clean(fields[1]) == mp {
			return strings.Join(fields, " ") == strings.Join(strings.Fields(desiredLine), " ")
		}
	}
	return false
}

func (m *Mount) fstabHasMountpoint(fs afero.Fs, mp string) bool {
	data, err := afero.ReadFile(fs, m.fstabPath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		fields := strings.Fields(trim)
		if len(fields) >= 2 && path.Clean(fields[1]) == mp {
			return true
		}
	}
	return false
}

func (m *Mount) upsertFstabEntry(fs afero.Fs, mp, desiredLine string) error {
	fstabFile := m.fstabPath()
	existing, _ := afero.ReadFile(fs, fstabFile)
	var lines []string
	replaced := false
	for _, line := range strings.Split(string(existing), "\n") {
		trim := strings.TrimSpace(line)
		if trim != "" && !strings.HasPrefix(trim, "#") {
			fields := strings.Fields(trim)
			if len(fields) >= 2 && path.Clean(fields[1]) == mp {
				if !replaced {
					lines = append(lines, desiredLine)
					replaced = true
				}
				continue
			}
		}
		lines = append(lines, line)
	}
	// Remove trailing empty line before appending if needed.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if !replaced {
		lines = append(lines, desiredLine)
	}
	out := strings.Join(lines, "\n") + "\n"
	if err := fs.MkdirAll(filepath.Dir(fstabFile), 0o755); err != nil {
		return err
	}
	return afero.WriteFile(fs, fstabFile, []byte(out), 0o644)
}

func (m *Mount) removeFstabEntry(fs afero.Fs, mp string) error {
	fstabFile := m.fstabPath()
	existing, err := afero.ReadFile(fs, fstabFile)
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(string(existing), "\n") {
		trim := strings.TrimSpace(line)
		if trim != "" && !strings.HasPrefix(trim, "#") {
			fields := strings.Fields(trim)
			if len(fields) >= 2 && path.Clean(fields[1]) == mp {
				continue
			}
		}
		lines = append(lines, line)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	out := ""
	if len(lines) > 0 {
		out = strings.Join(lines, "\n") + "\n"
	}
	return afero.WriteFile(fs, fstabFile, []byte(out), 0o644)
}
