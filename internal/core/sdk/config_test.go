package scvsdk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigDefaults(t *testing.T) {
	home := t.TempDir()
	cfg, err := (Config{ScvHome: home, Provider: "openai", Model: "gpt-4o", APIKey: "k"}).withDefaults()
	if err != nil {
		t.Fatalf("withDefaults: %v", err)
	}
	if cfg.TimeoutS != defaultTimeoutS || cfg.Retry != defaultRetry || cfg.MaxTokens != defaultMaxTokens {
		t.Fatalf("unexpected numeric defaults: %+v", cfg)
	}
	if cfg.Lang != defaultLang {
		t.Fatalf("lang = %q, want %q", cfg.Lang, defaultLang)
	}
	if len(cfg.Languages) != len(languageTable) {
		t.Fatalf("languages = %v, want %d", cfg.Languages, len(languageTable))
	}
	if len(cfg.Extensions) != 1 || cfg.Extensions[0] != "springboot" {
		t.Fatalf("extensions = %v", cfg.Extensions)
	}
}

func TestConfigValidate(t *testing.T) {
	valid := Config{Provider: "anthropic", Model: "claude-sonnet-4-5", APIKey: "k"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	cases := []Config{
		{Model: "m", APIKey: "k"},
		{Provider: "p", APIKey: "k"},
		{Provider: "p", Model: "m"},
	}
	for i, c := range cases {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: incomplete config accepted", i)
		}
	}
	if !strings.Contains(valid.Redacted().APIKey, "redacted") {
		t.Fatal("Redacted did not mask a literal key")
	}
	if ref := (Config{APIKey: "env:FOO"}).Redacted().APIKey; ref != "env:FOO" {
		t.Fatalf("Redacted altered a reference: %q", ref)
	}
}

func TestResolveAPIKeyRefs(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, []byte("  secret-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCV_TEST_KEY", "secret-from-env")

	cases := []struct {
		in   string
		want string
	}{
		{"env:SCV_TEST_KEY", "secret-from-env"},
		{"file:" + keyFile, "secret-from-file"},
		{"literal-key", "literal-key"},
	}
	for _, c := range cases {
		got, err := (Config{APIKey: c.in}).resolveAPIKey()
		if err != nil {
			t.Fatalf("resolve %q: %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("resolve %q = %q, want %q", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", "env:SCV_MISSING_KEY_XYZ", "file:" + filepath.Join(dir, "absent")} {
		if _, err := (Config{APIKey: bad}).resolveAPIKey(); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestSaveConfigKeepsLiteralKeyOutOfConfig(t *testing.T) {
	home := t.TempDir()
	path := ConfigPath(home)
	if err := os.WriteFile(path, []byte(`{"lang":"en","custom":{"keep":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Provider: "openai", Model: "gpt-4o", APIKey: "super-secret",
		ScvHome: home, Lang: "zh", Languages: []string{"go", "rust"},
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "super-secret") {
		t.Fatal("literal API key leaked into config.json")
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["custom"]; !ok {
		t.Fatal("SaveConfig dropped an unrelated key")
	}
	sdkSection, ok := raw[modelConfigSection].(map[string]any)
	if !ok {
		t.Fatal("missing scvsdk section")
	}
	ref, _ := sdkSection["api_key"].(string)
	if !strings.HasPrefix(ref, "file:") {
		t.Fatalf("api_key = %q, want a file: reference", ref)
	}
	keyPath := strings.TrimPrefix(ref, "file:")
	stored, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	if string(stored) != "super-secret" {
		t.Fatalf("key file content = %q", stored)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(keyPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("key file mode = %o, want 600", info.Mode().Perm())
		}
	}
}

func TestLoadConfigRoundTrip(t *testing.T) {
	home := t.TempDir()
	path := ConfigPath(home)
	cfg := Config{
		Provider: "anthropic", BaseURL: "https://gw.example.com",
		Model: "claude-sonnet-4-5", APIKey: "env:SCV_WOCA_API_KEY",
		Lang: "en", TimeoutS: 300, Retry: 2,
		Languages: []string{"go"}, Extensions: []string{"springboot"},
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path, home)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Provider != cfg.Provider || loaded.Model != cfg.Model || loaded.BaseURL != cfg.BaseURL {
		t.Fatalf("loaded mismatch: %+v", loaded.Redacted())
	}
	if loaded.APIKey != "env:SCV_WOCA_API_KEY" {
		t.Fatalf("api key ref = %q", loaded.APIKey)
	}
	if loaded.TimeoutS != 300 || loaded.Retry != 2 || loaded.Lang != "en" {
		t.Fatalf("loaded scalars mismatch: %+v", loaded)
	}
	if len(loaded.Languages) != 1 || loaded.Languages[0] != "go" {
		t.Fatalf("loaded languages = %v", loaded.Languages)
	}
}

func TestValidateLanguagesUnknownAreReportedNotRejected(t *testing.T) {
	known, unknown := ValidateLanguages([]string{"go", "kotlin", "python"})
	if len(known) != 2 || len(unknown) != 1 || unknown[0] != "kotlin" {
		t.Fatalf("known=%v unknown=%v", known, unknown)
	}
	if got := DefaultLanguages(); len(got) != 6 {
		t.Fatalf("DefaultLanguages = %v", got)
	}
	if got := Languages(); len(got) != 6 || len(got[0].Suffixes) == 0 {
		t.Fatalf("Languages() = %+v", got)
	}
}
