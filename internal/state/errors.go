// SPDX-License-Identifier: GPL-3.0-only

package state

import (
	"errors"

	"github.com/mminichino/nimbus/internal/errs"
)

var (
	// ErrNotFound is returned when a key is missing.
	ErrNotFound = errs.ErrNotFound
	// ErrConflict is returned on CAS mismatch.
	ErrConflict = errs.ErrConflict
	// ErrLocked indicates another nimbus process holds the DB lock.
	ErrLocked = errs.E(errs.ErrConflict, "another nimbus command is running")
)

// IsNotFound reports whether err is a missing-key error.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

// IsConflict reports whether err is a CAS conflict.
func IsConflict(err error) bool {
	return errors.Is(err, ErrConflict)
}
