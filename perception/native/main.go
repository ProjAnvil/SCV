package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/go"
	"github.com/odvcencio/gotreesitter/grammars/java"
	"github.com/odvcencio/gotreesitter/grammars/javascript"
	"github.com/odvcencio/gotreesitter/grammars/python"
	"github.com/odvcencio/gotreesitter/grammars/rust"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

type grammar struct {
	name string
	load func() *ts.Language
}

var grammars = map[string]grammar{
	".go": {"go", golang.Language}, ".java": {"java", java.Language}, ".py": {"python", python.Language},
	".rs": {"rust", rust.Language}, ".tsx": {"typescript", tsx.Language},
}

func init() {
	for _, ext := range []string{".js", ".jsx", ".cjs", ".mjs"} {
		grammars[ext] = grammar{"javascript", javascript.Language}
	}
	for _, ext := range []string{".ts", ".cts", ".mts"} {
		grammars[ext] = grammar{"typescript", typescript.Language}
	}
}

type config struct {
	Languages  []string `json:"structure_languages"`
	Extensions []string `json:"structure_extensions"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "scv-perception:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 && args[0] == "--languages" {
		byName := map[string][]string{}
		for suffix, g := range grammars {
			byName[g.name] = append(byName[g.name], suffix)
		}
		for _, suffixes := range byName {
			slices.Sort(suffixes)
		}
		return json.MarshalWrite(os.Stdout, map[string]any{"suffixes": byName, "languages": slices.Sorted(maps.Keys(byName)), "extensions": []string{"springboot", "fastapi"}}, json.Deterministic(true))
	}
	if len(args) != 2 {
		return errors.New("usage: scv-perception REPO OUT_JSON")
	}
	root := filepath.Clean(args[0])
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", root)
	}
	var cfg config
	if file := os.Getenv("SCV_PERCEPTION_CONFIG"); file != "" {
		b, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			b = []byte("{}")
		} else if err != nil {
			return err
		}
		if err = json.Unmarshal(b, &cfg); err != nil {
			return fmt.Errorf("config: %w", err)
		}
	}
	b := newBuilder()
	b.spring = cfg.Extensions == nil || slices.Contains(cfg.Extensions, "springboot")
	b.fastAPI = cfg.Extensions == nil || slices.Contains(cfg.Extensions, "fastapi")
	parsers := map[string]*ts.Parser{}
	err = fs.WalkDir(os.DirFS(root), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"node_modules", "__pycache__", "venv", "env", "dist", "build", "target", "vendor", "testdata", "out"}, d.Name())) {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(path.Ext(rel))
		spec, ok := grammars[ext]
		if !ok || !d.Type().IsRegular() || cfg.Languages != nil && !slices.Contains(cfg.Languages, spec.name) {
			return nil
		}
		if spec.name != "go" && (strings.Contains("/"+rel, "/test/") || strings.Contains("/"+rel, "/tests/")) {
			return nil
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return err
		}
		if bytes.IndexByte(data, 0) >= 0 {
			return nil
		}
		lang := spec.load()
		if parsers[ext] == nil {
			parsers[ext] = ts.NewParser(lang)
		}
		s := source{builder: b, lang: lang, name: spec.name, data: data, path: rel, file: "file:" + rel}
		if err = s.parse(root, parsers[ext]); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	g := b.finish()
	out, err := json.Marshal(g, json.Deterministic(true))
	if err != nil {
		return err
	}
	return os.WriteFile(args[1], out, 0644)
}
