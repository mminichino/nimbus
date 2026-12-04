// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultDir returns the platform default state directory.
// Override with NIMBUS_STATE_DIR or --state-dir.
func DefaultDir() (string, error) {
	if v := os.Getenv("NIMBUS_STATE_DIR"); v != "" {
		return v, nil
	}
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		return filepath.Join(v, "nimbus", "state"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "nimbus", "state"), nil
	case "windows":
		base := os.Getenv("LocalAppData")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "nimbus", "state"), nil
	default:
		return filepath.Join(home, ".local", "share", "nimbus", "state"), nil
	}
}
