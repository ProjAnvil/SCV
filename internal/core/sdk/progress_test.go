package scvsdk

import (
	"testing"
	"time"
)

func sampleEvents() []Event {
	return []Event{
		{Seq: 1, Type: EventStageStarted, Stage: StageChecking},
		{Seq: 2, Type: EventStageFinished, Stage: StageChecking},
		{Seq: 3, Type: EventStageStarted, Stage: StagePreparing},
		{Seq: 4, Type: EventStageFinished, Stage: StagePreparing,
			Detail: map[string]any{"repo_path": "/tmp/repo", "head_commit": "abc"}},
		{Seq: 5, Type: EventDegraded, Stage: StageChecking,
			Detail: map[string]any{"missing": []any{
				map[string]any{"item": "docgen-unconfigured"},
			}}},
		{Seq: 6, Type: EventStageStarted, Stage: StageGenerating},
		{Seq: 7, Type: EventStageStarted, Stage: StageGenerating,
			Detail: map[string]any{"doc": "readme", "attempt": 1}},
		{Seq: 8, Type: EventStageFinished, Stage: StageGenerating,
			Detail: map[string]any{"doc": "readme", "attempt": 1}},
		{Seq: 9, Type: EventStageStarted, Stage: StageGenerating,
			Detail: map[string]any{"doc": "summary", "attempt": 1}},
		{Seq: 10, Type: EventJobResult, Stage: StateFailed,
			Error: &EventError{Code: "DOCGEN_FAILED", Message: "model error"}},
	}
}

func TestComputeProgress(t *testing.T) {
	now := time.Now().UTC()
	st := &Status{JobID: "j_1", State: StateFailed, Stage: StageGenerating, UpdatedAt: now, ResumedFrom: "j_0"}
	p := computeProgress(st, sampleEvents())
	if p.JobID != "j_1" || p.ResumedFrom != "j_0" {
		t.Fatalf("identity mismatch: %+v", p)
	}
	if !p.Estimated || p.StageCount != len(stageOrder) {
		t.Fatalf("stage count / estimate: %+v", p)
	}
	if p.Stage != StageGenerating || p.StageIndex != 7 {
		t.Fatalf("stage = %q index = %d", p.Stage, p.StageIndex)
	}
	if p.DoneDocs != 1 || p.TotalDocs != 4 {
		t.Fatalf("docs = %d/%d", p.DoneDocs, p.TotalDocs)
	}
	if p.Documents[0].State != "done" || p.Documents[0].Attempt != 1 {
		t.Fatalf("readme = %+v", p.Documents[0])
	}
	if p.Documents[1].State != "failed" {
		t.Fatalf("a running document should become failed on a failed job: %+v", p.Documents[1])
	}
	if p.Documents[2].State != "pending" {
		t.Fatalf("untouched document should stay pending: %+v", p.Documents[2])
	}
	if p.Percent != 28 {
		t.Fatalf("percent = %d, want 28", p.Percent)
	}
	if len(p.Degraded) != 1 || p.Degraded[0] != "docgen-unconfigured" {
		t.Fatalf("degraded = %v", p.Degraded)
	}
	if p.Error == nil || p.Error.Code != "DOCGEN_FAILED" {
		t.Fatalf("error = %+v", p.Error)
	}
}

func TestProgressResumedDocumentsAndTerminalPercent(t *testing.T) {
	events := []Event{
		{Seq: 1, Type: EventStageFinished, Stage: StageGenerating,
			Detail: map[string]any{"doc": "readme", "attempt": 1, "resumed": true}},
		{Seq: 2, Type: EventStageFinished, Stage: StageGenerating,
			Detail: map[string]any{"doc": "summary", "attempt": 1, "resumed": true}},
		{Seq: 3, Type: EventJobResult, Stage: StateDone},
	}
	st := &Status{JobID: "j_2", State: StateDone, Stage: StateDone}
	p := computeProgress(st, events)
	if p.Percent != 100 || p.StageIndex != len(stageOrder) {
		t.Fatalf("terminal percent = %d index = %d", p.Percent, p.StageIndex)
	}
	if p.DoneDocs != 2 {
		t.Fatalf("done docs = %d, want 2", p.DoneDocs)
	}
	if !p.Documents[0].Resumed || p.Documents[0].State != "resumed" {
		t.Fatalf("resumed flag missing: %+v", p.Documents[0])
	}
}

func TestProgressString(t *testing.T) {
	p := computeProgress(&Status{JobID: "j_3", State: StateDone, Stage: StateDone}, nil)
	if got := p.String(); got == "" || !contains(got, "state=done") {
		t.Fatalf("String() = %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
