// SPDX-License-Identifier: GPL-3.0-only

package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/state"
)

// Source marks where a profile was loaded from.
type Source string

const (
	SourceBuiltin Source = "builtin"
	SourceCustom  Source = "custom"
)

// ListedProfile is a summary row for list output.
type ListedProfile struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Source      Source `json:"source" yaml:"source"`
}

// SourceResolver resolves a profile reference from registered sources or local files.
type SourceResolver func(ctx context.Context, ref string) ([]byte, error)

// Store loads built-in and state-backed profiles, with optional external source resolution.
type Store struct {
	s              state.Store
	sourceResolver SourceResolver
}

// NewStore creates a profile store backed by state.
func NewStore(s state.Store) *Store {
	return &Store{s: s}
}

// WithSourceResolver attaches a fallback resolver for registered sources and local files.
func (st *Store) WithSourceResolver(fn SourceResolver) *Store {
	st.sourceResolver = fn
	return st
}

// Get returns a profile by name (built-ins, state store, then registered sources).
func (st *Store) Get(ctx context.Context, name string) (Profile, Source, error) {
	isLocal := strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/")
	hasSource := !isLocal && strings.Contains(name, ":")
	if !isLocal && !hasSource {
		if IsBuiltin(name) {
			p, err := LoadBuiltin(name)
			return p, SourceBuiltin, err
		}
		it, err := st.s.Get(ctx, state.ProfileKey(name))
		if err == nil {
			var p Profile
			if err := json.Unmarshal(it.Value, &p); err != nil {
				return Profile{}, "", err
			}
			return p, SourceCustom, nil
		}
		if !state.IsNotFound(err) {
			return Profile{}, "", err
		}
	}
	if st.sourceResolver != nil {
		data, err := st.sourceResolver(ctx, name)
		if err != nil {
			return Profile{}, "", err
		}
		p, err := LoadProfile(data)
		if err != nil {
			return Profile{}, "", err
		}
		return p, SourceCustom, nil
	}
	return Profile{}, "", fmt.Errorf("profile %q not found", name)
}

// List returns built-in and custom profiles.
func (st *Store) List(ctx context.Context) ([]ListedProfile, error) {
	builtin, err := ListBuiltinNames()
	if err != nil {
		return nil, err
	}
	out := make([]ListedProfile, 0, len(builtin))
	for _, n := range builtin {
		p, err := LoadBuiltin(n)
		if err != nil {
			return nil, err
		}
		out = append(out, ListedProfile{Name: n, Description: p.Metadata.Description, Source: SourceBuiltin})
	}
	items, err := st.s.List(ctx, state.Key("profile/"))
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	for _, n := range builtin {
		seen[n] = struct{}{}
	}
	for _, it := range items {
		name := strings.TrimPrefix(string(it.Key), "profile/")
		if name == "" || strings.Contains(name, "/") {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		var p Profile
		if err := json.Unmarshal(it.Value, &p); err != nil {
			continue
		}
		out = append(out, ListedProfile{Name: name, Description: p.Metadata.Description, Source: SourceCustom})
	}
	return out, nil
}

// Import validates and stores a profile (custom names only).
func (st *Store) Import(ctx context.Context, data []byte, update bool) (Profile, error) {
	p, err := LoadProfile(data)
	if err != nil {
		return Profile{}, err
	}
	if err := ValidateProfile(p); err != nil {
		return Profile{}, errs.E(errs.ErrUserInput, "%v", err)
	}
	name := p.Metadata.Name
	if IsBuiltin(name) {
		return Profile{}, errs.E(errs.ErrUserInput, "cannot import over built-in profile %q", name)
	}
	it, err := st.s.Get(ctx, state.ProfileKey(name))
	exists := err == nil
	if err != nil && !state.IsNotFound(err) {
		return Profile{}, err
	}
	if exists && !update {
		return Profile{}, errs.E(errs.ErrUserInput, "profile %q already exists (use --update)", name)
	}
	var rev uint64
	if exists {
		rev = it.Rev
	}
	_, err = state.PutJSON(ctx, st.s, state.ProfileKey(name), p, rev)
	if err != nil {
		return Profile{}, err
	}
	return p, nil
}

// Export encodes a profile as YAML.
func (st *Store) Export(ctx context.Context, name string) ([]byte, error) {
	p, _, err := st.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(p)
}

// Delete removes a custom profile.
func (st *Store) Delete(ctx context.Context, name string) error {
	if IsBuiltin(name) {
		return errs.E(errs.ErrUserInput, "cannot delete built-in profile %q", name)
	}
	if err := st.s.Delete(ctx, state.ProfileKey(name), 0); err != nil && !state.IsNotFound(err) {
		return err
	}
	return nil
}

// MarshalYAML re-export helper for tests.
func MarshalYAML(p Profile) ([]byte, error) {
	data, err := yaml.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("marshal profile: %w", err)
	}
	return data, nil
}
