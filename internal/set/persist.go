// SPDX-License-Identifier: GPL-3.0-only

package set

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
)

// Load reads a ResourceSet spec from state.
func Load(ctx context.Context, s state.Store, name string) (spec.ResourceSet, uint64, error) {
	item, err := s.Get(ctx, state.SetSpecKey(name))
	if state.IsNotFound(err) {
		return spec.ResourceSet{}, 0, errs.E(errs.ErrNotFound, "set %q", name)
	}
	if err != nil {
		return spec.ResourceSet{}, 0, err
	}
	var rs spec.ResourceSet
	if err := json.Unmarshal(item.Value, &rs); err != nil {
		return spec.ResourceSet{}, 0, err
	}
	return rs, item.Rev, nil
}

// Save writes a ResourceSet spec.
func Save(ctx context.Context, s state.Store, rs spec.ResourceSet, expectRev uint64) error {
	now := time.Now().UTC()
	if rs.CreatedAt.IsZero() {
		rs.CreatedAt = now
	}
	rs.UpdatedAt = now
	if rs.ID == "" {
		id, err := newID()
		if err != nil {
			return err
		}
		rs.ID = id
	}
	b, err := json.Marshal(rs)
	if err != nil {
		return err
	}
	_, err = s.Put(ctx, state.SetSpecKey(rs.Name), b, expectRev)
	if state.IsConflict(err) {
		return errs.E(errs.ErrConflict, "set %q was modified concurrently", rs.Name)
	}
	return err
}

// ListNames returns all set names in state.
func ListNames(ctx context.Context, s state.Store) ([]string, error) {
	items, err := s.List(ctx, "set/")
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	var names []string
	for _, it := range items {
		parts := strings.Split(string(it.Key), "/")
		if len(parts) < 3 || parts[2] != "spec" {
			continue
		}
		name := parts[1]
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	return names, nil
}

// Status loads set status or returns a default.
func Status(ctx context.Context, s state.Store, name string) (state.SetStatus, error) {
	item, err := s.Get(ctx, state.SetStatusKey(name))
	if state.IsNotFound(err) {
		return state.SetStatus{SchemaVersion: spec.SchemaVersion, Phase: "configured"}, nil
	}
	if err != nil {
		return state.SetStatus{}, err
	}
	var st state.SetStatus
	if err := json.Unmarshal(item.Value, &st); err != nil {
		return state.SetStatus{}, err
	}
	return st, nil
}

// SaveStatus writes initial status on create.
func SaveStatus(ctx context.Context, s state.Store, name string) error {
	st := state.SetStatus{SchemaVersion: spec.SchemaVersion, Phase: "configured"}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	item, err := s.Get(ctx, state.SetStatusKey(name))
	var expect uint64
	if state.IsNotFound(err) {
		expect = 0
	} else if err != nil {
		return err
	} else {
		expect = item.Rev
	}
	_, err = s.Put(ctx, state.SetStatusKey(name), b, expect)
	return err
}

// HasCloudResources reports whether live resource records exist.
func HasCloudResources(ctx context.Context, s state.Store, name string) (bool, error) {
	items, err := s.List(ctx, state.Key(fmt.Sprintf("set/%s/res/", name)))
	if err != nil {
		return false, err
	}
	for _, it := range items {
		var rec state.ResourceRecord
		if err := json.Unmarshal(it.Value, &rec); err != nil {
			continue
		}
		switch rec.Status {
		case state.StatusDeleted:
			continue
		default:
			return true, nil
		}
	}
	return false, nil
}

// Delete removes spec and status keys (not resource records).
func Delete(ctx context.Context, s state.Store, name string) error {
	if err := s.Delete(ctx, state.SetSpecKey(name), 0); err != nil && !state.IsNotFound(err) {
		return err
	}
	if err := s.Delete(ctx, state.SetStatusKey(name), 0); err != nil && !state.IsNotFound(err) {
		return err
	}
	return nil
}

// UsedCIDRs returns CIDR prefixes already allocated to sets in the same cloud+region.
func UsedCIDRs(ctx context.Context, s state.Store, cloud spec.Cloud, region string, skipName string) ([]netip.Prefix, error) {
	names, err := ListNames(ctx, s)
	if err != nil {
		return nil, err
	}
	var out []netip.Prefix
	for _, name := range names {
		if name == skipName {
			continue
		}
		rs, _, err := Load(ctx, s, name)
		if err != nil {
			continue
		}
		if rs.Cloud != cloud || rs.Region != region || rs.CIDR == "" {
			continue
		}
		p, err := netip.ParsePrefix(rs.CIDR)
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

// SSHFingerprintInUse reports if another set already uses this public key line.
func SSHFingerprintInUse(ctx context.Context, s state.Store, pubKey, skipName string) (string, bool, error) {
	pubKey = strings.TrimSpace(pubKey)
	if pubKey == "" {
		return "", false, nil
	}
	names, err := ListNames(ctx, s)
	if err != nil {
		return "", false, err
	}
	for _, name := range names {
		if name == skipName {
			continue
		}
		rs, _, err := Load(ctx, s, name)
		if err != nil {
			continue
		}
		if strings.TrimSpace(rs.SSHKey.PublicKey) == pubKey {
			return name, true, nil
		}
	}
	return "", false, nil
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var out [26]byte
	// Crockford base32-ish encoding of 16 bytes → 26 chars (ULID length).
	for i := 0; i < 26; i++ {
		idx := int(b[i%16]) % len(alphabet)
		out[i] = alphabet[idx]
	}
	return string(out[:]), nil
}
