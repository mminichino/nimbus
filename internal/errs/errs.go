// SPDX-License-Identifier: GPL-3.0-only

package errs

import (
	"errors"
	"fmt"
)

// Stable exit codes for scripting.
const (
	ExitOK             = 0
	ExitUserInput      = 2
	ExitNotFound       = 3
	ExitConflict       = 4
	ExitCloudTransient = 10
	ExitCloudPermanent = 11
	ExitQuota          = 12
	ExitAuth           = 13
	ExitInternal       = 1
)

var (
	ErrUserInput      = errors.New("user input error")
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("conflict")
	ErrCloudTransient = errors.New("transient cloud error")
	ErrCloudPermanent = errors.New("permanent cloud error")
	ErrQuota          = errors.New("quota exceeded")
	ErrAuth           = errors.New("authentication error")
)

// E wraps a sentinel with a message.
func E(sentinel error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", sentinel, fmt.Sprintf(format, args...))
}

// ExitCode maps an error to a documented exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	switch {
	case errors.Is(err, ErrUserInput):
		return ExitUserInput
	case errors.Is(err, ErrNotFound):
		return ExitNotFound
	case errors.Is(err, ErrConflict):
		return ExitConflict
	case errors.Is(err, ErrCloudTransient):
		return ExitCloudTransient
	case errors.Is(err, ErrCloudPermanent):
		return ExitCloudPermanent
	case errors.Is(err, ErrQuota):
		return ExitQuota
	case errors.Is(err, ErrAuth):
		return ExitAuth
	default:
		return ExitInternal
	}
}
