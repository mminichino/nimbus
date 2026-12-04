// SPDX-License-Identifier: GPL-3.0-only

//go:build unix

package agent

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const defaultLockPath = "/var/lib/nimbus/agent.lock"

// RunLock is an exclusive flock on a lock file.
type RunLock struct {
	path string
	f    *os.File
}

// AcquireRunLock opens and locks the agent lock file.
func AcquireRunLock(path string) (*RunLock, error) {
	if path == "" {
		path = defaultLockPath
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another agent run is in progress (lock %s)", path)
	}
	return &RunLock{path: path, f: f}, nil
}

// Release unlocks and closes the lock file.
func (l *RunLock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	err := unix.Flock(int(l.f.Fd()), unix.LOCK_UN)
	_ = l.f.Close()
	l.f = nil
	return err
}
