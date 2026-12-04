// SPDX-License-Identifier: GPL-3.0-only

package profile

import (
	"fmt"
	"io/fs"
	"strings"

	"github.com/mminichino/nimbus/profiles"
)

var builtinNames = map[string]struct{}{
	"base": {}, "none": {}, "general-app": {}, "general-db": {},
}

// IsBuiltin reports whether name is a reserved built-in profile.
func IsBuiltin(name string) bool {
	_, ok := builtinNames[name]
	return ok
}

// LoadBuiltin returns an embedded profile by metadata name.
func LoadBuiltin(name string) (Profile, error) {
	name = strings.TrimSuffix(name, ".yaml")
	path := name + ".yaml"
	data, err := profiles.FS.ReadFile(path)
	if err != nil {
		return Profile{}, fmt.Errorf("builtin profile %q: %w", name, err)
	}
	p, err := LoadProfile(data)
	if err != nil {
		return Profile{}, err
	}
	return p, nil
}

// ListBuiltinNames returns embedded profile names.
func ListBuiltinNames() ([]string, error) {
	var names []string
	err := fs.WalkDir(profiles.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".yaml") {
			return nil
		}
		base := strings.TrimSuffix(path, ".yaml")
		names = append(names, base)
		return nil
	})
	return names, err
}
