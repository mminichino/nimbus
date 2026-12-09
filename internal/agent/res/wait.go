// SPDX-License-Identifier: GPL-3.0-only

package res

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mminichino/nimbus/internal/agent/cmdrun"
	"github.com/mminichino/nimbus/internal/agent/facts"
	"github.com/mminichino/nimbus/internal/agent/peer"
	"github.com/mminichino/nimbus/internal/recipe"
)

// WaitConfig is the with block for wait.
type WaitConfig struct {
	TCP      string `json:"tcp,omitempty"`
	HTTP     string `json:"http,omitempty"`
	Command  string `json:"command,omitempty"`
	Timeout  string `json:"timeout,omitempty"`
	Interval string `json:"interval,omitempty"`
}

// Wait polls a TCP port, HTTP URL, or command until it succeeds or times out.
type Wait struct {
	Meta
	Cfg        WaitConfig
	Runner     cmdrun.Runner
	HTTPClient *http.Client
}

func (w *Wait) Validate(_ facts.Facts) error {
	set := 0
	if strings.TrimSpace(w.Cfg.TCP) != "" {
		set++
	}
	if strings.TrimSpace(w.Cfg.HTTP) != "" {
		set++
	}
	if strings.TrimSpace(w.Cfg.Command) != "" {
		set++
	}
	if set != 1 {
		return fmt.Errorf("wait: exactly one of tcp, http, or command is required")
	}
	if w.Cfg.Timeout != "" {
		if _, err := time.ParseDuration(w.Cfg.Timeout); err != nil {
			return fmt.Errorf("wait: invalid timeout %q: %w", w.Cfg.Timeout, err)
		}
	}
	if w.Cfg.Interval != "" {
		if _, err := time.ParseDuration(w.Cfg.Interval); err != nil {
			return fmt.Errorf("wait: invalid interval %q: %w", w.Cfg.Interval, err)
		}
	}
	return nil
}

func (w *Wait) AutoEdges(_ []peer.Info) []recipe.Ref { return nil }

func (w *Wait) CheckApply(ctx context.Context, _ facts.Facts, _ bool) (bool, error) {
	timeout := 5 * time.Minute
	if w.Cfg.Timeout != "" {
		if d, err := time.ParseDuration(w.Cfg.Timeout); err == nil && d > 0 {
			timeout = d
		}
	}
	interval := 2 * time.Second
	if w.Cfg.Interval != "" {
		if d, err := time.ParseDuration(w.Cfg.Interval); err == nil && d > 0 {
			interval = d
		}
	}

	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if err := w.probe(ctx); err == nil {
			return true, nil
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return false, fmt.Errorf("wait timed out after %s: %v", timeout, lastErr)
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (w *Wait) probe(ctx context.Context) error {
	switch {
	case w.Cfg.TCP != "":
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", w.Cfg.TCP)
		if err != nil {
			return err
		}
		_ = conn.Close()
		return nil
	case w.Cfg.HTTP != "":
		client := w.HTTPClient
		if client == nil {
			client = &http.Client{Timeout: 5 * time.Second}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.Cfg.HTTP, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return nil
	default:
		_, stderr, code, err := w.Runner.Run(ctx, "sh", "-c", w.Cfg.Command)
		if err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("exit %d: %s", code, strings.TrimSpace(stderr))
		}
		return nil
	}
}
