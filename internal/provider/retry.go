// SPDX-License-Identifier: GPL-3.0-only

package provider

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/errs"
)

// RetryOptions configures throttling backoff.
type RetryOptions struct {
	MaxAttempts int
	Base        time.Duration
	Max         time.Duration
}

func defaultRetry() RetryOptions {
	return RetryOptions{MaxAttempts: 5, Base: 200 * time.Millisecond, Max: 8 * time.Second}
}

// IsThrottle reports whether err looks like a cloud rate-limit response.
func IsThrottle(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, needle := range []string{
		"throttl",
		"requestlimitexceeded",
		"ratelimitexceeded",
		"too many requests",
		"status code: 429",
		"error 429",
		"rate exceeded",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// WithRetry retries fn on throttle errors with exponential backoff + jitter.
func WithRetry(ctx context.Context, opts RetryOptions, fn func(context.Context) error) error {
	if opts.MaxAttempts <= 0 {
		opts = defaultRetry()
	}
	var last error
	for attempt := 1; attempt <= opts.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		last = fn(ctx)
		if last == nil {
			return nil
		}
		if !IsThrottle(last) || attempt == opts.MaxAttempts {
			if IsThrottle(last) {
				return errs.E(errs.ErrCloudTransient, "%v", last)
			}
			return last
		}
		backoff := float64(opts.Base) * math.Pow(2, float64(attempt-1))
		if backoff > float64(opts.Max) {
			backoff = float64(opts.Max)
		}
		jitter := time.Duration(rand.Float64() * float64(opts.Base)) //nolint:gosec
		sleep := time.Duration(backoff) + jitter
		timer := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return last
}

// MapAuth wraps an auth failure with ErrAuth and a remediation hint.
func MapAuth(cloud, hint string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errs.ErrAuth) {
		return err
	}
	return errs.E(errs.ErrAuth, "%s auth failed: %v (%s)", cloud, err, hint)
}
