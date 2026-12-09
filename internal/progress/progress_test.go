// SPDX-License-Identifier: GPL-3.0-only

package progress_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mminichino/nimbus/internal/log"
	"github.com/mminichino/nimbus/internal/progress"
)

func TestRendererHumanAndRedaction(t *testing.T) {
	log.RegisterSecret("super-secret-pass-42")
	t.Cleanup(log.ClearSecrets)

	var buf bytes.Buffer
	r := progress.NewRenderer(&buf, false, false)
	r.Emit(progress.Event{
		Scope:    "cloud",
		Target:   "demo/node/db-01",
		Phase:    "done",
		Message:  "created with token super-secret-pass-42",
		Duration: 1250 * time.Millisecond,
	})
	r.Close()

	out := buf.String()
	require.Contains(t, out, "cloud")
	require.Contains(t, out, "demo/node/db-01")
	require.Contains(t, out, "ok")
	require.NotContains(t, out, "super-secret-pass-42")
	require.Contains(t, out, "[REDACTED]")
}

func TestRendererJSONLAndConcurrency(t *testing.T) {
	var buf bytes.Buffer
	r := progress.NewRenderer(&buf, false, true)

	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Emit(progress.Event{
				Scope:  "init",
				Target: "db-01",
				Step:   "base/pkg",
				Phase:  "done",
			})
		}()
	}
	wg.Wait()
	r.Close()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 20)
	for _, line := range lines {
		var ev progress.Event
		require.NoError(t, json.Unmarshal([]byte(line), &ev))
		require.Equal(t, "init", ev.Scope)
		require.Equal(t, "db-01", ev.Target)
		require.Equal(t, "done", ev.Phase)
	}
}
