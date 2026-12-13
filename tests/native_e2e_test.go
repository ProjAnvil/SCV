//go:build native_e2e

package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNativeBundle(t *testing.T) {
	bundle := os.Getenv("SCV_NATIVE_HOME")
	if !filepath.IsAbs(bundle) {
		t.Fatal("set SCV_NATIVE_HOME to an absolute installed bundle path")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"git", "dirname", "cat", "sort", "env", "mkdir"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	assets := filepath.Join(bundle, "perception")
	env := []string{"HOME=" + home, "SCV_HOME=" + home, "SCV_NO_DOTENV=1", "PATH=" + bin, "SCV_PERCEPTION_ROOT=" + assets, "SCV_CAPTURE_DIR=" + filepath.Join(home, "capture")}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, filepath.Join(bundle, "bin", "scv"), args...)
		cmd.Dir = home
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v\n%s\n%s", args, err, out, &stderr)
		}
		return string(out)
	}
	fake, err := filepath.Abs("fake-llm.sh")
	if err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{"llm":{"mode":"command","command":["/bin/sh",%q],"timeout_s":10}}`, fake)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	const symbol = "func NativeProbe() int { return 17 }"
	if err := os.WriteFile(filepath.Join(repo, "probe.go"), []byte("package probe\n"+symbol+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("run", repo, "--project", "probe", "--lang", "en")
	if registry := run("languages"); !strings.Contains(registry, `"fastapi"`) || !strings.Contains(registry, `"springboot"`) {
		t.Fatalf("wrong framework inventory: %s", registry)
	}
	for _, doc := range []string{"README", "SUMMARY", "ARCHITECTURE", "FILE_INDEX"} {
		prompt, err := os.ReadFile(filepath.Join(home, "capture", "stdin."+strings.ToLower(doc)))
		if err != nil || !bytes.Contains(prompt, []byte("NativeProbe")) || !bytes.Contains(prompt, []byte("structure.vg")) {
			t.Fatalf("missing graph or source evidence for %s: %v", doc, err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", strings.ToLower(doc)+".md"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(home, "analysis", "probe", doc+".md"))
		if err != nil || !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
			t.Fatalf("%s: %v %q", doc, err, got)
		}
	}
	hits := strings.Fields(run("query", "search", "probe", "NativeProbe"))
	if len(hits) == 0 {
		t.Fatal("no symbol match")
	}
	if got := run("query", "source", "probe", hits[0], "--root", repo); strings.TrimSpace(got) != symbol {
		t.Fatalf("symbol: %q", got)
	}
	run("run", repo, "--project", "filtered", "--languages", "python")
	if _, err := os.Stat(filepath.Join(home, "analysis", "filtered", "structure.vg")); !os.IsNotExist(err) {
		t.Fatalf("Go was not excluded by --languages python: %v", err)
	}
	mcp := exec.CommandContext(ctx, filepath.Join(assets, "dist", "graphmcp", "scv-graph-mcp"), "-analysis-dir", filepath.Join(home, "analysis"))
	mcp.Env = env
	in, err := mcp.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := mcp.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	mcp.Stderr = os.Stderr
	if err := mcp.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		if err := mcp.Wait(); err != nil {
			t.Error(err)
		}
	}()
	scanner := bufio.NewScanner(out)
	request := func(msg, expected string) {
		t.Helper()
		if _, err := fmt.Fprintln(in, msg); err != nil {
			t.Fatal(err)
		}
		if !scanner.Scan() {
			t.Fatalf("no MCP response: %v", scanner.Err())
		}
		var response struct {
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil || response.Result == nil || response.Result["isError"] == true || !strings.Contains(scanner.Text(), expected) {
			t.Fatalf("MCP: %v %s", err, scanner.Text())
		}
	}
	request(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"1"}}}`, "scv-graph-mcp")
	request(`{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"cypher","arguments":{"repo":"probe","query":"MATCH (m:Method) RETURN m.name"}}}`, "NativeProbe")
}
