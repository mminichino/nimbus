// SPDX-License-Identifier: GPL-3.0-only

package plan

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/mminichino/nimbus/internal/state"
)

type ActionKind string

const (
	ActionCreate  ActionKind = "create"
	ActionUpdate  ActionKind = "update-in-place"
	ActionReplace ActionKind = "replace"
	ActionDelete  ActionKind = "delete"
	ActionNoop    ActionKind = "noop"
)

type Action struct {
	Action    ActionKind     `json:"action"`
	Kind      string         `json:"kind"`
	LogicalID string         `json:"logicalId"`
	Reason    string         `json:"reason,omitempty"`
	Desired   map[string]any `json:"desired,omitempty"`
	Recorded  map[string]any `json:"recorded,omitempty"`
}

type Plan struct {
	SetName string   `json:"setName"`
	Actions []Action `json:"actions"`
}

func Diff(setName string, desired []Resource, recorded []state.ResourceRecord) (*Plan, error) {
	rec := map[string]state.ResourceRecord{}
	for _, r := range recorded {
		if r.Status == state.StatusDeleted {
			continue
		}
		rec[r.LogicalID] = r
	}
	want := map[string]Resource{}
	for _, d := range desired {
		want[d.LogicalID] = d
	}
	var actions []Action
	for _, d := range desired {
		cur, ok := rec[d.LogicalID]
		if !ok {
			actions = append(actions, Action{Action: ActionCreate, Kind: d.Kind, LogicalID: d.LogicalID, Reason: "not in recorded state", Desired: d.Attrs})
			continue
		}
		if cur.Status == state.StatusFailed {
			actions = append(actions, Action{Action: ActionReplace, Kind: d.Kind, LogicalID: d.LogicalID, Reason: "previous failure", Desired: d.Attrs, Recorded: cur.Attrs})
			continue
		}
		if attrsEqual(cur.Attrs, d.Attrs) && cur.Status == state.StatusReady {
			actions = append(actions, Action{Action: ActionNoop, Kind: d.Kind, LogicalID: d.LogicalID, Reason: "matches desired", Desired: d.Attrs, Recorded: cur.Attrs})
			continue
		}
		if replaceNeeded(cur.Attrs, d.Attrs, d.Kind) {
			actions = append(actions, Action{Action: ActionReplace, Kind: d.Kind, LogicalID: d.LogicalID, Reason: "immutable attribute change", Desired: d.Attrs, Recorded: cur.Attrs})
			continue
		}
		actions = append(actions, Action{Action: ActionUpdate, Kind: d.Kind, LogicalID: d.LogicalID, Reason: "drift", Desired: d.Attrs, Recorded: cur.Attrs})
	}
	for logicalID, cur := range rec {
		if _, ok := want[logicalID]; ok {
			continue
		}
		if cur.Status == state.StatusDeleting {
			continue
		}
		actions = append(actions, Action{Action: ActionDelete, Kind: cur.Kind, LogicalID: cur.LogicalID, Reason: "removed from desired", Recorded: cur.Attrs})
	}
	sort.Slice(actions, func(i, j int) bool {
		a, b := actions[i], actions[j]
		if a.Kind == b.Kind {
			return a.LogicalID < b.LogicalID
		}
		return kindOrder(a.Kind) < kindOrder(b.Kind)
	})
	return &Plan{SetName: setName, Actions: actions}, nil
}

func DestroyAll(setName string, recorded []state.ResourceRecord) *Plan {
	var actions []Action
	for _, cur := range recorded {
		if cur.Status == state.StatusDeleted || cur.Status == state.StatusDeleting {
			continue
		}
		actions = append(actions, Action{Action: ActionDelete, Kind: cur.Kind, LogicalID: cur.LogicalID, Reason: "destroy", Recorded: cur.Attrs})
	}
	sort.Slice(actions, func(i, j int) bool { return kindOrder(actions[i].Kind) > kindOrder(actions[j].Kind) })
	return &Plan{SetName: setName, Actions: actions}
}

func replaceNeeded(recorded, desired map[string]any, kind string) bool {
	switch kind {
	case KindNode:
		for _, k := range []string{"machineType", "imageId", "zone"} {
			if fmt.Sprint(recorded[k]) != fmt.Sprint(desired[k]) {
				return true
			}
		}
	case KindSubnet, KindNetwork:
		if fmt.Sprint(recorded["cidr"]) != fmt.Sprint(desired["cidr"]) {
			return true
		}
	}
	return false
}

func attrsEqual(a, b map[string]any) bool {
	ja, _ := json.Marshal(normalizeAttrs(a))
	jb, _ := json.Marshal(normalizeAttrs(b))
	return string(ja) == string(jb)
}

func normalizeAttrs(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := make(map[string]any, len(keys))
	for _, k := range keys {
		ordered[k] = out[k]
	}
	return ordered
}

func (a Action) Symbol() string {
	switch a.Action {
	case ActionCreate:
		return "+"
	case ActionUpdate:
		return "~"
	case ActionReplace:
		return "-/+"
	case ActionDelete:
		return "-"
	default:
		return " "
	}
}

func (p *Plan) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "plan %s\n", p.SetName)
	for _, a := range p.Actions {
		if a.Action == ActionNoop {
			continue
		}
		fmt.Fprintf(&b, "%s %s %s %s %s\n", a.Symbol(), a.Kind, a.LogicalID, a.Action, a.Reason)
	}
	return b.String()
}
