package scvsdk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	lcmessages "github.com/projanvil/langchain-golang/core/messages"
	"github.com/projanvil/scv/internal/core/supervisor"
)

type fakeInvoker struct {
	replies []string
	errs    []error
	calls   int
	lastSys string
	lastUsr string
}

func (f *fakeInvoker) Invoke(ctx context.Context, msgs []lcmessages.Message) ([]lcmessages.Message, error) {
	i := f.calls
	f.calls++
	f.lastSys, f.lastUsr = splitMessages(msgs)
	if i < len(f.errs) && f.errs[i] != nil {
		return nil, f.errs[i]
	}
	text := "generated document"
	if i < len(f.replies) && f.replies[i] != "" {
		text = f.replies[i]
	}
	return []lcmessages.Message{lcmessages.AI(text)}, nil
}

func writeAssets(t *testing.T, root, lang string) {
	t.Helper()
	dir := filepath.Join(root, langDir(lang))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "project-analyzer.md"), []byte("# analyzer instructions"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, doc := range documentNames {
		p := filepath.Join(dir, templateName(doc.File))
		if err := os.WriteFile(p, []byte("# template "+doc.Slug), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func testGenerator(inv documentInvoker, root string, skip bool) *knowledgeGenerator {
	return &knowledgeGenerator{
		invoker:      inv,
		assetsRoot:   root,
		lang:         "en",
		timeout:      5 * time.Second,
		retry:        0,
		skipExisting: skip,
	}
}

func TestSplitMessages(t *testing.T) {
	msgs := []lcmessages.Message{
		lcmessages.System("system one"),
		lcmessages.Human("user one"),
		lcmessages.System("system two"),
		lcmessages.AI("assistant text"),
	}
	sys, usr := splitMessages(msgs)
	if sys != "system one\n\nsystem two" {
		t.Fatalf("system = %q", sys)
	}
	if !strings.Contains(usr, "user one") || !strings.Contains(usr, "assistant text") {
		t.Fatalf("user = %q", usr)
	}
	if _, err := (&wocaInvoker{}).Invoke(context.Background(), nil); err == nil {
		t.Fatal("empty prompt should fail")
	}
}

func TestDirectGenerationUsesBoundedSourceAndSortedSkeleton(t *testing.T) {
	t.Setenv(EnvDocgenAssets, "")
	home := t.TempDir()
	root := filepath.Join(home, "perception", "docgen")
	writeAssets(t, root, "en")
	inv := &fakeInvoker{}
	g := testGenerator(inv, root, false)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "orders.go"), []byte("package demo\nfunc Place() { persistOrder() }"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, "private.go")
	if err := os.WriteFile(outside, []byte("privateText"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "alias.go")); err != nil {
		t.Fatal(err)
	}
	nodes := []string{
		`{"label":"File","props":{"path":"orders.go"}}`,
		`{"label":"File","props":{"path":"alias.go"}}`,
		`{"label":"Bean","props":{"name":"orderService"}}`,
		`{"label":"Type","props":{"name":"OrderStore"}}`,
		`{"label":"Method","props":{"name":"Place","signature":"func Place()","path":"orders.go","line":2}}`,
	}
	for i := range 1000 {
		nodes = append(nodes, fmt.Sprintf(`{"label":"Method","props":{"name":"z%d%s"}}`, i, strings.Repeat("x", 400)))
	}
	path := filepath.Join(home, "structure.json")
	var first string
	for i := range 2 {
		if err := os.WriteFile(path, []byte(`{"nodes":[`+strings.Join(nodes, ",")+`]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := g.Generate(t.Context(), repo, home, path, nil, nil); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"orderService", "OrderStore", "func Place()", "orders.go:2", "persistOrder", "omitted"} {
			if !strings.Contains(inv.lastUsr, want) {
				t.Fatalf("missing %q", want)
			}
		}
		if len(inv.lastUsr) > 32<<10 || strings.Contains(inv.lastUsr, "privateText") || (i > 0 && first != inv.lastUsr) {
			t.Fatal("unbounded, unsafe or unstable evidence")
		}
		first = inv.lastUsr
		slices.Reverse(nodes)
	}
}

func TestGenerateFourDocuments(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	writeAssets(t, assets, "en")
	analysis := filepath.Join(root, "analysis")
	inv := &fakeInvoker{replies: []string{"R", "S", "A", "F"}}
	g := testGenerator(inv, assets, false)
	var events []supervisor.Event
	paths, err := g.Generate(context.Background(), filepath.Join(root, "repo"), analysis,
		filepath.Join(analysis, "structure.json"),
		map[string]any{"counts": map[string]any{"files": 12}},
		func(ev supervisor.Event) { events = append(events, ev) })
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(paths) != 4 || inv.calls != 4 {
		t.Fatalf("paths=%d calls=%d", len(paths), inv.calls)
	}
	for i, doc := range documentNames {
		data, err := os.ReadFile(filepath.Join(analysis, doc.File))
		if err != nil {
			t.Fatalf("read %s: %v", doc.File, err)
		}
		want := inv.replies[i]
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", doc.File, data, want)
		}
	}
	if len(events) != 8 {
		t.Fatalf("events = %d, want 8", len(events))
	}
	for i, ev := range events {
		if ev.Stage != StageGenerating {
			t.Fatalf("event %d stage = %q", i, ev.Stage)
		}
		if _, ok := ev.Detail["doc"]; !ok {
			t.Fatalf("event %d has no doc detail", i)
		}
	}
	if !strings.Contains(inv.lastSys, "finished Markdown document") {
		t.Fatalf("system prompt = %q", inv.lastSys)
	}
	if !strings.Contains(inv.lastUsr, "Output template") || !strings.Contains(inv.lastUsr, "files") {
		t.Fatalf("user prompt missing summary or template: %q", inv.lastUsr)
	}
	if _, err := os.Stat(filepath.Join(analysis, perceptionSummaryFile)); err != nil {
		t.Fatalf("perception summary artifact missing: %v", err)
	}
}

func TestGenerateSkipsExistingOnResume(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	writeAssets(t, assets, "en")
	analysis := filepath.Join(root, "analysis")
	if err := os.MkdirAll(analysis, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"README.md", "SUMMARY.md"} {
		if err := os.WriteFile(filepath.Join(analysis, name), []byte("already generated"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inv := &fakeInvoker{}
	g := testGenerator(inv, assets, true)
	var events []supervisor.Event
	paths, err := g.Generate(context.Background(), root, analysis, "", nil,
		func(ev supervisor.Event) { events = append(events, ev) })
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if inv.calls != 2 {
		t.Fatalf("calls = %d, want 2 (two documents skipped)", inv.calls)
	}
	if len(paths) != 4 {
		t.Fatalf("paths = %d, want 4", len(paths))
	}
	resumed := 0
	for _, ev := range events {
		if ev.Type == EventStageFinished {
			if v, ok := ev.Detail["resumed"].(bool); ok && v {
				resumed++
			}
		}
	}
	if resumed != 2 {
		t.Fatalf("resumed finish events = %d, want 2", resumed)
	}
	data, err := os.ReadFile(filepath.Join(analysis, "README.md"))
	if err != nil || string(data) != "already generated" {
		t.Fatalf("resume overwrote an existing document: %q, %v", data, err)
	}
}

func TestGenerateRetriesAndReportsFailure(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	writeAssets(t, assets, "en")
	analysis := filepath.Join(root, "analysis")

	inv := &fakeInvoker{errs: []error{errors.New("first"), errors.New("second")}}
	g := testGenerator(inv, assets, false)
	g.retry = 2
	var events []supervisor.Event
	paths, err := g.Generate(context.Background(), root, analysis, "", nil,
		func(ev supervisor.Event) { events = append(events, ev) })
	if err != nil {
		t.Fatalf("Generate should succeed on the third attempt: %v", err)
	}
	if len(paths) != 4 {
		t.Fatalf("paths = %d", len(paths))
	}
	starts := 0
	for _, ev := range events {
		if ev.Type == EventStageStarted {
			starts++
		}
	}
	if starts != 6 {
		t.Fatalf("stage_started events = %d, want 6 (3 attempts + 3 documents)", starts)
	}

	alwaysFail := &fakeInvoker{errs: []error{
		errors.New("a"), errors.New("b"), errors.New("c"),
	}}
	g2 := testGenerator(alwaysFail, assets, false)
	if _, err := g2.Generate(context.Background(), root, filepath.Join(root, "other"), "", nil, nil); err == nil {
		t.Fatal("expected failure when all attempts fail")
	}
}

func TestStripCodeFenceAndAgentDetection(t *testing.T) {
	if got := stripCodeFence("```markdown\n# Doc\n\nBody\n```"); got != "# Doc\n\nBody" {
		t.Fatalf("stripCodeFence = %q", got)
	}
	if got := stripCodeFence("# Doc\n"); got != "# Doc" {
		t.Fatalf("plain text = %q", got)
	}
	if !looksLikeAgentReply("I'll start by scanning the repository.\n\n<｜｜DSML｜｜ calls>") {
		t.Fatal("DSML tool call not detected")
	}
	if !looksLikeAgentReply("Let me read the files first.") {
		t.Fatal("preamble not detected")
	}
	if looksLikeAgentReply("# Project README\n\n## What is this project?\n") {
		t.Fatal("real document rejected")
	}
}

func TestGenerateRejectsAgentReply(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	writeAssets(t, assets, "en")
	analysis := filepath.Join(root, "analysis")
	inv := &fakeInvoker{replies: []string{
		"I'll start by scanning the repository.\n\n<｜｜DSML｜｜ calls>\n<｜｜DSML｜｜ invoke name=\"Read\">\n</｜｜DSML｜｜ calls>",
	}}
	g := testGenerator(inv, assets, false)
	_, err := g.Generate(context.Background(), filepath.Join(root, "repo"), analysis, "", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "agent reply") {
		t.Fatalf("Generate error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(analysis, "README.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("agent reply was written as a document")
	}
}

func TestRenderSummaryFallbacks(t *testing.T) {
	if got := renderSummary(nil); got != "(no structure summary)" {
		t.Fatalf("nil summary = %q", got)
	}
	if got := renderSummary(map[string]any{"structure_summary": "pre-rendered"}); got != "pre-rendered" {
		t.Fatalf("string summary = %q", got)
	}
	if got := renderSummary(map[string]any{"counts": map[string]any{"files": 3}}); !strings.Contains(got, "files") {
		t.Fatalf("counts summary = %q", got)
	}
}
