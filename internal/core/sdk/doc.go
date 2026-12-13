// Package scvsdk is the Go SDK for SCV knowledge-base generation.
//
// The SDK hides the WoCA engine behind four configuration values
// (provider, base URL, model, API key) and exposes a workflow whose
// progress is the frozen SCV job event stream. It drives the existing
// SCV engine pipeline through the public supervisor facade; it never
// imports engine internal packages.
package scvsdk

import "errors"

var (
	// ErrConfigIncomplete is returned when provider or model is missing.
	ErrConfigIncomplete = errors.New("scvsdk: provider and model are required")
	// ErrAPIKeyUnresolved is returned when an api key reference cannot be
	// dereferenced (missing env var or unreadable file).
	ErrAPIKeyUnresolved = errors.New("scvsdk: api key could not be resolved")
	// ErrResumeMissingSource is returned when a job's event log does not
	// carry enough information to rebuild its run request.
	ErrResumeMissingSource = errors.New("scvsdk: cannot recover source and analysis dir from job events; use Run instead")
	// ErrSnapshotOnly is returned when an operation needs a live run but
	// the workflow was opened from a durable job snapshot.
	ErrSnapshotOnly = errors.New("scvsdk: workflow is a read-only job snapshot")
	// ErrJobNotFound is returned when no job directory exists for an id.
	ErrJobNotFound = errors.New("scvsdk: job not found")
	// ErrSessionNotFound is returned when no batch session exists for an id.
	ErrSessionNotFound = errors.New("scvsdk: batch session not found")
	// ErrJobNotCancellable is returned when cancel targets an ended job.
	ErrJobNotCancellable = errors.New("scvsdk: job already ended")
)

// Frozen wire values of the SCV job event contract. These strings are
// shared with ~/.scv/jobs/<id>/events.jsonl and must not be renamed.
const (
	EventStageStarted     = "stage_started"
	EventStageFinished    = "stage_finished"
	EventStageFailed      = "stage_failed"
	EventDegraded         = "degraded"
	EventArtifactProduced = "artifact_produced"
	EventJobResult        = "job_result"

	StageChecking   = "checking"
	StagePreparing  = "preparing"
	StageDetecting  = "detecting"
	StageAnalyzing  = "analyzing"
	StageGrading    = "grading"
	StageQueryTier  = "query_tier"
	StageGenerating = "generating"
	StageFinalizing = "finalizing"

	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
	StateSkipped   = "skipped"
)

// stageOrder is the canonical stage sequence used for progress
// estimation. It mirrors the SCV engine job states.
var stageOrder = []string{
	StageChecking,
	StagePreparing,
	StageDetecting,
	StageAnalyzing,
	StageGrading,
	StageQueryTier,
	StageGenerating,
	StageFinalizing,
}

// Document slugs and their canonical output names, in generation order.
// The order is frozen: the engine writes readme -> summary -> architecture
// -> file_index.
var documentNames = []struct {
	Slug string
	File string
}{
	{"readme", "README.md"},
	{"summary", "SUMMARY.md"},
	{"architecture", "ARCHITECTURE.md"},
	{"file_index", "FILE_INDEX.md"},
}
