// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/afero"

	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// DownloadExtract configures archive extraction for a download resource.
type DownloadExtract struct {
	Files []string `json:"files,omitempty"`
	Strip int      `json:"strip,omitempty"`
}

// DownloadConfig is the with block for download.
type DownloadConfig struct {
	URL     string            `json:"url"`
	Dest    string            `json:"dest"`
	SHA256  string            `json:"sha256,omitempty"`
	Mode    string            `json:"mode,omitempty"`
	Extract *DownloadExtract  `json:"extract,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type downloadState struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Dest   string `json:"dest"`
}

// Download fetches an artifact over HTTP(S) and optionally verifies and unpacks it.
type Download struct {
	Meta
	Cfg        DownloadConfig
	FS         afero.Fs
	HTTPClient *http.Client
	StateDir   string
}

func (d *Download) Validate(_ facts.Facts) error {
	if strings.TrimSpace(d.Cfg.URL) == "" {
		return fmt.Errorf("download: url required")
	}
	if strings.TrimSpace(d.Cfg.Dest) == "" {
		return fmt.Errorf("download: dest required")
	}
	if d.Cfg.Mode != "" {
		if _, err := parseFileMode(d.Cfg.Mode); err != nil {
			return fmt.Errorf("download: invalid mode %q: %w", d.Cfg.Mode, err)
		}
	}
	return nil
}

func (d *Download) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (d *Download) stateFilePath() string {
	dir := d.StateDir
	if dir == "" {
		dir = "/var/lib/nimbus/state/downloads"
	}
	key := sha256Hex([]byte(d.RecipeName + "/" + d.ResID + ":" + d.Cfg.Dest))
	return filepath.Join(dir, key+".json")
}

func (d *Download) CheckApply(ctx context.Context, _ facts.Facts, apply bool) (bool, error) {
	if st, err := d.readState(); err == nil {
		if st.URL == d.Cfg.URL && (d.Cfg.SHA256 == "" || strings.EqualFold(st.SHA256, d.Cfg.SHA256)) {
			if d.outputsExist() {
				return true, nil
			}
		}
	}
	if !apply {
		return false, nil
	}

	client := d.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.Cfg.URL, nil)
	if err != nil {
		return false, fmt.Errorf("download: build request: %w", err)
	}
	for k, v := range d.Cfg.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("download %s: %w", d.Cfg.URL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("download %s: HTTP %d", d.Cfg.URL, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("download %s: read body: %w", d.Cfg.URL, err)
	}

	sum := sha256.Sum256(data)
	actualSHA := hex.EncodeToString(sum[:])
	if d.Cfg.SHA256 != "" && !strings.EqualFold(actualSHA, d.Cfg.SHA256) {
		return false, fmt.Errorf("download %s: sha256 mismatch (got %s, want %s)", d.Cfg.URL, actualSHA, d.Cfg.SHA256)
	}

	mode := os.FileMode(0o644)
	if d.Cfg.Mode != "" {
		if parsed, err := parseFileMode(d.Cfg.Mode); err == nil {
			mode = parsed
		}
	}

	if d.Cfg.Extract != nil {
		if err := d.extractTarGz(data, mode); err != nil {
			return false, err
		}
	} else {
		if dir := filepath.Dir(d.Cfg.Dest); dir != "" && dir != "." && dir != "/" {
			if err := d.FS.MkdirAll(dir, 0o755); err != nil {
				return false, err
			}
		}
		tmp := d.Cfg.Dest + ".nimbus-tmp"
		if err := afero.WriteFile(d.FS, tmp, data, mode); err != nil {
			return false, err
		}
		_ = d.FS.Chmod(tmp, mode)
		if err := d.FS.Rename(tmp, d.Cfg.Dest); err != nil {
			return false, err
		}
	}

	if err := d.writeState(downloadState{URL: d.Cfg.URL, SHA256: actualSHA, Dest: d.Cfg.Dest}); err != nil {
		return false, err
	}
	return false, nil
}

func (d *Download) outputsExist() bool {
	if d.Cfg.Extract != nil && len(d.Cfg.Extract.Files) > 0 {
		for _, f := range d.Cfg.Extract.Files {
			if _, err := d.FS.Stat(filepath.Join(d.Cfg.Dest, filepath.Base(f))); err != nil {
				return false
			}
		}
		return true
	}
	_, err := d.FS.Stat(d.Cfg.Dest)
	return err == nil
}

func (d *Download) extractTarGz(data []byte, mode os.FileMode) error {
	if err := d.FS.MkdirAll(d.Cfg.Dest, 0o755); err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("download: gzip reader: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)

	want := map[string]bool{}
	for _, f := range d.Cfg.Extract.Files {
		want[filepath.Clean(f)] = true
	}

	extracted := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("download: tar read: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		rel := stripComponents(filepath.Clean(hdr.Name), d.Cfg.Extract.Strip)
		if rel == "" || strings.HasPrefix(rel, "..") {
			continue
		}
		if len(want) > 0 && !want[rel] && !want[filepath.Base(rel)] {
			continue
		}
		targetRel := rel
		if len(want) > 0 && want[filepath.Base(rel)] {
			targetRel = filepath.Base(rel)
		}
		target := filepath.Join(d.Cfg.Dest, targetRel)
		if err := d.FS.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		fileMode := mode
		if d.Cfg.Mode == "" && hdr.Mode != 0 {
			fileMode = os.FileMode(hdr.Mode)
		}
		tmp := target + ".nimbus-tmp"
		if err := afero.WriteFile(d.FS, tmp, content, fileMode); err != nil {
			return err
		}
		_ = d.FS.Chmod(tmp, fileMode)
		if err := d.FS.Rename(tmp, target); err != nil {
			return err
		}
		extracted++
	}
	if len(want) > 0 && extracted == 0 {
		return fmt.Errorf("download: none of requested extract.files %v found in archive", d.Cfg.Extract.Files)
	}
	return nil
}

func stripComponents(path string, strip int) string {
	if strip <= 0 {
		return path
	}
	parts := strings.Split(filepath.ToSlash(path), "/")
	if len(parts) <= strip {
		return ""
	}
	return filepath.Join(parts[strip:]...)
}

func (d *Download) readState() (downloadState, error) {
	b, err := afero.ReadFile(d.FS, d.stateFilePath())
	if err != nil {
		return downloadState{}, err
	}
	var st downloadState
	if err := json.Unmarshal(b, &st); err != nil {
		return downloadState{}, err
	}
	return st, nil
}

func (d *Download) writeState(st downloadState) error {
	p := d.stateFilePath()
	if err := d.FS.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return afero.WriteFile(d.FS, p, b, 0o644)
}
