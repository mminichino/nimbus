// SPDX-License-Identifier: GPL-3.0-only

package source

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/state"
)

// ResolvedItem is an item loaded from a registered source.
type ResolvedItem struct {
	SourceName string
	SourceSHA  string
	Kind       ItemKind
	Name       string
	Version    string
	FilePath   string
	FilesDir   string
	Data       []byte
	Warning    string
}

// ListedItem summarizes one versioned item inside a source.
type ListedItem struct {
	Source  string   `json:"source" yaml:"source"`
	Kind    ItemKind `json:"kind" yaml:"kind"`
	Name    string   `json:"name" yaml:"name"`
	Version string   `json:"version" yaml:"version"`
}

// Manager manages registered sources, fetching, SHA pinning, and item resolution.
type Manager struct {
	Store      state.Store
	CacheRoot  string // defaults to ~/.nimbus/cache/sources
	HTTPClient *http.Client
	TokenFn    func(ctx context.Context, rec SourceRecord) string
}

// NewManager creates a source Manager backed by state.
func NewManager(s state.Store) *Manager {
	return &Manager{Store: s}
}

func (m *Manager) cacheRoot() (string, error) {
	if m.CacheRoot != "" {
		return m.CacheRoot, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".nimbus", "cache", "sources"), nil
}

// Add registers a new Git or local directory source and pins its current SHA.
func (m *Manager) Add(ctx context.Context, name, rawURL, ref, subPath string, auth *SourceAuth) (SourceRecord, error) {
	if strings.TrimSpace(name) == "" {
		return SourceRecord{}, fmt.Errorf("source name is required")
	}
	if strings.TrimSpace(rawURL) == "" {
		return SourceRecord{}, fmt.Errorf("source url is required")
	}
	existing, err := m.List(ctx)
	if err != nil {
		return SourceRecord{}, err
	}
	nextOrder := len(existing) + 1
	for _, ex := range existing {
		if ex.Name == name {
			nextOrder = ex.Order
		}
	}

	rec := SourceRecord{
		Name:      name,
		URL:       rawURL,
		Ref:       ref,
		Path:      subPath,
		Auth:      auth,
		Order:     nextOrder,
		UpdatedAt: time.Now().UTC(),
	}

	if IsLocalPath(rawURL) {
		abs, err := filepath.Abs(rawURL)
		if err != nil {
			return SourceRecord{}, err
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			return SourceRecord{}, fmt.Errorf("local source %q is not a directory", abs)
		}
		rec.Local = true
		rec.URL = abs
		rec.CacheDir = abs
	} else {
		if rec.Ref == "" {
			rec.Ref = "main"
		}
		sha, cacheDir, warn, err := m.fetchAndPin(ctx, rec)
		if err != nil {
			return SourceRecord{}, err
		}
		_ = warn
		rec.PinnedSHA = sha
		rec.CacheDir = cacheDir
	}

	var curRev uint64
	if _, rev, err := state.GetJSON[SourceRecord](ctx, m.Store, state.SourceKey(name)); err == nil {
		curRev = rev
	}
	if _, err := state.PutJSON(ctx, m.Store, state.SourceKey(name), rec, curRev); err != nil {
		return SourceRecord{}, err
	}
	return rec, nil
}

// Update re-resolves and re-pins an existing source (optionally switching ref).
func (m *Manager) Update(ctx context.Context, name, newRef string) (SourceRecord, string, error) {
	rec, rev, err := state.GetJSON[SourceRecord](ctx, m.Store, state.SourceKey(name))
	if err != nil {
		return SourceRecord{}, "", fmt.Errorf("source %q not found: %w", name, err)
	}
	if newRef != "" {
		rec.Ref = newRef
	}
	if rec.Local {
		rec.UpdatedAt = time.Now().UTC()
		_, err = state.PutJSON(ctx, m.Store, state.SourceKey(name), rec, rev)
		return rec, "", err
	}
	sha, cacheDir, warn, err := m.fetchAndPin(ctx, rec)
	if err != nil {
		return SourceRecord{}, "", err
	}
	rec.PinnedSHA = sha
	rec.CacheDir = cacheDir
	rec.UpdatedAt = time.Now().UTC()
	if _, err := state.PutJSON(ctx, m.Store, state.SourceKey(name), rec, rev); err != nil {
		return SourceRecord{}, warn, err
	}
	return rec, warn, nil
}

// Remove deletes a registered source.
func (m *Manager) Remove(ctx context.Context, name string) error {
	return m.Store.Delete(ctx, state.SourceKey(name), 0)
}

// Get loads a registered source by name.
func (m *Manager) Get(ctx context.Context, name string) (SourceRecord, error) {
	rec, _, err := state.GetJSON[SourceRecord](ctx, m.Store, state.SourceKey(name))
	return rec, err
}

// List returns all registered sources in registration order.
func (m *Manager) List(ctx context.Context) ([]SourceRecord, error) {
	items, err := m.Store.List(ctx, state.Key("source/"))
	if err != nil {
		return nil, err
	}
	out := make([]SourceRecord, 0, len(items))
	for _, it := range items {
		var rec SourceRecord
		if err := json.Unmarshal(it.Value, &rec); err != nil {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// ListItems lists all versioned items in a named source (optionally filtered by kind).
func (m *Manager) ListItems(ctx context.Context, sourceName string, kind ItemKind) ([]ListedItem, error) {
	rec, err := m.Get(ctx, sourceName)
	if err != nil {
		return nil, err
	}
	root := sourceContentRoot(rec)
	kinds := []ItemKind{KindItemRecipe, KindItemAction, KindItemProfile}
	if kind != "" {
		kinds = []ItemKind{kind}
	}
	var out []ListedItem
	for _, k := range kinds {
		kDir := filepath.Join(root, string(k))
		nameEntries, err := os.ReadDir(kDir)
		if err != nil {
			continue
		}
		for _, ne := range nameEntries {
			if !ne.IsDir() {
				continue
			}
			verEntries, err := os.ReadDir(filepath.Join(kDir, ne.Name()))
			if err != nil {
				continue
			}
			for _, ve := range verEntries {
				if !ve.IsDir() {
					continue
				}
				if _, err := os.Stat(filepath.Join(kDir, ne.Name(), ve.Name(), ItemFileName(k))); err != nil {
					continue
				}
				out = append(out, ListedItem{
					Source:  sourceName,
					Kind:    k,
					Name:    ne.Name(),
					Version: ve.Name(),
				})
			}
		}
	}
	return out, nil
}

// Resolve resolves a parsed reference for a given item kind from registered sources.
func (m *Manager) Resolve(ctx context.Context, ref ParsedRef, kind ItemKind) (ResolvedItem, error) {
	if ref.LocalFile != "" {
		data, err := os.ReadFile(ref.LocalFile)
		if err != nil {
			return ResolvedItem{}, err
		}
		return ResolvedItem{
			Kind:     kind,
			Name:     filepath.Base(ref.LocalFile),
			FilePath: ref.LocalFile,
			FilesDir: filepath.Join(filepath.Dir(ref.LocalFile), "files"),
			Data:     data,
		}, nil
	}

	if ref.Source != "" {
		rec, err := m.Get(ctx, ref.Source)
		if err != nil {
			return ResolvedItem{}, fmt.Errorf("source %q not found: %w", ref.Source, err)
		}
		item, err := resolveInSource(rec, kind, ref.Name, ref.Constraint)
		if err != nil {
			return ResolvedItem{}, err
		}
		if ref.Constraint == "" {
			item.Warning = fmt.Sprintf("unpinned reference %s:%s resolved to %s; pin with @^%s", ref.Source, ref.Name, item.Version, item.Version)
		}
		return item, nil
	}

	// No explicit source: search all registered sources; error if found in >1 source.
	sources, err := m.List(ctx)
	if err != nil {
		return ResolvedItem{}, err
	}
	var matches []ResolvedItem
	for _, rec := range sources {
		item, err := resolveInSource(rec, kind, ref.Name, ref.Constraint)
		if err == nil {
			matches = append(matches, item)
		}
	}
	if len(matches) == 0 {
		return ResolvedItem{}, fmt.Errorf("%s %q@%q not found in any registered source", kind, ref.Name, ref.Constraint)
	}
	if len(matches) > 1 {
		names := make([]string, 0, len(matches))
		for _, mm := range matches {
			names = append(names, mm.SourceName)
		}
		return ResolvedItem{}, fmt.Errorf("ambiguous reference %q: found in multiple sources (%s); qualify with <source>:%s",
			ref.Name, strings.Join(names, ", "), ref.Name)
	}
	return matches[0], nil
}

func resolveInSource(rec SourceRecord, kind ItemKind, name, constraint string) (ResolvedItem, error) {
	root := sourceContentRoot(rec)
	itemDir := filepath.Join(root, string(kind), name)
	entries, err := os.ReadDir(itemDir)
	if err != nil {
		return ResolvedItem{}, fmt.Errorf("%s %q not found in source %q", kind, name, rec.Name)
	}
	var versions []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(itemDir, e.Name(), ItemFileName(kind))); err == nil {
			versions = append(versions, e.Name())
		}
	}
	if len(versions) == 0 {
		return ResolvedItem{}, fmt.Errorf("%s %q has no versions in source %q", kind, name, rec.Name)
	}
	chosen, err := PickHighest(constraint, versions)
	if err != nil {
		return ResolvedItem{}, fmt.Errorf("%s %s:%s@%s: %w", kind, rec.Name, name, constraint, err)
	}
	verDir := filepath.Join(itemDir, chosen)
	fp := filepath.Join(verDir, ItemFileName(kind))
	data, err := os.ReadFile(fp)
	if err != nil {
		return ResolvedItem{}, err
	}
	return ResolvedItem{
		SourceName: rec.Name,
		SourceSHA:  rec.PinnedSHA,
		Kind:       kind,
		Name:       name,
		Version:    chosen,
		FilePath:   fp,
		FilesDir:   filepath.Join(verDir, "files"),
		Data:       data,
	}, nil
}

func sourceContentRoot(rec SourceRecord) string {
	base := rec.CacheDir
	if rec.Path != "" && rec.Path != "/" {
		return filepath.Join(base, strings.TrimPrefix(rec.Path, "/"))
	}
	return base
}

func (m *Manager) fetchAndPin(ctx context.Context, rec SourceRecord) (sha, cacheDir, warning string, err error) {
	host, owner, repo, isGitHub := parseRepoCoords(rec.URL)
	cacheRoot, err := m.cacheRoot()
	if err != nil {
		return "", "", "", err
	}

	if isGitHub {
		token := m.resolveToken(ctx, rec)
		sha, err = m.resolveGitHubSHA(ctx, owner, repo, rec.Ref, token)
		if err != nil {
			// Offline cache fallback if previously pinned SHA exists on disk.
			if rec.PinnedSHA != "" && rec.CacheDir != "" {
				if fi, serr := os.Stat(rec.CacheDir); serr == nil && fi.IsDir() {
					return rec.PinnedSHA, rec.CacheDir, fmt.Sprintf("source %q unreachable (%v); using cached SHA %s", rec.Name, err, rec.PinnedSHA), nil
				}
			}
			return "", "", "", fmt.Errorf("fetch source %q (%s): %w", rec.Name, rec.URL, err)
		}
		dest := filepath.Join(cacheRoot, host, owner, repo, sha)
		if fi, serr := os.Stat(dest); serr == nil && fi.IsDir() {
			return sha, dest, "", nil
		}
		if err := m.downloadGitHubTarball(ctx, owner, repo, sha, token, dest); err != nil {
			return "", "", "", fmt.Errorf("download source %q (%s): %w", rec.Name, rec.URL, err)
		}
		return sha, dest, "", nil
	}

	// Non-GitHub hosts (including file:// and local bare git repos): use git CLI.
	sha, err = gitResolveRef(ctx, rec.URL, rec.Ref)
	if err != nil {
		if rec.PinnedSHA != "" && rec.CacheDir != "" {
			if fi, serr := os.Stat(rec.CacheDir); serr == nil && fi.IsDir() {
				return rec.PinnedSHA, rec.CacheDir, fmt.Sprintf("source %q unreachable (%v); using cached SHA %s", rec.Name, err, rec.PinnedSHA), nil
			}
		}
		return "", "", "", fmt.Errorf("fetch source %q (%s): %w", rec.Name, rec.URL, err)
	}
	dest := filepath.Join(cacheRoot, host, owner, repo, sha)
	if fi, serr := os.Stat(dest); serr == nil && fi.IsDir() {
		return sha, dest, "", nil
	}
	if err := gitFetchToDir(ctx, rec.URL, sha, dest); err != nil {
		return "", "", "", fmt.Errorf("clone source %q (%s): %w", rec.Name, rec.URL, err)
	}
	return sha, dest, "", nil
}

func (m *Manager) resolveToken(ctx context.Context, rec SourceRecord) string {
	if m.TokenFn != nil {
		if tok := m.TokenFn(ctx, rec); tok != "" {
			return tok
		}
	}
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return tok
	}
	if out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

func (m *Manager) httpClient() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (m *Manager) resolveGitHubSHA(ctx context.Context, owner, repo, ref, token string) (string, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/commits/%s", owner, repo, url.PathEscape(ref))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github.sha")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := m.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, apiURL, strings.TrimSpace(string(body)))
	}
	return strings.TrimSpace(string(body)), nil
}

func (m *Manager) downloadGitHubTarball(ctx context.Context, owner, repo, sha, token, dest string) error {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/tarball/%s", owner, repo, sha)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := m.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, apiURL)
	}
	tmp := dest + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := extractTarGzStrip1(resp.Body, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func extractTarGzStrip1(r io.Reader, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		parts := strings.SplitN(filepath.ToSlash(filepath.Clean(hdr.Name)), "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		rel := filepath.Clean(parts[1])
		if strings.HasPrefix(rel, "..") {
			continue
		}
		target := filepath.Join(dest, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, io.LimitReader(tr, 50<<20)); err != nil {
				_ = f.Close()
				return err
			}
			_ = f.Close()
		}
	}
	return nil
}

func gitResolveRef(ctx context.Context, repoURL, ref string) (string, error) {
	if len(ref) == 40 && isHex(ref) {
		return ref, nil
	}
	out, err := exec.CommandContext(ctx, "git", "ls-remote", repoURL, ref).Output() //nolint:gosec // user-configured git source
	if err != nil {
		return "", fmt.Errorf("git ls-remote %s %s: %w", repoURL, ref, err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 1 && len(fields[0]) == 40 {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("ref %q not found in %s", ref, repoURL)
}

func gitFetchToDir(ctx context.Context, repoURL, sha, dest string) error {
	tmp := dest + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "git", "clone", "--no-checkout", repoURL, tmp).CombinedOutput(); err != nil { //nolint:gosec // user-configured git source
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("git clone: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", tmp, "checkout", sha).CombinedOutput(); err != nil { //nolint:gosec // user-configured git source
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("git checkout %s: %w: %s", sha, err, strings.TrimSpace(string(out)))
	}
	_ = os.RemoveAll(filepath.Join(tmp, ".git"))
	return os.Rename(tmp, dest)
}

func parseRepoCoords(rawURL string) (host, owner, repo string, isGitHub bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		clean := strings.TrimSuffix(filepath.Base(rawURL), ".git")
		return "local", "repo", clean, false
	}
	host = u.Hostname()
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 {
		owner = parts[0]
		repo = strings.TrimSuffix(parts[1], ".git")
	} else {
		owner = "repo"
		repo = strings.TrimSuffix(filepath.Base(u.Path), ".git")
	}
	isGitHub = strings.EqualFold(host, "github.com")
	return host, owner, repo, isGitHub
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
