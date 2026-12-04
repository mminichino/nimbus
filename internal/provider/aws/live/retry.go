// SPDX-License-Identifier: GPL-3.0-only

package live

import (
	"context"
	"time"
)

func withDependencyRetry(ctx context.Context, fn func(context.Context) error) error {
	var last error
	sleep := 400 * time.Millisecond
	for attempt := 0; attempt < 8; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		last = fn(ctx)
		if last == nil {
			return nil
		}
		if !isDependencyViolation(last) {
			return mapAWSError(last)
		}
		timer := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if sleep < 6*time.Second {
			sleep *= 2
		}
	}
	return mapAWSError(last)
}
