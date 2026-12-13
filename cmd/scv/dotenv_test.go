package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	body := "# comment\n" +
		"SCV_TEST_PLAIN=value\n" +
		"export SCV_TEST_EXPORT=exported\n" +
		"SCV_TEST_QUOTED=\"quoted value\"\n" +
		"SCV_TEST_SINGLE='single value'\n" +
		"SCV_TEST_INLINE=value # trailing note\n" +
		"SCV_TEST_EMPTY=\n" +
		"NO_EQUALS_SIGN\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	keys := []string{"SCV_TEST_PLAIN", "SCV_TEST_EXPORT", "SCV_TEST_QUOTED", "SCV_TEST_SINGLE", "SCV_TEST_INLINE", "SCV_TEST_EMPTY"}
	for _, k := range keys {
		t.Setenv(k, "__sentinel__")
		_ = os.Unsetenv(k)
	}
	n, err := loadDotEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(keys) {
		t.Fatalf("loaded %d values, want %d", n, len(keys))
	}
	want := map[string]string{
		"SCV_TEST_PLAIN":  "value",
		"SCV_TEST_EXPORT": "exported",
		"SCV_TEST_QUOTED": "quoted value",
		"SCV_TEST_SINGLE": "single value",
		"SCV_TEST_INLINE": "value",
		"SCV_TEST_EMPTY":  "",
	}
	for k, v := range want {
		if got := os.Getenv(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestLoadDotEnvKeepsExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("SCV_TEST_KEEP=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCV_TEST_KEEP", "from-shell")
	n, err := loadDotEnv(path)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("loaded %d values, want 0", n)
	}
	if got := os.Getenv("SCV_TEST_KEEP"); got != "from-shell" {
		t.Fatalf("SCV_TEST_KEEP = %q", got)
	}
}

func TestResolveEnvFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, explicit := resolveEnvFile(path); got != path || !explicit {
		t.Fatalf("explicit: got %q, explicit=%v", got, explicit)
	}
	t.Setenv("SCV_ENV_FILE", path)
	if got, explicit := resolveEnvFile(""); got != path || !explicit {
		t.Fatalf("SCV_ENV_FILE: got %q, explicit=%v", got, explicit)
	}
	_ = os.Unsetenv("SCV_ENV_FILE")
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	got, explicit := resolveEnvFile("")
	wantResolved, _ := filepath.EvalSymlinks(path)
	gotResolved, _ := filepath.EvalSymlinks(got)
	if gotResolved != wantResolved || explicit {
		t.Fatalf("cwd search: got %q, explicit=%v, want %q", got, explicit, path)
	}
}
