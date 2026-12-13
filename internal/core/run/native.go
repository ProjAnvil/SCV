package run

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/projanvil/scv/internal/core/config"
	"github.com/projanvil/scv/internal/core/env"
	"github.com/projanvil/scv/internal/core/job"
)

// The Go analyzer and loader are siblings in one platform bundle. Neither
// runs inside the target worktree or needs a package manager at runtime.
func runNative(ctx context.Context, em *emitter, cfg *config.Config, e *env.Env, p *prepared, lang string, enabled bool) (map[string]any, error) {
	t := &tierTracker{em: em, analysisDir: p.analysisDir, structureOn: enabled, queryOn: true}
	fail := func(err error) (map[string]any, error) {
		if ctx.Err() != nil {
			return nil, t.cancel(ctx.Err())
		}
		return nil, analyzerFailure(em, t, "", err.Error())
	}
	t.start(string(job.StateDetecting))
	tiers := map[string]any{"json": false, "vg": false, "mcp_hint": false}
	artifacts := map[string]any{"structure_json": nil, "structure_vg": nil}
	result := map[string]any{
		"status": "skipped", "reason": "disabled", "tiers": tiers, "artifacts": artifacts,
		"counts": nil, "structure_summary": nil, "mcp_add": nil, "footnote": "",
	}
	jsonPath := filepath.Join(p.analysisDir, "structure.json")
	vgPath := filepath.Join(p.analysisDir, "structure.vg")
	for _, path := range []string{jsonPath, vgPath, filepath.Join(p.analysisDir, "perception.log")} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
	}
	if !enabled {
		t.detectFinish("disabled")
		return result, nil
	}
	root, err := filepath.EvalSymlinks(p.repoPath)
	if err != nil {
		return fail(err)
	}
	t.detectFinish("structure")
	t.start(string(job.StateAnalyzing))
	// Don't expose a partially written graph to concurrent MCP readers.
	stage, err := os.MkdirTemp(p.analysisDir, ".native-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(stage)
	graph := filepath.Join(stage, "structure.json")
	snapshot := filepath.Join(stage, "structure.vg")
	filters := map[string][]string{}
	if !cfg.UseRuntimeLanguages {
		filters["structure_languages"] = cfg.StructureLanguages
	}
	if !cfg.UseRuntimeExtensions {
		filters["structure_extensions"] = cfg.StructureExtensions
	}
	data, err := json.Marshal(filters)
	if err != nil {
		return fail(err)
	}
	filterPath := filepath.Join(stage, "filters.json")
	if err := os.WriteFile(filterPath, data, 0600); err != nil {
		return fail(err)
	}
	analyze := exec.CommandContext(ctx, e.NativeAnalyzer, root, graph)
	analyze.Env = append(os.Environ(), "SCV_PERCEPTION_CONFIG="+filterPath)
	if _, err := nativeOutput(analyze); err != nil {
		return fail(err)
	}
	raw, err := os.ReadFile(graph)
	if err != nil {
		return fail(err)
	}
	var report struct {
		Meta struct {
			Languages   []string `json:"languages"`
			Beans       int      `json:"beans"`
			InjectEdges int      `json:"inject_edges"`
			Stats       *struct {
				Files   int `json:"files"`
				Types   int `json:"types"`
				Methods int `json:"methods"`
				Calls   int `json:"call_edges"`
			} `json:"structure"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return fail(fmt.Errorf("native graph: %w", err))
	}
	meta := report.Meta
	stats := meta.Stats
	if stats == nil {
		return fail(errors.New("native graph missing meta.structure"))
	}
	if stats.Files == 0 {
		result["status"], result["reason"] = "not-framework", "no-supported-files"
		t.finishOpen()
		return result, nil
	}
	t.start(string(job.StateGrading))
	out, err := nativeOutput(exec.CommandContext(ctx, filepath.Join(e.DistRoot, "loader", "perception-loader"), graph, snapshot))
	if err != nil {
		return fail(err)
	}
	var grading struct {
		Cycles []struct {
			Grade string `json:"grade"`
		} `json:"cycles"`
	}
	if err := json.Unmarshal(out, &grading); err != nil {
		return fail(fmt.Errorf("native loader: %w", err))
	}
	fatal := 0
	for _, cycle := range grading.Cycles {
		if cycle.Grade == "fatal" {
			fatal++
		}
	}
	if err := os.Rename(graph, jsonPath); err != nil {
		return fail(err)
	}
	if err := os.Rename(snapshot, vgPath); err != nil {
		return fail(err)
	}
	t.start(string(job.StateQueryTier))
	artifacts["structure_json"], artifacts["structure_vg"] = jsonPath, vgPath
	tiers["json"], tiers["vg"] = true, true
	result["status"], result["reason"] = "ok", nil
	result["counts"] = map[string]any{
		"components": meta.Beans, "edges": meta.InjectEdges, "cycles_fatal": fatal, "cycles_tolerated": len(grading.Cycles) - fatal,
		"languages": meta.Languages, "structure": map[string]int{"files": stats.Files, "types": stats.Types, "methods": stats.Methods, "call_edges": stats.Calls},
	}
	format, sep := "%d files, %d types, %d methods, %d call edges (%s)", ", "
	if lang == "" || strings.HasPrefix(lang, "zh") {
		format, sep = "%d 个文件、%d 个类型、%d 个方法、%d 条调用边（%s）", "、"
	}
	result["structure_summary"] = fmt.Sprintf(format, stats.Files, stats.Types, stats.Methods, stats.Calls, strings.Join(meta.Languages, sep))
	if e.PrebuiltGraphMCP {
		tiers["mcp_hint"] = true
		result["mcp_add"] = fmt.Sprintf("claude mcp add scv-graph -- %q -analysis-dir %q", filepath.Join(e.DistRoot, "graphmcp", "scv-graph-mcp"), filepath.Dir(p.analysisDir))
	} else {
		result["reason"] = "mcp-missing"
	}
	t.finishOpen()
	return result, nil
}

func nativeOutput(cmd *exec.Cmd) ([]byte, error) {
	setChildProcessGroup(cmd)
	cmd.WaitDelay = perceiveWaitDelay
	out, err := cmd.Output()
	if err != nil {
		var detail string
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			detail = clip(strings.TrimSpace(string(exit.Stderr)), logTailLimit)
		}
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(cmd.Path), err, detail)
	}
	return out, nil
}
