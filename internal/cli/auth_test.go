package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

// isolate keeps a test away from the user's keys and configuration.
func isolate(t *testing.T) {
	t.Helper()
	keyring.MockInit()
	t.Setenv("DEPLENS_CONFIG_DIR", t.TempDir())
	for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY",
		"OPENROUTER_API_KEY", "DEPLENS_AI_API_KEY", "DEPLENS_AI_PROVIDER", "DEPLENS_AI_MODEL", "DEPLENS_AI_BASE_URL"} {
		t.Setenv(k, "")
	}
}

func auth(t *testing.T, input string, args ...string) (string, int) {
	t.Helper()
	old, oldOpen := authInput, openURL
	t.Cleanup(func() { authInput, openURL = old, oldOpen })
	authInput = strings.NewReader(input)
	openURL = func(string) error { return nil }
	var out, errOut bytes.Buffer
	code := Run(append([]string{"auth"}, args...), &out, &errOut)
	return out.String() + errOut.String(), code
}

func TestAuthLoginStatusLogout(t *testing.T) {
	isolate(t)
	if out, code := auth(t, "", "status"); code != exitOK || !strings.Contains(out, "no AI provider") {
		t.Fatalf("%d %s", code, out)
	}
	// Pick from the list (3 = openai), then paste the key.
	out, code := auth(t, "3\nsk-very-secret\n", "login")
	if code != exitOK || !strings.Contains(out, "using openai") {
		t.Fatalf("%d %s", code, out)
	}
	status, _ := auth(t, "", "status")
	if !strings.Contains(status, "provider: openai") || !strings.Contains(status, "keychain") {
		t.Fatalf("%s", status)
	}
	if strings.Contains(out+status, "sk-very-secret") {
		t.Fatalf("the key was printed: %s%s", out, status)
	}
	if out, code := auth(t, "", "logout", "openai"); code != exitOK {
		t.Fatalf("%s", out)
	}
	if out, _ := auth(t, "", "status"); !strings.Contains(out, "no AI provider") {
		t.Fatalf("%s", out)
	}
}

func TestAuthRejects(t *testing.T) {
	isolate(t)
	for name, c := range map[string]struct {
		input string
		args  []string
	}{
		"empty key":          {"\n", []string{"login", "gemini"}},
		"unknown provider":   {"", []string{"login", "nope"}},
		"base url for cloud": {"k\n", []string{"login", "openai", "-base-url", "https://evil.example/v1"}},
		"key over http":      {"k\n", []string{"login", "compatible", "-base-url", "http://far.example/v1", "-model", "m"}},
	} {
		if out, code := auth(t, c.input, c.args...); code == exitOK {
			t.Errorf("%s: accepted: %s", name, out)
		}
	}
	if out, _ := auth(t, "", "status"); !strings.Contains(out, "no AI provider") {
		t.Errorf("something was saved: %s", out)
	}
}

func TestAuthTestCallsTheServer(t *testing.T) {
	isolate(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"answer\":\"ok\"}"},"finish_reason":"stop"}]}`)
	}))
	defer api.Close()
	if out, code := auth(t, "", "login", "ollama", "-base-url", api.URL, "-model", "llama"); code != exitOK {
		t.Fatalf("%s", out)
	}
	if out, code := auth(t, "", "test"); code != exitOK || !strings.Contains(out, "ok: the provider answered") {
		t.Fatalf("%d %s", code, out)
	}
}
