package scvsdk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakePerceiveScript is a standalone stand-in for perceive.py. It writes
// a minimal structure.json and prints the single-line JSON contract the
// engine parses. It never runs uv, tree-sitter, or the loader.
const fakePerceiveScript = `import json, os, sys
analysis = sys.argv[2]
os.makedirs(analysis, exist_ok=True)
with open(os.path.join(analysis, "structure.json"), "w") as f:
    json.dump({"nodes": [], "edges": []}, f)
print(json.dumps({
    "status": "ok",
    "structure_summary": "3 files, 1 type, 2 methods",
    "counts": {"files": 3, "types": 1, "methods": 2},
}))
`

// TestRunPipelineGeneratesDocuments exercises the whole chain: the SDK
// Client, the supervisor facade, the SCV run pipeline, the durable job
// log, and the SDK's document generator. A fake perceive script and a fake
// model invoker keep it hermetic (no uv, no tree-sitter, no LLM).
func TestRunPipelineGeneratesDocuments(t *testing.T) {
	home := t.TempDir()
	perception := filepath.Join(home, "perception")
	if err := os.MkdirAll(perception, 0o755); err != nil {
		t.Fatal(err)
	}
	assets := filepath.Join(home, "assets")
	writeAssets(t, assets, "en")
	fakePerceive := filepath.Join(home, "fake_perceive.py")
	if err := os.WriteFile(fakePerceive, []byte(fakePerceiveScript), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SCV_PERCEPTION_ROOT", perception)
	t.Setenv("SCV_DOCGEN_ASSETS", assets)
	t.Setenv("SCV_ENGINE_TEST_PERCEIVE", fakePerceive)

	c, err := New(context.Background(), Config{
		ScvHome: home, Provider: "openai", Model: "gpt-4o", APIKey: "test-key", Lang: "en",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	inv := &fakeInvoker{replies: []string{"# README", "# SUMMARY", "# ARCHITECTURE", "# FILE INDEX"}}
	c.invoker = inv

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	w, err := c.Run(ctx, RunRequest{Source: repo, Project: "demo", Lang: "en"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	res, err := w.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if res.State != StateDone {
		t.Fatalf("run state = %q, want done", res.State)
	}
	if inv.calls != 4 {
		t.Fatalf("model invocations = %d, want 4", inv.calls)
	}
	if len(res.Docs) != 4 {
		t.Fatalf("docs = %v", res.Docs)
	}
	for i, doc := range documentNames {
		data, err := os.ReadFile(filepath.Join(res.OutputDir, doc.File))
		if err != nil {
			t.Fatalf("read %s: %v", doc.File, err)
		}
		if string(data) != inv.replies[i] {
			t.Fatalf("%s = %q", doc.File, data)
		}
	}
	if _, err := os.Stat(filepath.Join(res.OutputDir, perceptionSummaryFile)); err != nil {
		t.Fatalf("perception summary artifact missing: %v", err)
	}

	events, err := w.Events(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	docStarts, docFinishes := 0, 0
	for _, ev := range events {
		if ev.Stage == StageGenerating {
			if _, ok := ev.Detail["doc"]; ok {
				switch ev.Type {
				case EventStageStarted:
					docStarts++
				case EventStageFinished:
					docFinishes++
				}
			}
		}
	}
	if docStarts != 4 || docFinishes != 4 {
		t.Fatalf("document events: started=%d finished=%d", docStarts, docFinishes)
	}
	if !strings.Contains(inv.lastSys, "finished Markdown document") {
		t.Fatalf("generator did not deliver the document system prompt: %q", inv.lastSys)
	}

	p, err := w.Progress(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p.State != StateDone || p.Percent != 100 || p.DoneDocs != 4 {
		t.Fatalf("progress = %+v", p)
	}

	// The durable log is readable from a fresh, read-only client: this is
	// what `scvkb status` and cross-process resume rely on.
	readOnly := NewReadOnly(home)
	attached, err := readOnly.Open(context.Background(), w.JobID())
	if err != nil {
		t.Fatalf("Open from a fresh client: %v", err)
	}
	st, err := attached.Status(context.Background())
	if err != nil || st.State != StateDone {
		t.Fatalf("attached status = %+v, %v", st, err)
	}
}

// TestResumeSkipsFinishedDocuments verifies the resume contract: a new
// run is started with the original source and analysis dir, and documents
// whose output files already exist are not regenerated.
func TestResumeSkipsFinishedDocuments(t *testing.T) {
	home := t.TempDir()
	perception := filepath.Join(home, "perception")
	if err := os.MkdirAll(perception, 0o755); err != nil {
		t.Fatal(err)
	}
	assets := filepath.Join(home, "assets")
	writeAssets(t, assets, "en")
	fakePerceive := filepath.Join(home, "fake_perceive.py")
	if err := os.WriteFile(fakePerceive, []byte(fakePerceiveScript), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCV_PERCEPTION_ROOT", perception)
	t.Setenv("SCV_DOCGEN_ASSETS", assets)
	t.Setenv("SCV_ENGINE_TEST_PERCEIVE", fakePerceive)

	c, err := New(context.Background(), Config{
		ScvHome: home, Provider: "openai", Model: "gpt-4o", APIKey: "test-key", Lang: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	inv := &fakeInvoker{}
	c.invoker = inv

	// Seed a failed job whose event log carries both recovery fields.
	analysis := filepath.Join(home, "analysis", "demo")
	if err := os.MkdirAll(analysis, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(analysis, "README.md"), []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(analysis, "SUMMARY.md"), []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	lines := `{"id":"j_seed","seq":1,"type":"stage_finished","stage":"preparing","detail":{"repo_path":"` + repo + `"}}` + "\n" +
		`{"id":"j_seed","seq":2,"type":"stage_finished","stage":"finalizing","detail":{"analysis_dir":"` + analysis + `"}}` + "\n"
	writeJobFixture(t, home, "j_seed", StateFailed, lines)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	w, err := c.Resume(ctx, "j_seed")
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if w.ResumedFrom() != "j_seed" {
		t.Fatalf("ResumedFrom = %q", w.ResumedFrom())
	}
	res, err := w.Wait(ctx)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if res.State != StateDone {
		t.Fatalf("resumed state = %q", res.State)
	}
	if inv.calls != 2 {
		t.Fatalf("model invocations on resume = %d, want 2 (two documents skipped)", inv.calls)
	}
	data, err := os.ReadFile(filepath.Join(analysis, "README.md"))
	if err != nil || string(data) != "existing" {
		t.Fatalf("resume overwrote README.md: %q, %v", data, err)
	}
	events, err := w.Events(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	resumed := 0
	for _, ev := range events {
		if ev.Type == EventStageFinished && ev.Stage == StageGenerating {
			if v, ok := ev.Detail["resumed"].(bool); ok && v {
				resumed++
			}
		}
	}
	if resumed != 2 {
		t.Fatalf("resumed finish events = %d, want 2", resumed)
	}
}
