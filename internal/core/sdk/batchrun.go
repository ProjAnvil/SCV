package scvsdk

import (
	"context"
	"fmt"
	"time"
)

// BatchProgress is one progress update emitted by BatchManager.Run.
// Job carries the underlying SCV workflow progress when a run is active.
type BatchProgress struct {
	SessionID  string       `json:"session_id"`
	RepoID     string       `json:"repo_id"`
	RepoName   string       `json:"repo_name"`
	RepoStatus string       `json:"repo_status"`
	JobID      string       `json:"job_id,omitempty"`
	Job        *Progress    `json:"job,omitempty"`
	Summary    BatchSummary `json:"summary"`
	Message    string       `json:"message,omitempty"`
	At         time.Time    `json:"at"`
}

// Run executes every pending repo of a batch session. It is the Go
// counterpart of the Python batch_manager.py orchestration: plan/next/
// complete/fail run in one process, and each repo's SCV job progress is
// forwarded through onProgress.
//
// Resume is implicit: calling Run on an existing session picks up the
// in-progress batch and only runs repos still pending. Use
// BatchManager.Resume for the read-only report first.
func (m *BatchManager) Run(ctx context.Context, sessionID string, onProgress func(BatchProgress)) (*BatchSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if m.client == nil {
		return nil, fmt.Errorf("scvsdk: batch run needs a client")
	}
	emit := func(p BatchProgress) {
		if onProgress == nil {
			return
		}
		p.At = time.Now().UTC()
		onProgress(p)
	}

	for {
		if err := ctx.Err(); err != nil {
			return m.Status(sessionID)
		}
		s, repos, err := m.Next(sessionID)
		if err != nil {
			return nil, err
		}
		sum := summarizeBatch(m, s)
		if len(repos) == 0 {
			return sum, nil
		}
		for _, repo := range repos {
			if err := ctx.Err(); err != nil {
				return m.Status(sessionID)
			}
			if _, err := m.MarkRunning(sessionID, repo.ID); err != nil {
				return nil, err
			}
			emit(BatchProgress{
				SessionID: sessionID, RepoID: repo.ID, RepoName: repo.Name,
				RepoStatus: RepoStatusRunning, Summary: *sum,
				Message: "starting knowledge-base run",
			})
			if err := m.runOne(ctx, sessionID, repo, emit); err != nil {
				// runOne already recorded the failure; continue unless the
				// context itself was cancelled.
				if ctx.Err() != nil {
					return m.Status(sessionID)
				}
			}
			cur, err := m.Status(sessionID)
			if err == nil {
				sum = cur
			}
		}
	}
}

// runOne drives one repo: start a workflow, poll its progress while
// waiting, then record the outcome in the session state.
func (m *BatchManager) runOne(ctx context.Context, sessionID string, repo BatchRepo, emit func(BatchProgress)) error {
	w, err := m.client.Run(ctx, RunRequest{Source: repo.Source, Project: repo.Name})
	if err != nil {
		_, ferr := m.Fail(sessionID, repo.ID, err.Error())
		if ferr != nil {
			return ferr
		}
		emit(BatchProgress{
			SessionID: sessionID, RepoID: repo.ID, RepoName: repo.Name,
			RepoStatus: RepoStatusFailed, Message: err.Error(),
		})
		return err
	}

	type outcome struct {
		res *Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := w.Wait(ctx)
		done <- outcome{res: res, err: err}
	}()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case o := <-done:
			return m.finishRepo(sessionID, repo, w.JobID(), o.res, o.err, emit)
		case <-ticker.C:
			p, perr := w.Progress(ctx)
			if perr != nil {
				continue
			}
			cur, _ := m.Status(sessionID)
			bp := BatchProgress{
				SessionID: sessionID, RepoID: repo.ID, RepoName: repo.Name,
				RepoStatus: RepoStatusRunning, JobID: w.JobID(), Job: p,
			}
			if cur != nil {
				bp.Summary = *cur
			}
			emit(bp)
		case <-ctx.Done():
			// The workflow keeps unwinding through its own context; record
			// a failure so the repo is not left running in the session.
			_, ferr := m.Fail(sessionID, repo.ID, ctx.Err().Error())
			if ferr != nil {
				return ferr
			}
			return ctx.Err()
		}
	}
}

func (m *BatchManager) finishRepo(sessionID string, repo BatchRepo, jobID string, res *Result, runErr error, emit func(BatchProgress)) error {
	analysisDir := ""
	if res != nil {
		analysisDir = res.OutputDir
	}
	if runErr != nil {
		if _, err := m.Fail(sessionID, repo.ID, runErr.Error()); err != nil {
			return err
		}
		emit(BatchProgress{
			SessionID: sessionID, RepoID: repo.ID, RepoName: repo.Name,
			RepoStatus: RepoStatusFailed, JobID: jobID, Message: runErr.Error(),
		})
		return runErr
	}
	if _, err := m.Complete(sessionID, repo.ID, analysisDir, jobID); err != nil {
		return err
	}
	cur, _ := m.Status(sessionID)
	bp := BatchProgress{
		SessionID: sessionID, RepoID: repo.ID, RepoName: repo.Name,
		RepoStatus: RepoStatusDone, JobID: jobID,
		Message: "knowledge base generated",
	}
	if cur != nil {
		bp.Summary = *cur
	}
	emit(bp)
	return nil
}
