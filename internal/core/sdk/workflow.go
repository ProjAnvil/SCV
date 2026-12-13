package scvsdk

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/projanvil/scv/internal/core/supervisor"
)

// Event is one line of a job's durable events.jsonl log. The wire shape
// is frozen and shared with `scv run` NDJSON output.
type Event struct {
	ID     string         `json:"id"`
	Seq    int            `json:"seq"`
	TS     time.Time      `json:"ts"`
	Type   string         `json:"type"`
	Stage  string         `json:"stage"`
	Detail map[string]any `json:"detail,omitempty"`
	Error  *EventError    `json:"error,omitempty"`
}

// EventError is the error payload of stage_failed and job_result events.
type EventError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	LogTail   string `json:"log_tail"`
}

// Status is the durable snapshot of one job.
type Status struct {
	JobID       string         `json:"job_id"`
	State       string         `json:"state"`
	Stage       string         `json:"stage"`
	StartedAt   time.Time      `json:"started_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	Detail      map[string]any `json:"detail,omitempty"`
	ResumedFrom string         `json:"resumed_from,omitempty"`
	Live        bool           `json:"live"`
}

// Result is the terminal outcome of Wait.
type Result struct {
	JobID            string   `json:"job_id"`
	State            string   `json:"state"`
	OutputDir        string   `json:"output_dir"`
	Docs             []string `json:"docs"`
	SkippedReason    string   `json:"skipped_reason,omitempty"`
	PerceptionStatus string   `json:"perception_status,omitempty"`
	ResumedFrom      string   `json:"resumed_from,omitempty"`
}

// Workflow is one knowledge-base run. A live workflow owns a supervisor
// JobHandle; a snapshot workflow (from Open) only reads durable state.
type Workflow struct {
	id           string
	client       *Client
	handle       *supervisor.JobHandle
	resumedFrom  string
	snapshotOnly bool
}

// JobID returns the stable job id (<scv-home>/jobs/<id>).
func (w *Workflow) JobID() string { return w.id }

// ResumedFrom returns the job id this workflow continues, empty for a
// fresh run.
func (w *Workflow) ResumedFrom() string { return w.resumedFrom }

// IsLive reports whether the workflow owns a running job handle.
func (w *Workflow) IsLive() bool { return !w.snapshotOnly && w.handle != nil }

func (w *Workflow) checkCtx(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

// Status reads the job snapshot. Live workflows apply the engine's crash
// rule (a dead owner is marked failed/INTERRUPTED); snapshots read the
// file as-is.
func (w *Workflow) Status(ctx context.Context) (*Status, error) {
	if err := w.checkCtx(ctx); err != nil {
		return nil, err
	}
	out := &Status{JobID: w.id, ResumedFrom: w.resumedFrom, Live: w.IsLive()}
	if w.handle != nil {
		j, err := w.handle.Status(ctxOrBackground(ctx))
		if err != nil {
			return nil, fmt.Errorf("scvsdk: job %s status: %w", w.id, err)
		}
		out.State = string(j.State)
		out.Stage = j.Stage
		out.StartedAt = j.StartedAt
		out.UpdatedAt = j.UpdatedAt
		out.Detail = j.Detail
		return out, nil
	}
	snap, _, err := readJob(w.client.cfg.ScvHome, w.id)
	if err != nil {
		return nil, err
	}
	out.State = snap.State
	out.Stage = snap.Stage
	out.StartedAt = snap.StartedAt
	out.UpdatedAt = snap.UpdatedAt
	out.Detail = snap.Detail
	return out, nil
}

// Events returns events with Seq greater than since (0 for the whole log).
func (w *Workflow) Events(ctx context.Context, since int) ([]Event, error) {
	if err := w.checkCtx(ctx); err != nil {
		return nil, err
	}
	if w.handle != nil {
		evs, err := w.handle.Events(ctxOrBackground(ctx), since)
		if err != nil {
			return nil, fmt.Errorf("scvsdk: job %s events: %w", w.id, err)
		}
		return fromSupervisorEvents(evs), nil
	}
	_, evs, err := readJob(w.client.cfg.ScvHome, w.id)
	if err != nil {
		return nil, err
	}
	return filterSince(evs, since), nil
}

// Cancel stops a live run. Snapshot workflows are read-only.
func (w *Workflow) Cancel(ctx context.Context) error {
	if w.handle == nil {
		return fmt.Errorf("%w: job %s", ErrSnapshotOnly, w.id)
	}
	if err := w.handle.Cancel(ctxOrBackground(ctx)); err != nil {
		return fmt.Errorf("scvsdk: cancel job %s: %w", w.id, err)
	}
	return nil
}

// Wait blocks until the run reaches a terminal outcome. A Wait cancelled
// through ctx does not stop the run and may be called again.
func (w *Workflow) Wait(ctx context.Context) (*Result, error) {
	if w.handle == nil {
		return nil, fmt.Errorf("%w: job %s", ErrSnapshotOnly, w.id)
	}
	res, err := w.handle.Wait(ctxOrBackground(ctx))
	if err != nil {
		return nil, err
	}
	out := &Result{JobID: w.id, ResumedFrom: w.resumedFrom, State: StateDone}
	if res != nil {
		out.OutputDir = res.OutputDir
		out.Docs = append([]string(nil), res.Docs...)
		out.SkippedReason = res.SkippedReason
		if res.Perception != nil {
			if s, ok := res.Perception["status"].(string); ok {
				out.PerceptionStatus = s
			}
		}
	}
	st, err := w.Status(context.Background())
	if err == nil {
		out.State = st.State
	}
	return out, nil
}

func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func fromSupervisorEvents(src []supervisor.Event) []Event {
	out := make([]Event, 0, len(src))
	for _, ev := range src {
		out = append(out, Event{
			ID:     ev.ID,
			Seq:    ev.Seq,
			TS:     ev.TS,
			Type:   ev.Type,
			Stage:  ev.Stage,
			Detail: ev.Detail,
			Error:  fromSupervisorError(ev.Error),
		})
	}
	return out
}

func fromSupervisorError(src *supervisor.EventError) *EventError {
	if src == nil {
		return nil
	}
	return &EventError{
		Code:      src.Code,
		Message:   src.Message,
		Retryable: src.Retryable,
		LogTail:   src.LogTail,
	}
}

func filterSince(events []Event, since int) []Event {
	if since <= 0 {
		return events
	}
	out := make([]Event, 0, len(events))
	for _, ev := range events {
		if ev.Seq > since {
			out = append(out, ev)
		}
	}
	return out
}

// jobSnapshot is the SDK's view of job.json. Only the keys the SDK needs
// are decoded; new engine keys are ignored.
type jobSnapshot struct {
	ID        string         `json:"id"`
	State     string         `json:"state"`
	Stage     string         `json:"stage"`
	Pid       int            `json:"pid"`
	StartedAt time.Time      `json:"started_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	Detail    map[string]any `json:"detail,omitempty"`
}

// readJob parses the durable job contract directly, so Open, Resume, and
// the CLI work across processes without importing engine internals.
func readJob(scvHome, id string) (jobSnapshot, []Event, error) {
	dir := jobDir(scvHome, id)
	data, err := os.ReadFile(filepath.Join(dir, "job.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return jobSnapshot{}, nil, fmt.Errorf("%w: %s", ErrJobNotFound, id)
		}
		return jobSnapshot{}, nil, fmt.Errorf("scvsdk: read job %s: %w", id, err)
	}
	var snap jobSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return jobSnapshot{}, nil, fmt.Errorf("scvsdk: parse job %s: %w", id, err)
	}
	events, err := readEventsFile(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		return jobSnapshot{}, nil, fmt.Errorf("scvsdk: read events for %s: %w", id, err)
	}
	return snap, events, nil
}

// readEventsFile parses events.jsonl. A crash mid-append can tear only
// the final line, so an unterminated tail is dropped without error.
func readEventsFile(path string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		if end := bytes.LastIndexByte(data, '\n'); end >= 0 {
			data = data[:end+1]
		} else {
			data = nil
		}
	}
	var out []Event
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("parse event: %w", err)
		}
		out = append(out, ev)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// IsTerminal reports whether a job state is one it never leaves.
func IsTerminal(state string) bool {
	switch state {
	case StateDone, StateFailed, StateCancelled, StateSkipped:
		return true
	default:
		return false
	}
}

// CancelJob signals the process group that owns a live job. It is the
// cross-process equivalent of Workflow.Cancel: the engine records its own
// pgid in job.json, so a CLI in another process can terminate that group.
// The run unwinds through its signal relay and records a cancelled result.
func CancelJob(scvHome, id string) (string, error) {
	snap, _, err := readJob(scvHome, id)
	if err != nil {
		return "", err
	}
	if IsTerminal(snap.State) {
		return snap.State, fmt.Errorf("%w: %s ended as %s", ErrJobNotCancellable, id, snap.State)
	}
	if snap.Pid <= 0 {
		return snap.State, fmt.Errorf("scvsdk: job %s has no owning process id", id)
	}
	if err := signalGroup(snap.Pid); err != nil {
		return snap.State, fmt.Errorf("scvsdk: signal job %s owner %d: %w", id, snap.Pid, err)
	}
	return snap.State, nil
}

// ListJobs returns the ids of job directories under <scv-home>/jobs,
// newest by snapshot update time first.
func ListJobs(scvHome string) ([]Status, error) {
	root := filepath.Join(scvHome, "jobs")
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("scvsdk: list jobs: %w", err)
	}
	out := make([]Status, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		snap, _, err := readJob(scvHome, e.Name())
		if err != nil {
			continue
		}
		out = append(out, Status{
			JobID:     snap.ID,
			State:     snap.State,
			Stage:     snap.Stage,
			StartedAt: snap.StartedAt,
			UpdatedAt: snap.UpdatedAt,
			Detail:    snap.Detail,
		})
	}
	sortByUpdated(out)
	return out, nil
}

func sortByUpdated(items []Status) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].UpdatedAt.After(items[j-1].UpdatedAt); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}
