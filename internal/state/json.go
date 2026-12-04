// SPDX-License-Identifier: GPL-3.0-only
package state

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func GetJSON[T any](ctx context.Context, s Store, key Key) (v T, rev uint64, err error) {
	it, err := s.Get(ctx, key)
	if err != nil {
		return v, 0, err
	}
	if err := json.Unmarshal(it.Value, &v); err != nil {
		return v, 0, fmt.Errorf("decode %s: %w", key, err)
	}
	return v, it.Rev, nil
}

func PutJSON(ctx context.Context, s Store, key Key, v any, expectRev uint64) (uint64, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	return s.Put(ctx, key, raw, expectRev)
}

func ListResourceRecords(ctx context.Context, s Store, setName string) ([]ResourceRecord, error) {
	items, err := s.List(ctx, Key("set/"+setName+"/res/"))
	if err != nil {
		return nil, err
	}
	var out []ResourceRecord
	for _, it := range items {
		var rec ResourceRecord
		if err := json.Unmarshal(it.Value, &rec); err != nil {
			return nil, fmt.Errorf("decode %s: %w", it.Key, err)
		}
		out = append(out, rec)
	}
	return out, nil
}

func ResKeyFor(setName, kind, logicalID string) Key {
	id := logicalID
	if prefix := kind + "/"; strings.HasPrefix(logicalID, prefix) {
		id = strings.TrimPrefix(logicalID, prefix)
	}
	return SetResKey(setName, kind, id)
}
