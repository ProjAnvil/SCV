package scvsdk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testClient(t *testing.T) (*Client, string) {
	t.Helper()
	home := t.TempDir()
	c, err := New(context.Background(), Config{
		ScvHome: home, Provider: "openai", Model: "gpt-4o", APIKey: "test-key",
		Lang: "en",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c, home
}

func TestNewClient(t *testing.T) {
	c, home := testClient(t)
	if c.ScvHome() != home {
		t.Fatalf("ScvHome = %q, want %q", c.ScvHome(), home)
	}
	cfg := c.Config()
	if cfg.Provider != "openai" || cfg.Model != "gpt-4o" || cfg.Lang != "en" {
		t.Fatalf("effective config = %+v", cfg)
	}
	if cfg.APIKey != "***redacted***" {
		t.Fatalf("Config() leaked the key: %q", cfg.APIKey)
	}
	if c.Batch() == nil || c.Batch().Home != home {
		t.Fatal("Batch() did not bind to the client home")
	}
}

func TestNewRejectsIncompleteConfig(t *testing.T) {
	if _, err := New(context.Background(), Config{ScvHome: t.TempDir()}); !errors.Is(err, ErrConfigIncomplete) {
		t.Fatalf("err = %v, want ErrConfigIncomplete", err)
	}
	if _, err := New(context.Background(), Config{
		ScvHome: t.TempDir(), Provider: "openai", Model: "m", APIKey: "env:SCV_ABSENT_KEY_XYZ",
	}); !errors.Is(err, ErrAPIKeyUnresolved) {
		t.Fatalf("err = %v, want ErrAPIKeyUnresolved", err)
	}
}

func TestNativeCapabilitiesWithPackedAssets(t *testing.T) {
	t.Setenv("SCV_PERCEPTION_ROOT", "")
	t.Setenv("SCV_PERCEPTION_DIST", "")
	t.Setenv(EnvDocgenAssets, "")
	c, home := testClient(t)
	dist := filepath.Join(home, "perception", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(dist, "scv-perception")
	if err := os.WriteFile(native, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeAssets(t, filepath.Join(home, "perception", "docgen"), "en")
	t.Setenv("PATH", dist)
	cap, err := c.Capabilities(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(cap.Notes, " ")
	if !cap.AssetsReady || cap.Python3 || cap.NativeAnalyzer != native || cap.Languages.Runtime != native ||
		!strings.Contains(cap.Languages.Note, "native") || !strings.Contains(notes, "Python and uv are not required") {
		t.Fatalf("native capabilities: %+v", cap)
	}
}

func TestClientCapabilities(t *testing.T) {
	c, _ := testClient(t)
	c.cfg.Lang = "missing-locale" // Keep the checkout fallback out of in-repo test homes.
	cap, err := c.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if cap.SDKVersion != Version || cap.PerceiveContract != PerceiveContract {
		t.Fatalf("versions = %q / %q", cap.SDKVersion, cap.PerceiveContract)
	}
	if cap.Provider != "openai" || cap.Model != "gpt-4o" {
		t.Fatalf("model fields = %+v", cap)
	}
	if !cap.JobResume || !cap.BatchResume || cap.WocaResume {
		t.Fatalf("resume capabilities = %+v", cap)
	}
	if len(cap.WocaProviders) == 0 || len(cap.Languages.Known) != 6 {
		t.Fatalf("providers = %v, languages = %+v", cap.WocaProviders, cap.Languages)
	}
	if cap.AssetsReady {
		t.Fatal("assets should not be ready in an empty temp home")
	}
	if len(cap.Notes) < 3 {
		t.Fatalf("notes = %v", cap.Notes)
	}
}

func TestClientConfigureRoundTrip(t *testing.T) {
	c, home := testClient(t)
	if err := c.Configure(Config{
		Provider: "anthropic", Model: "claude-sonnet-4-5",
		APIKey: "env:SCV_WOCA_API_KEY", Languages: []string{"go", "rust"},
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	loaded, err := LoadConfig(ConfigPath(home), home)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Provider != "anthropic" || loaded.Model != "claude-sonnet-4-5" {
		t.Fatalf("loaded = %+v", loaded.Redacted())
	}
	if len(loaded.Languages) != 2 || loaded.Languages[0] != "go" {
		t.Fatalf("loaded languages = %v", loaded.Languages)
	}
	if loaded.APIKey != "env:SCV_WOCA_API_KEY" {
		t.Fatalf("loaded key ref = %q", loaded.APIKey)
	}
}

func TestRecoverRunSourceNeedsBothFields(t *testing.T) {
	if source, dir := recoverRunSource(nil); source != "" || dir != "" {
		t.Fatalf("empty events produced %q, %q", source, dir)
	}
	source, dir := recoverRunSource([]Event{
		{Detail: map[string]any{"repo_path": "/src"}},
	})
	if source != "/src" || dir != "" {
		t.Fatalf("partial events produced %q, %q", source, dir)
	}
}

func TestOpenAndStatusSnapshot(t *testing.T) {
	c, home := testClient(t)
	lines := `{"id":"j_snap","seq":1,"type":"stage_finished","stage":"preparing","detail":{"repo_path":"/src"}}` + "\n"
	writeJobFixture(t, home, "j_snap", StateDone, lines)
	w, err := c.Open(context.Background(), "j_snap")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if w.IsLive() || w.JobID() != "j_snap" {
		t.Fatalf("workflow = %+v", w)
	}
	st, err := w.Status(context.Background())
	if err != nil || st.State != StateDone {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if err := w.Cancel(context.Background()); !errors.Is(err, ErrSnapshotOnly) {
		t.Fatalf("Cancel err = %v, want ErrSnapshotOnly", err)
	}
	if _, err := w.Wait(context.Background()); !errors.Is(err, ErrSnapshotOnly) {
		t.Fatalf("Wait err = %v, want ErrSnapshotOnly", err)
	}
	p, err := w.Progress(context.Background())
	if err != nil || p.Percent != 100 {
		t.Fatalf("progress = %+v, %v", p, err)
	}
}

func TestResumeOnDoneReturnsSnapshot(t *testing.T) {
	c, home := testClient(t)
	writeJobFixture(t, home, "j_done", StateDone, "")
	w, err := c.Resume(context.Background(), "j_done")
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if w.IsLive() || w.JobID() != "j_done" {
		t.Fatalf("resume of a done job should be a snapshot: %+v", w)
	}
}

func TestResumeMissingSource(t *testing.T) {
	c, home := testClient(t)
	writeJobFixture(t, home, "j_bad", StateFailed, "")
	if _, err := c.Resume(context.Background(), "j_bad"); !errors.Is(err, ErrResumeMissingSource) {
		t.Fatalf("err = %v, want ErrResumeMissingSource", err)
	}
}
