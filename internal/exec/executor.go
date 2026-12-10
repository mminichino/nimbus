// SPDX-License-Identifier: GPL-3.0-only

package exec

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/mminichino/nimbus/internal/errs"
	"github.com/mminichino/nimbus/internal/plan"
	"github.com/mminichino/nimbus/internal/progress"
	"github.com/mminichino/nimbus/internal/provider"
	"github.com/mminichino/nimbus/internal/spec"
	"github.com/mminichino/nimbus/internal/state"
	"github.com/mminichino/nimbus/internal/tags"
)

const defaultParallelism = 8

type Config struct {
	Store       state.Store
	Cloud       provider.Cloud
	SetName     string
	Set         *spec.ResourceSet
	Group       string
	Parallelism int
	SkipInit    bool
	Destroy     bool
	Progress    progress.Sink
}

type Session struct {
	cfg      Config
	lease    state.Lease
	op       state.Operation
	opKey    state.Key
	partial  bool
	actionBy map[string]plan.Action
	mu       sync.Mutex
}

func AcquireLock(ctx context.Context, s state.Store, setName, opType string) (state.Lease, error) {
	host, _ := os.Hostname()
	return s.Lock(ctx, setName, state.LockInfo{Holder: opType, PID: os.Getpid(), Hostname: host, Acquired: time.Now().UTC()}, 10*time.Minute)
}

func NewSession(cfg Config, lease state.Lease, opType string) (*Session, error) {
	opID, err := newOpID()
	if err != nil {
		return nil, err
	}
	setName := cfg.SetName
	if cfg.Set != nil {
		setName = cfg.Set.Name
	}
	return &Session{
		cfg: cfg, lease: lease,
		op:    state.Operation{SchemaVersion: spec.SchemaVersion, ID: opID, Type: opType, StartedAt: time.Now().UTC()},
		opKey: state.SetOpKey(setName, opID), actionBy: map[string]plan.Action{},
	}, nil
}

func (s *Session) SaveOp(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := state.PutJSON(ctx, s.cfg.Store, s.opKey, s.op, 0)
	return err
}

func (s *Session) Finish(ctx context.Context, err error) error {
	s.mu.Lock()
	s.op.FinishedAt = time.Now().UTC()
	switch {
	case err != nil:
		s.op.Result = "failed"
	case s.partial:
		s.op.Result = "partial"
	default:
		s.op.Result = "success"
	}
	s.mu.Unlock()
	_ = s.SaveOp(ctx)
	if s.lease != nil {
		_ = s.lease.Release(ctx)
	}
	return err
}

func (s *Session) Apply(ctx context.Context, p *plan.Plan, resources []plan.Resource) error {
	for _, a := range p.Actions {
		s.actionBy[a.LogicalID] = a
	}
	graph := append([]plan.Resource(nil), resources...)
	seen := map[string]struct{}{}
	for _, r := range resources {
		seen[r.LogicalID] = struct{}{}
	}
	for _, a := range p.Actions {
		if a.Action != plan.ActionDelete {
			continue
		}
		if _, ok := seen[a.LogicalID]; ok {
			continue
		}
		graph = append(graph, plan.Resource{LogicalID: a.LogicalID, Kind: a.Kind})
		seen[a.LogicalID] = struct{}{}
	}
	dag, err := buildExecDAG(graph, s.cfg.Destroy)
	if err != nil {
		return err
	}
	par := s.cfg.Parallelism
	if par <= 0 {
		par = defaultParallelism
	}

	type doneEvent struct {
		id  string
		err error
	}
	ready := make([]string, 0, len(dag.byID))
	for id, deg := range dag.inDeg {
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)

	blocked := map[string]bool{}
	var markBlocked func(string)
	markBlocked = func(id string) {
		for _, c := range dag.children[id] {
			if !blocked[c] {
				blocked[c] = true
				markBlocked(c)
			}
		}
	}

	doneCh := make(chan doneEvent, len(dag.byID))
	inFlight := 0
	var firstErr error

	launch := func(id string) {
		inFlight++
		res := dag.byID[id]
		go func() {
			a, ok := s.actionBy[res.LogicalID]
			if !ok || a.Action == plan.ActionNoop {
				doneCh <- doneEvent{id: id}
				return
			}
			doneCh <- doneEvent{id: id, err: s.applyAction(ctx, res, a)}
		}()
	}

	for len(ready) > 0 || inFlight > 0 {
		for len(ready) > 0 && inFlight < par {
			id := ready[0]
			ready = ready[1:]
			if blocked[id] {
				continue
			}
			launch(id)
		}
		if inFlight == 0 {
			break
		}
		ev := <-doneCh
		inFlight--
		if ev.err != nil {
			s.mu.Lock()
			if firstErr == nil {
				firstErr = ev.err
			}
			s.partial = true
			s.mu.Unlock()
			markBlocked(ev.id)
			continue
		}
		for _, c := range dag.children[ev.id] {
			if blocked[c] {
				continue
			}
			dag.inDeg[c]--
			if dag.inDeg[c] == 0 {
				ready = append(ready, c)
			}
		}
		sort.Strings(ready)
	}

	s.mu.Lock()
	partial := s.partial
	ferr := firstErr
	s.mu.Unlock()
	if partial && ferr != nil {
		return errs.E(errs.ErrCloudPermanent, "operation partial: %v", ferr)
	}
	return ferr
}

func (s *Session) applyAction(ctx context.Context, r plan.Resource, a plan.Action) error {
	sink := progress.Safe(s.cfg.Progress)
	started := time.Now()
	sink.Emit(progress.Event{
		Scope:   "cloud",
		Target:  r.LogicalID,
		Step:    string(a.Action),
		Phase:   "start",
		Message: r.Kind,
	})
	step := state.OpStep{Name: r.LogicalID, Status: "running"}
	defer func() {
		s.mu.Lock()
		s.op.Steps = append(s.op.Steps, step)
		opCopy := s.op
		opCopy.Steps = append([]state.OpStep(nil), s.op.Steps...)
		s.mu.Unlock()
		_, _ = state.PutJSON(ctx, s.cfg.Store, s.opKey, opCopy, 0)
		phase := "done"
		switch step.Status {
		case "failed":
			phase = "error"
		case "skipped":
			phase = "skip"
		}
		sink.Emit(progress.Event{
			Scope:    "cloud",
			Target:   r.LogicalID,
			Step:     string(a.Action),
			Phase:    phase,
			Message:  step.Error,
			Duration: time.Since(started),
		})
	}()
	switch a.Action {
	case plan.ActionCreate, plan.ActionReplace:
		if a.Action == plan.ActionReplace {
			if err := s.deleteRecord(ctx, r); err != nil {
				step.Status, step.Error = "failed", err.Error()
				return err
			}
		}
		if err := s.createResource(ctx, r); err != nil {
			step.Status, step.Error = "failed", err.Error()
			return err
		}
		step.Status = "ok"
	case plan.ActionDelete:
		if err := s.deleteRecord(ctx, r); err != nil {
			step.Status, step.Error = "failed", err.Error()
			return err
		}
		step.Status = "ok"
	case plan.ActionUpdate:
		if err := s.updateAttrs(ctx, r, a.Desired); err != nil {
			step.Status, step.Error = "failed", err.Error()
			return err
		}
		step.Status = "ok"
	default:
		step.Status = "skipped"
	}
	return nil
}

func (s *Session) createResource(ctx context.Context, r plan.Resource) error {
	tok, err := newOpID()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	rec := state.ResourceRecord{
		SchemaVersion: spec.SchemaVersion, Kind: r.Kind, LogicalID: r.LogicalID,
		Status: state.StatusPending, Attrs: cloneMap(r.Attrs), IdempotencyToken: tok,
		CreatedAt: now, UpdatedAt: now,
	}
	key := state.ResKeyFor(s.cfg.Set.Name, r.Kind, r.LogicalID)
	rev, err := state.PutJSON(ctx, s.cfg.Store, key, rec, 0)
	if err != nil {
		return err
	}
	cloudName := plan.CloudName(s.cfg.Set.Name, r.Kind, suffixFor(r), plan.DefaultCloudNameLimit)
	setTags := tags.Merge(tags.Identity(s.cfg.Set.Name, s.cfg.Set.ID, r.Group, shortNode(r.LogicalID)), s.cfg.Set.Tags)
	var cloudID string
	var attrs map[string]any
	switch r.Kind {
	case plan.KindNode:
		res, err := s.cfg.Cloud.Compute().Create(ctx, provider.ComputeCreateRequest{
			LogicalID: r.LogicalID, Kind: r.Kind, CloudName: cloudName, Region: s.cfg.Set.Region,
			Zone: fmt.Sprint(r.Attrs["zone"]), IdempotencyToken: tok, Tags: setTags, Attrs: cloneMap(r.Attrs),
		})
		if err != nil {
			rec.Status = state.StatusFailed
			rec.UpdatedAt = time.Now().UTC()
			_, _ = state.PutJSON(ctx, s.cfg.Store, key, rec, rev)
			return err
		}
		cloudID, attrs = res.CloudID, cloneMap(res.Attrs)
		_ = s.saveNode(ctx, r, res)
	default:
		res, err := s.cfg.Cloud.Foundation().Create(ctx, provider.FoundationCreateRequest{
			LogicalID: r.LogicalID, Kind: r.Kind, CloudName: cloudName, Region: s.cfg.Set.Region,
			Tags: setTags, Attrs: cloneMap(r.Attrs),
		})
		if err != nil {
			rec.Status = state.StatusFailed
			rec.UpdatedAt = time.Now().UTC()
			_, _ = state.PutJSON(ctx, s.cfg.Store, key, rec, rev)
			return err
		}
		cloudID, attrs = res.CloudID, cloneMap(res.Attrs)
	}
	rec.CloudID = cloudID
	rec.Status = state.StatusReady
	rec.Attrs = attrs
	rec.UpdatedAt = time.Now().UTC()
	_, err = state.PutJSON(ctx, s.cfg.Store, key, rec, rev)
	return err
}

func (s *Session) deleteRecord(ctx context.Context, r plan.Resource) error {
	key := state.ResKeyFor(s.cfg.Set.Name, r.Kind, r.LogicalID)
	cur, rev, err := state.GetJSON[state.ResourceRecord](ctx, s.cfg.Store, key)
	if state.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if cur.CloudID != "" {
		if r.Kind == plan.KindNode {
			err = s.cfg.Cloud.Compute().Delete(ctx, cur.CloudID)
		} else {
			err = s.cfg.Cloud.Foundation().Delete(ctx, cur.CloudID, r.Kind)
		}
		if err != nil {
			return err
		}
	}
	if err := s.cfg.Store.Delete(ctx, key, rev); err != nil {
		return err
	}
	if r.Kind == plan.KindNode {
		_ = s.cfg.Store.Delete(ctx, state.SetNodeKey(s.cfg.Set.Name, shortNode(r.LogicalID)), 0)
	}
	return nil
}

func (s *Session) updateAttrs(ctx context.Context, r plan.Resource, desired map[string]any) error {
	key := state.ResKeyFor(s.cfg.Set.Name, r.Kind, r.LogicalID)
	cur, rev, err := state.GetJSON[state.ResourceRecord](ctx, s.cfg.Store, key)
	if err != nil {
		return err
	}
	cur.Attrs = cloneMap(desired)
	cur.UpdatedAt = time.Now().UTC()
	_, err = state.PutJSON(ctx, s.cfg.Store, key, cur, rev)
	return err
}

func (s *Session) saveNode(ctx context.Context, r plan.Resource, res provider.ComputeResource) error {
	sshUser := ""
	if v, ok := res.Attrs["sshUser"]; ok && v != nil {
		sshUser = fmt.Sprint(v)
	}
	if sshUser == "" {
		if v, ok := r.Attrs["sshUser"]; ok && v != nil {
			sshUser = fmt.Sprint(v)
		}
	}
	n := state.NodeRecord{
		SchemaVersion: spec.SchemaVersion, Name: shortNode(r.LogicalID),
		Group: r.Group, InstanceID: res.CloudID,
		PublicIP: res.PublicIP, PrivateIP: res.PrivateIP, Zone: fmt.Sprint(r.Attrs["zone"]),
		SSHUser: sshUser, InitStatus: initStatusFor(s.cfg), UpdatedAt: time.Now().UTC(),
	}
	_, err := state.PutJSON(ctx, s.cfg.Store, state.SetNodeKey(s.cfg.Set.Name, n.Name), n, 0)
	return err
}

func LoadSpec(ctx context.Context, s state.Store, name string) (*spec.ResourceSet, error) {
	it, err := s.Get(ctx, state.SetSpecKey(name))
	if err != nil {
		return nil, err
	}
	var set spec.ResourceSet
	if err := json.Unmarshal(it.Value, &set); err != nil {
		return nil, err
	}
	return &set, nil
}

func suffixFor(r plan.Resource) string {
	if i := lastSlash(r.LogicalID); i >= 0 {
		return r.LogicalID[i+1:]
	}
	return ""
}

func lastSlash(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '/' {
			return i
		}
	}
	return -1
}

func initStatusFor(cfg Config) string {
	if cfg.SkipInit {
		return "skipped"
	}
	if cfg.Set != nil && cfg.Set.Profile == "none" {
		return "skipped"
	}
	return "pending"
}

func shortNode(logical string) string {
	if i := lastSlash(logical); i >= 0 {
		return logical[i+1:]
	}
	return logical
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func newOpID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
