package kit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEmbedded(t *testing.T) {
	k, err := Load("en", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(k.Skill, "name: scv") {
		t.Fatalf("SKILL.md body = %q", k.Skill[:min(80, len(k.Skill))])
	}
	if len(k.Templates) != 4 {
		t.Fatalf("templates = %d", len(k.Templates))
	}
	if k.References["run.md"] == "" {
		t.Fatal("references/run.md missing")
	}
	if len(k.Commands) != 4 {
		t.Fatalf("commands = %+v", k.Commands)
	}
	found := false
	for _, c := range k.Commands {
		if c.Name == "run" && c.Reference == "references/run.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("run command not parsed: %+v", k.Commands)
	}
}

func TestNamesEmbedded(t *testing.T) {
	names, err := Names("en")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"skills/en/SKILL.md": false, "skills/en/references/run.md": false, "skills/en/references/templates/README.template.md": false}
	for _, n := range names {
		if _, ok := want[n]; ok {
			want[n] = true
		}
	}
	for n, ok := range want {
		if !ok {
			t.Fatalf("embedded asset %s missing", n)
		}
	}
}

func TestLoadFromCheckout(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "skills", "en")
	if err := os.MkdirAll(filepath.Join(dir, "references", "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	skill := "---\nname: scv\ndescription: custom\n---\n\n| `run` | Run it | Read `references/run.md` |\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "references", "run.md"), []byte("# Custom run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "references", "templates", "README.template.md"), []byte("# T\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	k, err := Load("en", root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(k.Skill, "custom") || k.References["run.md"] != "# Custom run\n" {
		t.Fatalf("checkout kit not loaded: %+v", k)
	}
	if len(k.Commands) != 1 || k.Commands[0].Name != "run" {
		t.Fatalf("commands = %+v", k.Commands)
	}
	cfgRoot := filepath.Join(root, "woca")
	dest, err := Materialize(cfgRoot, "en", root)
	if err != nil {
		t.Fatal(err)
	}
	if dest != KitDir(cfgRoot) {
		t.Fatalf("dest = %q", dest)
	}
	for _, name := range []string{"SKILL.md", "references/run.md", "references/templates/README.template.md", "commands/run.md"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Fatalf("materialized %s: %v", name, err)
		}
	}
	doc, err := os.ReadFile(filepath.Join(dest, "commands", "run.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "# Custom run") || !strings.Contains(string(doc), "name: scv-run") {
		t.Fatalf("command doc = %q", doc)
	}
}

func TestLocateRejectsMissing(t *testing.T) {
	if _, err := Load("en", t.TempDir()); err == nil {
		t.Fatal("must reject a source without SKILL.md")
	}
}
