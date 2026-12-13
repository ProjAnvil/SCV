package scvsdk

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func newTestBatch(t *testing.T, count, size int, failFast bool) (*BatchManager, *BatchSession) {
	t.Helper()
	m := NewBatchManager(t.TempDir(), nil)
	var repos []RepoSpec
	for i := 0; i < count; i++ {
		repos = append(repos, RepoSpec{Type: "local", Path: "/src/repo" + string(rune('a'+i))})
	}
	s, err := m.Plan(BatchPlan{
		SessionID: "s_test", Repos: repos, BatchSize: size, FailFast: failFast,
	})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	return m, s
}

func TestBatchPlanSplitsIntoBatches(t *testing.T) {
	m, s := newTestBatch(t, 7, 3, false)
	if len(s.Repos) != 7 || len(s.Batches) != 3 {
		t.Fatalf("repos=%d batches=%d", len(s.Repos), len(s.Batches))
	}
	if len(s.Batches[0].RepoIDs) != 3 || len(s.Batches[2].RepoIDs) != 1 {
		t.Fatalf("batch sizes = %d, %d", len(s.Batches[0].RepoIDs), len(s.Batches[2].RepoIDs))
	}
	if s.Status != BatchStatusPlanned || s.Batches[0].Status != BatchStatePending {
		t.Fatalf("initial status = %q / %q", s.Status, s.Batches[0].Status)
	}
	if _, err := m.Load("s_test"); err != nil {
		t.Fatalf("session not persisted: %v", err)
	}
}

func TestBatchNextAndComplete(t *testing.T) {
	m, _ := newTestBatch(t, 5, 2, false)
	s, repos, err := m.Next("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 || s.CurrentBatchNum != 1 || s.Status != BatchStatusRunning {
		t.Fatalf("first next: repos=%d batch=%d status=%q", len(repos), s.CurrentBatchNum, s.Status)
	}
	// Calling Next again returns the same in-progress batch.
	_, again, err := m.Next("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 2 || again[0].ID != repos[0].ID {
		t.Fatalf("Next did not return the in-progress batch: %+v", again)
	}
	for _, r := range repos {
		if _, err := m.Complete("s_test", r.ID, "/out/"+r.ID, "j_"+r.ID); err != nil {
			t.Fatal(err)
		}
	}
	s, err = m.Load("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if s.Batches[0].Status != BatchStateDone {
		t.Fatalf("batch 1 status = %q", s.Batches[0].Status)
	}
	s2, repos2, err := m.Next("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if len(repos2) != 2 || s2.CurrentBatchNum != 2 {
		t.Fatalf("second next: repos=%d batch=%d", len(repos2), s2.CurrentBatchNum)
	}
	sum, err := m.Status("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Done != 2 || sum.Pending != 3 || sum.Running != 0 || sum.Total != 5 {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestBatchFailFastSkipsPending(t *testing.T) {
	m, _ := newTestBatch(t, 5, 2, true)
	_, repos, err := m.Next("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Fail("s_test", repos[0].ID, "model error"); err != nil {
		t.Fatal(err)
	}
	s, err := m.Load("s_test")
	if err != nil {
		t.Fatal(err)
	}
	skipped := 0
	for _, r := range s.Repos {
		if r.Status == RepoStatusSkipped {
			skipped++
		}
	}
	if skipped != 4 {
		t.Fatalf("skipped = %d, want 4", skipped)
	}
	if s.Status != BatchStatusFailed {
		t.Fatalf("session status = %q", s.Status)
	}
	sum, err := m.Resume("s_test")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Failed != 1 || sum.Skipped != 4 || sum.Pending != 0 {
		t.Fatalf("resume report = %+v", sum)
	}
	done, err := m.Done("s_test")
	if err != nil || !done {
		t.Fatalf("Done = %v, %v", done, err)
	}
}

func TestBatchListAndCleanupCandidates(t *testing.T) {
	m, _ := newTestBatch(t, 2, 1, false)
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].SessionID != "s_test" {
		t.Fatalf("list = %+v", list)
	}
	ids, err := m.CleanupCandidates(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 {
		t.Fatalf("fresh session listed as cleanup candidate: %v", ids)
	}
	if _, err := m.Load("absent"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("err = %v, want ErrSessionNotFound", err)
	}
}

func TestPlanFromConfigAndNameDerivation(t *testing.T) {
	home := t.TempDir()
	path := ConfigPath(home)
	cfgJSON := `{
		"batch_size": 2, "fail_fast": true,
		"repos": [
			{"type":"remote","url":"https://github.com/acme/alpha.git"},
			{"type":"local","path":"~/code/beta","project_name":"Beta Service"},
			{"type":"local","path":"/tmp/gamma"}
		]
	}`
	if err := os.WriteFile(path, []byte(cfgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewBatchManager(home, nil)
	s, err := m.PlanFromConfig(path, "s_cfg", 0, false, false)
	if err != nil {
		t.Fatalf("PlanFromConfig: %v", err)
	}
	if len(s.Repos) != 3 || s.BatchSize != 2 || !s.FailFast {
		t.Fatalf("session = %+v", s)
	}
	if s.Repos[0].Name != "alpha" || s.Repos[0].Source != "https://github.com/acme/alpha.git" {
		t.Fatalf("remote repo = %+v", s.Repos[0])
	}
	if s.Repos[1].Name != "Beta Service" || !strings.HasPrefix(s.Repos[1].Source, "/") {
		t.Fatalf("local repo = %+v", s.Repos[1])
	}
	if s.Repos[2].Name != "gamma" {
		t.Fatalf("derived name = %q", s.Repos[2].Name)
	}
}
