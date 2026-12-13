package scvsdk

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeJobFixture(t *testing.T, home, id, state string, events string) string {
	t.Helper()
	dir := jobDir(home, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	snapshot := `{"id":"` + id + `","state":"` + state + `","stage":"generating","pid":0,` +
		`"started_at":"2026-12-11T00:00:00Z","updated_at":"2026-12-11T00:01:00Z"}`
	if err := os.WriteFile(filepath.Join(dir, "job.json"), []byte(snapshot), 0o644); err != nil {
		t.Fatal(err)
	}
	// Deliberately append a torn final line: the reader must drop it.
	events += `{"id":"` + id + `","seq":99,"type":"stage_started"`
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadJobToleratesTornAppend(t *testing.T) {
	home := t.TempDir()
	lines := `{"id":"j_a","seq":1,"type":"stage_finished","stage":"preparing","detail":{"repo_path":"/src/repo"}}` + "\n" +
		`{"id":"j_a","seq":2,"type":"stage_finished","stage":"finalizing","detail":{"analysis_dir":"/out/analysis"}}` + "\n"
	writeJobFixture(t, home, "j_a", StateFailed, lines)

	snap, events, err := readJob(home, "j_a")
	if err != nil {
		t.Fatalf("readJob: %v", err)
	}
	if snap.State != StateFailed || snap.ID != "j_a" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2 (torn line dropped)", len(events))
	}
	source, analysis := recoverRunSource(events)
	if source != "/src/repo" || analysis != "/out/analysis" {
		t.Fatalf("recoverRunSource = %q, %q", source, analysis)
	}
}

func TestReadJobNotFound(t *testing.T) {
	if _, _, err := readJob(t.TempDir(), "missing"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("err = %v, want ErrJobNotFound", err)
	}
}

func TestListJobsNewestFirst(t *testing.T) {
	home := t.TempDir()
	writeJobFixture(t, home, "j_old", StateDone, "")
	writeJobFixture(t, home, "j_new", StateFailed, "")
	older := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	newer := time.Now().UTC().Format(time.RFC3339)
	writeSnapshotTime(t, home, "j_old", older)
	writeSnapshotTime(t, home, "j_new", newer)

	jobs, err := ListJobs(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || jobs[0].JobID != "j_new" {
		t.Fatalf("jobs = %+v", jobs)
	}
}

func writeSnapshotTime(t *testing.T, home, id, ts string) {
	t.Helper()
	path := filepath.Join(jobDir(home, id), "job.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["updated_at"] = ts
	out, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCancelJobRejectsTerminalState(t *testing.T) {
	home := t.TempDir()
	writeJobFixture(t, home, "j_done", StateDone, "")
	if _, err := CancelJob(home, "j_done"); !errors.Is(err, ErrJobNotCancellable) {
		t.Fatalf("err = %v, want ErrJobNotCancellable", err)
	}
}

func TestIsTerminal(t *testing.T) {
	for _, s := range []string{StateDone, StateFailed, StateCancelled, StateSkipped} {
		if !IsTerminal(s) {
			t.Fatalf("%q should be terminal", s)
		}
	}
	for _, s := range []string{"pending", "checking", "generating", ""} {
		if IsTerminal(s) {
			t.Fatalf("%q should not be terminal", s)
		}
	}
}
