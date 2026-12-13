// Package kit loads and materializes the SCV skill and command kit. SCV
// owns the source: the embedded tree in the binary, or an explicit
// checkout directory. woca's layered skill discovery is never the source.
package kit

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	scvroot "github.com/projanvil/scv"
)

// Command is one /scv subcommand declared in SKILL.md's command table.
type Command struct {
	Name      string
	Function  string
	Reference string
}

// Kit is one language's loaded assets, keyed by relative file name.
type Kit struct {
	Lang       string
	Skill      string
	References map[string]string
	Templates  map[string]string
	Examples   map[string]string
	Scripts    map[string]string
	Commands   []Command
}

// commandRow matches SKILL.md's "| `run` | ... | Read `references/run.md` |".
var commandRow = regexp.MustCompile(`^\|\s*` + "`" + `([^` + "`" + `]+)` + "`" + `\s*\|\s*([^|]+)\|\s*Read\s+` + "`" + `([^` + "`" + `]+)` + "`" + `\s*\|`)

// Load reads one language kit. An empty source uses the embedded tree;
// a source may be the checkout root (skills/<lang>) or that directory
// itself.
func Load(lang, source string) (*Kit, error) {
	if lang == "" {
		lang = "en"
	}
	var fsys, base fs.FS
	if strings.TrimSpace(source) == "" {
		base = scvroot.SkillFS
		sub, err := fs.Sub(base, path.Join(scvroot.SkillRoot, lang))
		if err != nil {
			return nil, fmt.Errorf("scvkit: embedded skills/%s: %w", lang, err)
		}
		fsys = sub
	} else {
		dir, baseDir, err := locate(source, lang)
		if err != nil {
			return nil, err
		}
		fsys, base = os.DirFS(dir), os.DirFS(baseDir)
	}
	k := &Kit{
		Lang:       lang,
		References: map[string]string{},
		Templates:  map[string]string{},
		Examples:   map[string]string{},
		Scripts:    map[string]string{},
	}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		text := string(data)
		switch {
		case p == "SKILL.md":
			k.Skill = text
		case strings.HasPrefix(p, "references/templates/"):
			k.Templates[filepath.Base(p)] = text
		case strings.HasPrefix(p, "references/"):
			k.References[strings.TrimPrefix(p, "references/")] = text
		case strings.HasPrefix(p, "examples/"):
			k.Examples[strings.TrimPrefix(p, "examples/")] = text
		case strings.HasPrefix(p, "scripts/"):
			k.Scripts[strings.TrimPrefix(p, "scripts/")] = text
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scvkit: read skills/%s: %w", lang, err)
	}
	if k.Skill == "" {
		return nil, fmt.Errorf("scvkit: skills/%s has no SKILL.md", lang)
	}
	if sub, err := fs.Sub(base, path.Join(scvroot.SkillRoot, "scripts")); err == nil {
		_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if data, err := fs.ReadFile(sub, p); err == nil {
				k.Scripts[p] = string(data)
			}
			return nil
		})
	}
	k.Commands = parseCommands(k.Skill)
	return k, nil
}

func locate(source, lang string) (string, string, error) {
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", "", fmt.Errorf("scvkit: resolve %q: %w", source, err)
	}
	candidates := []struct{ dir, base string }{
		{filepath.Join(abs, "skills", lang), abs},
		{filepath.Join(abs, lang), abs},
		{abs, filepath.Dir(filepath.Dir(abs))},
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c.dir, "SKILL.md")); err == nil {
			return c.dir, c.base, nil
		}
	}
	return "", "", fmt.Errorf("scvkit: no SKILL.md under %s (tried skills/%s, %s, .)", abs, lang, lang)
}

func parseCommands(skill string) []Command {
	var out []Command
	for _, line := range strings.Split(skill, "\n") {
		m := commandRow.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		out = append(out, Command{
			Name:      strings.TrimSpace(m[1]),
			Function:  strings.TrimSpace(m[2]),
			Reference: strings.TrimSpace(m[3]),
		})
	}
	return out
}

// KitDir is the materialized skill directory under one woca config root.
func KitDir(root string) string {
	return filepath.Join(root, ".woca", "skills", "scv")
}

// Materialize writes the kit into <root>/.woca/skills/scv/ so the woca
// Skill tool has one explicitly chosen source. command documents are
// emitted from the SKILL.md command table and their references.
func Materialize(root, lang, source string) (string, error) {
	k, err := Load(lang, source)
	if err != nil {
		return "", err
	}
	dest := KitDir(root)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", fmt.Errorf("scvkit: create %s: %w", dest, err)
	}
	write := func(rel, text string) error {
		p := filepath.Join(dest, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return os.WriteFile(p, []byte(text), 0o644)
	}
	if err := write("SKILL.md", k.Skill); err != nil {
		return "", err
	}
	for name, text := range k.References {
		if err := write("references/"+name, text); err != nil {
			return "", err
		}
	}
	for name, text := range k.Templates {
		if err := write("references/templates/"+name, text); err != nil {
			return "", err
		}
	}
	for name, text := range k.Examples {
		if err := write("examples/"+name, text); err != nil {
			return "", err
		}
	}
	for name, text := range k.Scripts {
		if err := write("scripts/"+name, text); err != nil {
			return "", err
		}
	}
	for _, c := range k.Commands {
		body := k.References[strings.TrimPrefix(c.Reference, "references/")]
		if body == "" {
			continue
		}
		doc := fmt.Sprintf("---\nname: scv-%s\ndescription: %s\n---\n\n%s", c.Name, c.Function, body)
		if err := write("commands/"+c.Name+".md", doc); err != nil {
			return "", err
		}
	}
	return dest, nil
}

// Names returns the sorted embedded asset paths for one language. The
// scv kit list command uses it to prove what the binary carries.
func Names(lang string) ([]string, error) {
	sub, err := fs.Sub(scvroot.SkillFS, path.Join(scvroot.SkillRoot, lang))
	if err != nil {
		return nil, err
	}
	var out []string
	err = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, path.Join(scvroot.SkillRoot, lang, p))
		}
		return err
	})
	sort.Strings(out)
	return out, err
}
