// SPDX-License-Identifier: GPL-3.0-only

package errs_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/errs"
)

func TestExitCode(t *testing.T) {
	t.Parallel()
	require.Equal(t, errs.ExitOK, errs.ExitCode(nil))
	require.Equal(t, errs.ExitUserInput, errs.ExitCode(errs.E(errs.ErrUserInput, "bad name")))
	require.Equal(t, errs.ExitNotFound, errs.ExitCode(errs.E(errs.ErrNotFound, "missing")))
	require.Equal(t, errs.ExitConflict, errs.ExitCode(errs.E(errs.ErrConflict, "cas")))
	require.Equal(t, errs.ExitCloudTransient, errs.ExitCode(errs.E(errs.ErrCloudTransient, "retry")))
	require.Equal(t, errs.ExitCloudPermanent, errs.ExitCode(errs.E(errs.ErrCloudPermanent, "denied")))
	require.Equal(t, errs.ExitQuota, errs.ExitCode(errs.E(errs.ErrQuota, "limit")))
	require.Equal(t, errs.ExitAuth, errs.ExitCode(errs.E(errs.ErrAuth, "login")))
	require.Equal(t, errs.ExitInternal, errs.ExitCode(errors.New("other")))
}
