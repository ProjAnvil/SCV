package main

import (
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const fixtures = "../fixture/repos/"

func workspace(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", ".fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func analyze(t *testing.T, repo, config string) graph {
	t.Helper()
	dir := workspace(t)
	t.Setenv("SCV_PERCEPTION_CONFIG", "")
	if config != "" {
		write(t, dir+"/config.json", config)
		t.Setenv("SCV_PERCEPTION_CONFIG", dir+"/config.json")
	}
	out := dir + "/structure.json"
	if err := run([]string{repo, out}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var g graph
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, n := range g.Nodes {
		if known[n.Key] {
			t.Errorf("duplicate %q", n.Key)
		}
		known[n.Key] = true
	}
	for _, e := range g.Edges {
		if !known[e.Src] || !known[e.Dst] {
			t.Errorf("dangling edge %+v", e)
		}
	}
	return g
}

func checkEdge(t *testing.T, g graph, src, label, dst string) map[string]any {
	t.Helper()
	for _, e := range g.Edges {
		if e.Src == src && e.Label == label && e.Dst == dst {
			return e.Props
		}
	}
	t.Errorf("missing %s -%s-> %s", src, label, dst)
	return nil
}

func TestPolyglot(t *testing.T) {
	g := analyze(t, fixtures+"mixed-polyglot", "")
	checkEdge(t, g, "type:com.acme.bridge.Greeter", "IMPLEMENTS", "type:com.acme.bridge.Greetable")
	checkEdge(t, g, "file:ts/panel.ts", "IMPORTS", "file:ts/contracts.ts")
	checkEdge(t, g, "type:ts/panel::Panel", "IMPLEMENTS", "type:ts/contracts::Notifiable")
	checkEdge(t, g, "fn:py.worker.Worker#start(0)", "CALLS", "fn:py.worker.Worker#prepare(0)")
	for _, n := range g.Nodes {
		if n.Key != "fn:py.worker.Worker#start(0)" {
			continue
		}
		p := n.Props
		src, err := os.ReadFile(filepath.Join(fixtures+"mixed-polyglot", p["path"].(string)))
		if err != nil {
			t.Fatal(err)
		}
		if p["line"] != float64(7) || p["signature"] != "def start(self):" || string(src[int(p["startByte"].(float64)):int(p["endByte"].(float64))]) != "def start(self):\n        return self.prepare()" {
			t.Fatalf("wrong symbol: %v", p)
		}
		for _, f := range g.Nodes {
			if f.Key == "file:py/worker.py" && f.Props["sha256"] == fmt.Sprintf("%x", sha256.Sum256(src)) {
				return
			}
		}
		t.Fatal("missing file digest")
	}
	t.Fatal("missing start")
}

func TestGoMethodSets(t *testing.T) {
	g := analyze(t, fixtures+"golang-complex", "")
	const prefix = "type:internal/store."
	for _, typ := range []string{"Memory", "AuditLog", "ReadOnlyLog"} {
		want := "pointer"
		if typ == "ReadOnlyLog" {
			want = "value"
		}
		for _, iface := range []string{"Reader", "Writer", "Store"} {
			if checkEdge(t, g, prefix+typ, "IMPLEMENTS", prefix+iface)["receiver"] != want {
				t.Errorf("%s should satisfy %s via %s", typ, iface, want)
			}
		}
	}
	for _, e := range g.Edges {
		if e.Label == "IMPLEMENTS" && e.Dst == prefix+"Locker" {
			t.Errorf("guessed external type: %v", e)
		}
	}
	if g.Meta["structure"].(map[string]any)["go_unverifiable_satisfaction"] != float64(1) {
		t.Error("missing unknown embedding count")
	}
}

func TestReceivers(t *testing.T) {
	g := analyze(t, fixtures+"golang-complex", "")
	checkEdge(t, g, "fn:internal/worker.Pool#process(string,int)", "CALLS", "fn:internal/worker.Pool#retry(string,int)")
	g = analyze(t, fixtures+"rust-complex", "")
	checkEdge(t, g, "type:warehouse::shape::Circle", "IMPLEMENTS", "type:warehouse::shape::Shape")
	g = analyze(t, fixtures+"ts-complex", `{"structure_languages":["javascript"]}`)
	checkEdge(t, g, "fn:src/legacy/util::Scanner#add(1)", "CALLS", "fn:src/legacy/util::Scanner#describe(0)")
	for _, n := range g.Nodes {
		if n.Props["lang"] != "javascript" {
			t.Errorf("gate leaked %q", n.Key)
		}
	}
}

func TestSpring(t *testing.T) {
	repo := fixtures + "java-springboot-monolith"
	g := analyze(t, repo, "")
	for _, pair := range [][2]string{{"orderController", "orderService"}, {"orderService", "pricingService"}, {"pricingService", "orderService"}} {
		if checkEdge(t, g, "bean:"+pair[0], "INJECTS", "bean:"+pair[1])["via"] != "constructor" {
			t.Error("lost constructor injection")
		}

	}
	checkEdge(t, g, "bean:gateway", "INJECTS", "bean:acmeProperties")
	checkEdge(t, g, "bean:notificationService", "INJECTS", "bean:auditService")
	checkEdge(t, g, "bean:notificationService", "INJECTS", "bean:orderEventListener")
	g = analyze(t, repo, `{"structure_extensions":[]}`)
	if len(g.Nodes) == 0 {
		t.Error("Spring disabled structure")
	}
	for _, n := range g.Nodes {
		if n.Label == "Bean" {
			t.Error("unexpected bean")
		}
	}
}

func TestFastAPIRoutesRequireRegisteredRouter(t *testing.T) {
	dir := workspace(t)
	write(t, dir+"/api.py", `from fastapi import APIRouter
router = APIRouter()

@router.get("/orders/{id}")
async def order(id: int):
    return id

@cache.get("unrelated")
def other():
    return 0
`)
	for _, cfg := range []string{"", `{"structure_extensions":[]}`} {
		g := analyze(t, dir, cfg)
		var routes []string
		for _, n := range g.Nodes {
			if route, ok := n.Props["route"].(string); ok {
				routes = append(routes, n.Props["name"].(string)+" "+route)
			}
		}
		if cfg == "" && (len(routes) != 1 || routes[0] != "order GET /orders/{id}") || cfg != "" && len(routes) != 0 {
			t.Errorf("%s: %v", cfg, routes)
		}
	}
}

func TestEmptyGateAndErrors(t *testing.T) {
	if g := analyze(t, fixtures+"mixed-polyglot", `{"structure_languages":[]}`); len(g.Nodes) != 0 {
		t.Fatal("disabled languages parsed")
	}

	if run(nil) == nil || run([]string{"does-not-exist", workspace(t) + "/out"}) == nil {
		t.Error("expected usage and repository errors")
	}
}

func TestMissingConfigDefaultsAndInvalidConfigFails(t *testing.T) {
	dir := workspace(t)
	file := dir + "/missing.json"
	t.Setenv("SCV_PERCEPTION_CONFIG", file)
	args := []string{fixtures + "mixed-polyglot", dir + "/structure.json"}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		t.Fatal(err)
	}
	var g graph
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	if g.Meta["structure"].(map[string]any)["files"] != float64(6) {
		t.Fatal(g.Meta)
	}
	write(t, file, "{")
	if run(args) == nil {
		t.Error("invalid config accepted")
	}
}
