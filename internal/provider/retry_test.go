// SPDX-License-Identifier: GPL-3.0-only

package provider_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/provider"
)

func TestWithRetryThrottle(t *testing.T) {
	t.Parallel()
	n := 0
	err := provider.WithRetry(context.Background(), provider.RetryOptions{MaxAttempts: 3, Base: time.Millisecond, Max: 5 * time.Millisecond}, func(ctx context.Context) error {
		n++
		if n < 3 {
			return errors.New("Throttling: Rate exceeded")
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 3, n)
}

func TestIsThrottle(t *testing.T) {
	t.Parallel()
	require.True(t, provider.IsThrottle(errors.New("RequestLimitExceeded")))
	require.False(t, provider.IsThrottle(errors.New("not found")))
}
