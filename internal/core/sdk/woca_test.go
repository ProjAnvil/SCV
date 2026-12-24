package scvsdk

import (
	"testing"

	wocaengine "github.com/projanvil/woca/engine"
)

// The capability manifest must only advertise providers the pinned engine
// can build. A stale local copy (glm/deepseek as providers) would promise
// configurations BuildModel refuses.
func TestWocaProvidersAreBuildable(t *testing.T) {
	got := wocaProviders()
	if len(got) == 0 {
		t.Fatal("wocaProviders returned no providers")
	}
	seen := map[string]bool{}
	for _, p := range got {
		if seen[p] {
			t.Errorf("provider %q listed twice", p)
		}
		seen[p] = true
		if err := wocaengine.ValidProvider(p); err != nil {
			t.Errorf("advertised provider %q: %v", p, err)
		}
	}
	for _, p := range []string{"anthropic", "openai"} {
		if !seen[p] {
			t.Errorf("provider %q missing from %v", p, got)
		}
	}
}
