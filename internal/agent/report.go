// SPDX-License-Identifier: GPL-3.0-only

package agent

import (
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/mminichino/nimbus/internal/recipe"
)

// EventPhase is check|apply|skip|fail.
type EventPhase string

const (
	PhaseCheck EventPhase = "check"
	PhaseApply EventPhase = "apply"
	PhaseSkip  EventPhase = "skip"
	PhaseFail  EventPhase = "fail"
)

// Event is one NDJSON line on stdout.
type Event struct {
	TS       time.Time  `json:"ts"`
	Level    string     `json:"level"`
	Recipe   string     `json:"recipe,omitempty"`
	Resource string     `json:"resource,omitempty"`
	Phase    EventPhase `json:"phase"`
	Changed  *bool      `json:"changed,omitempty"`
	Msg      string     `json:"msg,omitempty"`
}

// RunReport is the final structured summary.
type RunReport struct {
	RunID       string                           `json:"runID"`
	StartedAt   time.Time                        `json:"startedAt"`
	FinishedAt  time.Time                        `json:"finishedAt"`
	Success     bool                             `json:"success"`
	Changed     int                              `json:"changed"`
	Failed      int                              `json:"failed"`
	Skipped     int                              `json:"skipped"`
	Resources   []ResStat                        `json:"resources"`
	Facts       map[string]any                   `json:"facts,omitempty"`
	Results     map[string]recipe.ResourceResult `json:"results,omitempty"`
	OnceMarkers map[string]recipe.OnceMarker     `json:"onceMarkers,omitempty"`
}

// ResStat per-resource outcome.
type ResStat struct {
	Recipe  string `json:"recipe"`
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Status  string `json:"status"` // done|failed|skipped
	Changed bool   `json:"changed"`
	Message string `json:"message,omitempty"`
}

// EventWriter emits NDJSON events.
type EventWriter struct {
	out   io.Writer
	human bool
}

// NewEventWriter creates stdout event writer (human when isTTY).
func NewEventWriter(out io.Writer, human bool) *EventWriter {
	if out == nil {
		out = os.Stdout
	}
	return &EventWriter{out: out, human: human}
}

func (w *EventWriter) emit(e Event) {
	if w.human {
		chg := ""
		if e.Changed != nil {
			if *e.Changed {
				chg = " changed"
			} else {
				chg = " ok"
			}
		}
		_, _ = io.WriteString(w.out, string(e.Phase)+": "+e.Recipe+"/"+e.Resource+chg)
		if e.Msg != "" {
			_, _ = io.WriteString(w.out, " — "+e.Msg)
		}
		_, _ = io.WriteString(w.out, "\n")
		return
	}
	e.TS = time.Now().UTC()
	enc := json.NewEncoder(w.out)
	_ = enc.Encode(e)
}

func boolPtr(b bool) *bool { return &b }
