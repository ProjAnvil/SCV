package scvsdk

import (
	"context"
	"fmt"
	"time"
)

// DocProgress is the state of one generated document. State is one of
// pending, running, done, failed, or resumed.
type DocProgress struct {
	Slug    string `json:"slug"`
	File    string `json:"file"`
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	Resumed bool   `json:"resumed"`
}

// Progress aggregates the frozen event stream into a stage-level view.
// Percent is an estimate derived from completed stages plus document
// completion inside the generating stage; it never claims per-file
// precision the analyzer does not emit.
type Progress struct {
	JobID       string        `json:"job_id"`
	State       string        `json:"state"`
	Stage       string        `json:"stage"`
	StageIndex  int           `json:"stage_index"`
	StageCount  int           `json:"stage_count"`
	Percent     int           `json:"percent"`
	Estimated   bool          `json:"estimated"`
	Documents   []DocProgress `json:"documents"`
	DoneDocs    int           `json:"done_docs"`
	TotalDocs   int           `json:"total_docs"`
	Degraded    []string      `json:"degraded,omitempty"`
	ResumedFrom string        `json:"resumed_from,omitempty"`
	UpdatedAt   time.Time     `json:"updated_at"`
	Error       *EventError   `json:"error,omitempty"`
}

// Progress reads the current status and full event log, then derives the
// stage and per-document state.
func (w *Workflow) Progress(ctx context.Context) (*Progress, error) {
	st, err := w.Status(ctx)
	if err != nil {
		return nil, err
	}
	events, err := w.Events(ctx, 0)
	if err != nil {
		return nil, err
	}
	return computeProgress(st, events), nil
}

func computeProgress(st *Status, events []Event) *Progress {
	p := &Progress{
		JobID:       st.JobID,
		State:       st.State,
		Stage:       st.Stage,
		StageCount:  len(stageOrder),
		TotalDocs:   len(documentNames),
		Estimated:   true,
		ResumedFrom: st.ResumedFrom,
		UpdatedAt:   st.UpdatedAt,
	}
	p.Documents = make([]DocProgress, 0, len(documentNames))
	docState := map[string]*DocProgress{}
	for _, doc := range documentNames {
		dp := DocProgress{Slug: doc.Slug, File: doc.File, State: "pending"}
		p.Documents = append(p.Documents, dp)
	}
	for i := range p.Documents {
		docState[p.Documents[i].Slug] = &p.Documents[i]
	}

	finishedStages := map[string]bool{}
	startedStages := map[string]bool{}
	var lastErr *EventError
	for _, ev := range events {
		switch ev.Type {
		case EventDegraded:
			p.Degraded = append(p.Degraded, degradedNames(ev.Detail)...)
		case EventStageFailed, EventJobResult:
			if ev.Error != nil {
				lastErr = ev.Error
			}
		}
		if isDocumentEvent(ev) {
			applyDocumentEvent(docState, ev)
			continue
		}
		if ev.Type == EventStageStarted {
			startedStages[ev.Stage] = true
		}
		if ev.Type == EventStageFinished {
			finishedStages[ev.Stage] = true
		}
	}
	p.Error = lastErr

	completed := 0
	for _, s := range stageOrder {
		if finishedStages[s] {
			completed++
		}
	}
	p.StageIndex = completed
	for i, s := range stageOrder {
		if !finishedStages[s] && (startedStages[s] || st.Stage == s) {
			if i+1 > p.StageIndex {
				p.StageIndex = i + 1
			}
			if p.Stage == "" {
				p.Stage = s
			}
			break
		}
	}
	for _, dp := range p.Documents {
		if dp.State == "done" || dp.State == "resumed" {
			p.DoneDocs++
		}
	}
	if p.State == StateFailed || p.State == StateCancelled {
		for i := range p.Documents {
			if p.Documents[i].State == "running" {
				p.Documents[i].State = "failed"
			}
		}
	}

	p.Percent = completed * 100 / len(stageOrder)
	if p.Stage == StageGenerating && p.TotalDocs > 0 {
		p.Percent += (p.DoneDocs * 100 / p.TotalDocs) / len(stageOrder)
	}
	if p.Percent > 100 {
		p.Percent = 100
	}
	if p.State == StateDone {
		p.Percent = 100
		p.StageIndex = len(stageOrder)
	}
	return p
}

func isDocumentEvent(ev Event) bool {
	if ev.Stage != StageGenerating || ev.Detail == nil {
		return false
	}
	_, ok := ev.Detail["doc"]
	return ok
}

func applyDocumentEvent(states map[string]*DocProgress, ev Event) {
	slug, _ := ev.Detail["doc"].(string)
	dp := states[slug]
	if dp == nil {
		return
	}
	if n, ok := ev.Detail["attempt"].(float64); ok {
		dp.Attempt = int(n)
	}
	if n, ok := ev.Detail["attempt"].(int); ok {
		dp.Attempt = n
	}
	switch ev.Type {
	case EventStageStarted:
		dp.State = "running"
	case EventStageFinished:
		if resumed, ok := ev.Detail["resumed"].(bool); ok && resumed {
			dp.State = "resumed"
			dp.Resumed = true
		} else {
			dp.State = "done"
		}
	case EventStageFailed:
		dp.State = "failed"
	}
}

func degradedNames(detail map[string]any) []string {
	if detail == nil {
		return []string{"degraded"}
	}
	raw, ok := detail["missing"]
	if !ok {
		return []string{"degraded"}
	}
	items, ok := raw.([]any)
	if !ok {
		return []string{"degraded"}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["item"].(string)
		if name != "" {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return []string{"degraded"}
	}
	return out
}

// String renders a compact one-line progress summary for CLI output.
func (p *Progress) String() string {
	return fmt.Sprintf("[%s] stage=%s %d%% docs=%d/%d state=%s",
		p.JobID, p.Stage, p.Percent, p.DoneDocs, p.TotalDocs, p.State)
}
