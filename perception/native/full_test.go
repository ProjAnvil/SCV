//go:build full

package main

import "testing"

func TestBackendLanguages(t *testing.T) {
	dir := workspace(t)
	write(t, dir+"/api.kt", "class Api {\n fun serve(): Int { return 1 }\n}\n")
	write(t, dir+"/api.php", "<?php class Api { public function serve() { return 1; } }")
	write(t, dir+"/api.cs", "public class Api { public int serve() { return 1; } }")
	write(t, dir+"/api.rb", "class Api\n  def serve\n    1\n  end\nend\n")
	g := analyze(t, dir, "")
	seen := map[any]bool{}
	for _, n := range g.Nodes {
		if n.Label == "Method" && n.Props["name"] == "serve" {
			seen[n.Props["lang"]] = true
		}
	}
	for _, lang := range []string{"php", "kotlin", "ruby", "csharp"} {
		if !seen[lang] {
			t.Errorf("missing %s method", lang)
		}
	}
}
