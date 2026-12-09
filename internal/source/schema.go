// SPDX-License-Identifier: GPL-3.0-only

package source

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/spec"
)

const (
	APIVersion = "nimbus.dev/v1alpha2"
	KindSource = "Source"
)

// ItemKind identifies the directory category inside a source repository.
type ItemKind string

const (
	KindItemRecipe  ItemKind = "recipes"
	KindItemAction  ItemKind = "actions"
	KindItemProfile ItemKind = "profiles"
)

// SourceDoc is the declarative YAML document for kind: Source.
type SourceDoc struct {
	APIVersion string     `json:"apiVersion" yaml:"apiVersion"`
	Kind       string     `json:"kind" yaml:"kind"`
	Metadata   SourceMeta `json:"metadata" yaml:"metadata"`
	Spec       SourceSpec `json:"spec" yaml:"spec"`
}

// SourceMeta names a source.
type SourceMeta struct {
	Name string `json:"name" yaml:"name"`
}

// SourceAuth configures authentication for private Git repositories.
type SourceAuth struct {
	Token *spec.SecretBinding `json:"token,omitempty" yaml:"token,omitempty"`
}

// SourceSpec configures a Git or local directory source.
type SourceSpec struct {
	URL  string      `json:"url" yaml:"url"`
	Ref  string      `json:"ref,omitempty" yaml:"ref,omitempty"`
	Path string      `json:"path,omitempty" yaml:"path,omitempty"`
	Auth *SourceAuth `json:"auth,omitempty" yaml:"auth,omitempty"`
}

// SourceRecord is the persisted registered source with its pinned SHA.
type SourceRecord struct {
	Name      string      `json:"name" yaml:"name"`
	URL       string      `json:"url" yaml:"url"`
	Ref       string      `json:"ref,omitempty" yaml:"ref,omitempty"`
	Path      string      `json:"path,omitempty" yaml:"path,omitempty"`
	Auth      *SourceAuth `json:"auth,omitempty" yaml:"auth,omitempty"`
	Local     bool        `json:"local,omitempty" yaml:"local,omitempty"`
	PinnedSHA string      `json:"pinnedSHA,omitempty" yaml:"pinnedSHA,omitempty"`
	CacheDir  string      `json:"cacheDir,omitempty" yaml:"cacheDir,omitempty"`
	Order     int         `json:"order,omitempty" yaml:"order,omitempty"`
	UpdatedAt time.Time   `json:"updatedAt,omitempty" yaml:"updatedAt,omitempty"`
}

// SourceManifest is the optional nimbus-source.yaml at the root of a source repo.
type SourceManifest struct {
	Description      string `json:"description,omitempty" yaml:"description,omitempty"`
	MinNimbusVersion string `json:"minNimbusVersion,omitempty" yaml:"minNimbusVersion,omitempty"`
}

// ParsedRef represents a parsed recipe/action/profile reference.
type ParsedRef struct {
	LocalFile  string // non-empty when ref is a local file path (./... or /...)
	Source     string // optional source name before ':'
	Name       string // item name
	Constraint string // optional semver constraint after '@'
}

// ParseRef parses references like:
//   - ops:couchbase-server@^1.0
//   - ops:couchbase-server@1.0.0
//   - ops:couchbase-server
//   - couchbase-server@^1.0
//   - ./path/recipe.yaml
func ParseRef(raw string) ParsedRef {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "/") ||
		strings.HasSuffix(s, ".yaml") || strings.HasSuffix(s, ".yml") || strings.HasSuffix(s, ".json") {
		return ParsedRef{LocalFile: s}
	}
	var src, rest string
	if idx := strings.IndexByte(s, ':'); idx >= 0 {
		src = s[:idx]
		rest = s[idx+1:]
	} else {
		rest = s
	}
	name, constraint := rest, ""
	if idx := strings.IndexByte(rest, '@'); idx >= 0 {
		name = rest[:idx]
		constraint = rest[idx+1:]
	}
	return ParsedRef{Source: src, Name: name, Constraint: constraint}
}

// LoadSourceDoc parses a Source YAML file.
func LoadSourceDoc(data []byte) (SourceDoc, error) {
	var d SourceDoc
	if err := yaml.Unmarshal(data, &d); err != nil {
		return SourceDoc{}, err
	}
	if d.APIVersion != APIVersion {
		return SourceDoc{}, fmt.Errorf("unsupported apiVersion %q (want %s)", d.APIVersion, APIVersion)
	}
	if d.Kind != KindSource {
		return SourceDoc{}, fmt.Errorf("unsupported kind %q (want %s)", d.Kind, KindSource)
	}
	if strings.TrimSpace(d.Metadata.Name) == "" {
		return SourceDoc{}, fmt.Errorf("metadata.name is required")
	}
	if strings.TrimSpace(d.Spec.URL) == "" {
		return SourceDoc{}, fmt.Errorf("spec.url is required")
	}
	return d, nil
}

// ItemFileName returns the canonical filename for a source item kind.
func ItemFileName(kind ItemKind) string {
	switch kind {
	case KindItemRecipe:
		return "recipe.yaml"
	case KindItemAction:
		return "action.yaml"
	case KindItemProfile:
		return "profile.yaml"
	default:
		return "item.yaml"
	}
}

// IsLocalPath reports whether url refers to a local filesystem directory.
func IsLocalPath(u string) bool {
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") ||
		strings.HasPrefix(u, "ssh://") || strings.HasPrefix(u, "git@") ||
		strings.HasPrefix(u, "file://") {
		return false
	}
	return filepath.IsAbs(u) || strings.HasPrefix(u, "./") || strings.HasPrefix(u, "../") || !strings.Contains(u, "://")
}
