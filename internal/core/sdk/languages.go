package scvsdk

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os/exec"
	"time"
)

// NativeRegistry reads the installed variant rather than assuming Full.
func NativeRegistry(ctx context.Context, path string) ([]LanguageInfo, []string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, path, "--languages").Output()
	if err != nil {
		return nil, nil, err
	}
	var result struct {
		Languages  []string            `json:"languages"`
		Suffixes   map[string][]string `json:"suffixes"`
		Extensions []string            `json:"extensions"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, nil, err
	}
	if len(result.Languages) == 0 {
		return nil, nil, errors.New("native registry contains no languages")
	}
	var list []LanguageInfo
	for _, name := range result.Languages {
		list = append(list, LanguageInfo{Name: name, Suffixes: result.Suffixes[name], ExtractorPath: path})
	}
	return list, result.Extensions, nil
}

// LanguageInfo mirrors one row of perception/analyzer/structure/langs.py.
// The table is a static SDK-side view of the runtime registry: the Python
// analyzer remains the source of truth. Adding a language there needs no
// SDK code change; only this mirror needs refreshing for display.
type LanguageInfo struct {
	Name          string   `json:"name"`
	Suffixes      []string `json:"suffixes"`
	SkipTestDirs  bool     `json:"skip_test_dirs"`
	IdentityRoot  string   `json:"identity_root"`
	FQNSource     string   `json:"fqn_source"`
	ExtractorPath string   `json:"extractor_path"`
}

var languageTable = []LanguageInfo{
	{
		Name: "java", Suffixes: []string{".java"}, SkipTestDirs: false,
		IdentityRoot:  "src/main/java source roots",
		FQNSource:     "package declaration + imports",
		ExtractorPath: "perception/analyzer/structure/java_extractor.py",
	},
	{
		Name: "python", Suffixes: []string{".py"}, SkipTestDirs: true,
		IdentityRoot:  "deepest package root (__init__.py)",
		FQNSource:     "import X.Y resolved against module tree",
		ExtractorPath: "perception/analyzer/structure/python_extractor.py",
	},
	{
		Name: "javascript", Suffixes: []string{".js", ".jsx", ".mjs", ".cjs"}, SkipTestDirs: true,
		IdentityRoot:  "repository root",
		FQNSource:     "relative module specifiers",
		ExtractorPath: "perception/analyzer/structure/jsts_extractor.py",
	},
	{
		Name: "typescript", Suffixes: []string{".ts", ".tsx", ".mts", ".cts"}, SkipTestDirs: true,
		IdentityRoot:  "repository root",
		FQNSource:     "relative module specifiers + import type",
		ExtractorPath: "perception/analyzer/structure/jsts_extractor.py",
	},
	{
		Name: "go", Suffixes: []string{".go"}, SkipTestDirs: false,
		IdentityRoot:  "declaring package directory",
		FQNSource:     "import literals resolved to in-repo package paths",
		ExtractorPath: "perception/analyzer/structure/go_extractor.py",
	},
	{
		Name: "rust", Suffixes: []string{".rs"}, SkipTestDirs: true,
		IdentityRoot:  "crate root (src/main.rs / src/lib.rs)",
		FQNSource:     "mod tree + use paths",
		ExtractorPath: "perception/analyzer/structure/rust_extractor.py",
	},
}

var extensionTable = []string{"springboot"}

// DefaultLanguages returns the six shipped structure languages.
func DefaultLanguages() []string {
	out := make([]string, 0, len(languageTable))
	for _, l := range languageTable {
		out = append(out, l.Name)
	}
	return out
}

// DefaultExtensions returns the shipped structure extensions.
func DefaultExtensions() []string {
	return append([]string(nil), extensionTable...)
}

// Languages returns the SDK-side mirror of the runtime language registry.
func Languages() []LanguageInfo {
	out := make([]LanguageInfo, 0, len(languageTable))
	for _, l := range languageTable {
		cp := l
		cp.Suffixes = append([]string(nil), l.Suffixes...)
		out = append(out, cp)
	}
	return out
}

// Extensions returns the SDK-side mirror of the runtime extension registry.
func Extensions() []string { return DefaultExtensions() }

// ValidateLanguages splits names into known and unknown. Unknown names
// are reported but not rejected: perceive.py warns and drops them, and a
// newer runtime may register a language this SDK mirror does not know.
func ValidateLanguages(names []string) (known, unknown []string) {
	return ValidateRegistry(names, languageTable)
}

func ValidateRegistry(names []string, registry []LanguageInfo) (known, unknown []string) {
	set := map[string]bool{}
	for _, l := range registry {
		set[l.Name] = true
	}
	for _, n := range names {
		if set[n] {
			known = append(known, n)
		} else {
			unknown = append(unknown, n)
		}
	}
	return known, unknown
}

// ValidateExtensions splits extension names into known and unknown.
func ValidateExtensions(names []string) (known, unknown []string) {
	set := map[string]bool{}
	for _, e := range extensionTable {
		set[e] = true
	}
	for _, n := range names {
		if set[n] {
			known = append(known, n)
		} else {
			unknown = append(unknown, n)
		}
	}
	return known, unknown
}

// LanguageSummary is the diagnostics shape returned by Capabilities.
type LanguageSummary struct {
	Configured []string `json:"configured"`
	Known      []string `json:"known"`
	Unknown    []string `json:"unknown"`
	Runtime    string   `json:"runtime_registry"`
	Note       string   `json:"note"`
}

func summarizeLanguages(cfg Config, runtimeRoot string) LanguageSummary {
	known, unknown := ValidateLanguages(cfg.Languages)
	return LanguageSummary{
		Configured: append([]string(nil), cfg.Languages...),
		Known:      known,
		Unknown:    unknown,
		Runtime:    runtimeRoot,
		Note:       "Language names reflect the SDK registry; runtime discovery is unavailable.",
	}
}
