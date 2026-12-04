// SPDX-License-Identifier: GPL-3.0-only

//go:build windows

package agent

import (
	"fmt"
	"os"
	"path/filepath"
)

const defaultLockPath = `C:\ProgramData\nimbus\agent.lock`

// RunLock is a best-effort exclusive lock for Windows builds/tests.
// The agent targets linux/amd64 in v1; this exists so the module compiles on Windows CI.
type RunLock struct {
	path string
	f    *os.File
}

// AcquireRunLock opens the lock file (Windows exclusive share mode via OpenFile).
func AcquireRunLock(path string) (*RunLock, error) {
	if path == "" {
		path = defaultLockPath
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("agent lock %s: %w", path, err)
	}
	return &RunLock{path: path, f: f}, nil
}

// Release closes the lock file.
func (l *RunLock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
