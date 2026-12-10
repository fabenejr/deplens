package childenv

import (
	"slices"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/ai"
)

func TestEnvironStripsAIKeys(t *testing.T) {
	var names []string
	for _, p := range ai.Specs() {
		names = append(names, p.EnvKeys...)
	}
	for _, n := range names {
		t.Setenv(n, "x")
	}
	t.Setenv("DEPLENS_TEST_KEPT", "yes")
	env := Environ("EXTRA=1")
	for _, kv := range env {
		if name, _, _ := strings.Cut(kv, "="); slices.Contains(names, name) {
			t.Errorf("%s was passed on", name)
		}
	}
	if !slices.Contains(env, "DEPLENS_TEST_KEPT=yes") || env[len(env)-1] != "EXTRA=1" {
		t.Errorf("other variables are missing")
	}
}
