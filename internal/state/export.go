// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ExportBundle is the JSON document stored inside the tarball.
type ExportBundle struct {
	ExportedAt    time.Time    `json:"exportedAt"`
	SchemaVersion int          `json:"schemaVersion"`
	Items         []ExportItem `json:"items"`
}

// ExportItem is one key/value in an export.
type ExportItem struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	Rev   uint64          `json:"rev"`
}

// Export writes a gzip JSON tarball of the entire store to path.
func Export(ctx context.Context, s Store, path string) error {
	items, err := s.List(ctx, "")
	if err != nil {
		return err
	}
	bundle := ExportBundle{
		ExportedAt:    time.Now().UTC(),
		SchemaVersion: CurrentSchema,
		Items:         make([]ExportItem, 0, len(items)),
	}
	for _, it := range items {
		bundle.Items = append(bundle.Items, ExportItem{
			Key:   string(it.Key),
			Value: json.RawMessage(it.Value),
			Rev:   it.Rev,
		})
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck

	gz := gzip.NewWriter(f)
	defer gz.Close() //nolint:errcheck
	tw := tar.NewWriter(gz)
	defer tw.Close() //nolint:errcheck

	hdr := &tar.Header{
		Name:    "nimbus-state.json",
		Mode:    0o644,
		Size:    int64(len(raw)),
		ModTime: time.Now().UTC(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = tw.Write(raw)
	return err
}

// Import reads a gzip JSON tarball and upserts keys into the store.
// Existing keys are overwritten using their current revision (or created).
func Import(ctx context.Context, s Store, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close() //nolint:errcheck
	tr := tar.NewReader(gz)

	var raw []byte
	for {
		hdr, err := tr.Next()
		if errorsIsEOF(err) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.FileInfo().IsDir() {
			continue
		}
		if !strings.HasSuffix(hdr.Name, ".json") {
			continue
		}
		raw, err = io.ReadAll(tr)
		if err != nil {
			return err
		}
		break
	}
	if len(raw) == 0 {
		return fmt.Errorf("import archive contained no json document")
	}
	var bundle ExportBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return err
	}
	for _, it := range bundle.Items {
		key := Key(it.Key)
		cur, err := s.Get(ctx, key)
		var expect uint64
		switch {
		case IsNotFound(err):
			expect = 0
		case err != nil:
			return err
		default:
			expect = cur.Rev
		}
		if _, err := s.Put(ctx, key, []byte(it.Value), expect); err != nil {
			return fmt.Errorf("import %s: %w", key, err)
		}
	}
	return nil
}

func errorsIsEOF(err error) bool {
	return err == io.EOF
}
