// SPDX-License-Identifier: GPL-3.0-only

package progress

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/mminichino/nimbus/internal/log"
)

// Event represents a single real-time lifecycle progress update during deploy, destroy, init, or action runs.
type Event struct {
	Timestamp time.Time     `json:"ts"`
	Scope     string        `json:"scope"`              // cloud | init | action
	Target    string        `json:"target"`             // logical resource ID or node name
	Step      string        `json:"step,omitempty"`     // recipe/resource or action/step
	Phase     string        `json:"phase"`              // start | done | skip | error | info
	Message   string        `json:"message,omitempty"`  // redacted human summary
	Duration  time.Duration `json:"duration,omitempty"` // elapsed for completed steps
}

// Sink receives progress events from concurrent workers.
type Sink interface {
	Emit(ev Event)
	Close()
}

type nopSink struct{}

func (nopSink) Emit(Event) {}
func (nopSink) Close()     {}

// Nop returns a no-op Sink safe for nil-avoidance and tests.
func Nop() Sink { return nopSink{} }

// Safe returns s if non-nil, or Nop() otherwise.
func Safe(s Sink) Sink {
	if s == nil {
		return nopSink{}
	}
	return s
}

// Renderer writes thread-safe, redacted progress lines to an io.Writer (typically os.Stderr).
type Renderer struct {
	mu       sync.Mutex
	w        io.Writer
	isTTY    bool
	jsonMode bool
	started  time.Time
	closed   bool
}

// NewRenderer creates a progress Sink targeting w (defaults to os.Stderr).
// When jsonMode is true, compact JSONL progress events are emitted to w.
// When jsonMode is false, human-readable timestamped lines are emitted.
func NewRenderer(w io.Writer, isTTY bool, jsonMode bool) *Renderer {
	if w == nil {
		w = os.Stderr
	}
	return &Renderer{
		w:        w,
		isTTY:    isTTY,
		jsonMode: jsonMode,
		started:  time.Now().UTC(),
	}
}

// Emit formats and writes one progress event with secret redaction.
func (r *Renderer) Emit(ev Event) {
	if r == nil {
		return
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	ev.Message = log.Redact(ev.Message)
	ev.Target = log.Redact(ev.Target)
	ev.Step = log.Redact(ev.Step)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	if r.jsonMode {
		b, err := json.Marshal(ev)
		if err == nil {
			_, _ = r.w.Write(append(b, '\n'))
		}
		return
	}
	elapsed := ev.Timestamp.Sub(r.started).Truncate(100 * time.Millisecond)
	if elapsed < 0 {
		elapsed = 0
	}
	label := ev.Target
	if ev.Step != "" {
		if label != "" {
			label += " " + ev.Step
		} else {
			label = ev.Step
		}
	}
	dur := ""
	if ev.Duration > 0 {
		dur = fmt.Sprintf(" (%s)", ev.Duration.Truncate(10*time.Millisecond))
	}
	msg := ""
	if ev.Message != "" {
		msg = " — " + ev.Message
	}
	icon := phaseIcon(ev.Phase)
	_, _ = fmt.Fprintf(r.w, "[%6s] %-6s %s %s%s%s\n", elapsed, ev.Scope, icon, label, dur, msg)
}

// Close marks the renderer finished.
func (r *Renderer) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
}

func phaseIcon(phase string) string {
	switch phase {
	case "start":
		return "..."
	case "done":
		return " ok"
	case "skip":
		return "skp"
	case "error":
		return "ERR"
	default:
		return "   "
	}
}

// IsTerminal reports whether f is attached to a character device (TTY).
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}
