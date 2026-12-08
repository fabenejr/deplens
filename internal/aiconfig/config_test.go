package aiconfig

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/fabenejr/deplens/internal/ai"
)

func store(t *testing.T, env map[string]string) *Store {
	t.Helper()
	return &Store{Dir: t.TempDir(), Env: func(k string) string { return env[k] }}
}

func TestResolveOrder(t *testing.T) {
	keyring.MockInit()
	env := map[string]string{}
	s := store(t, env)
	if _, err := s.Resolve("", ""); !errors.Is(err, ai.ErrNoKey) {
		t.Fatalf("nothing configured: %v", err)
	}
	env["OPENAI_API_KEY"], env["GOOGLE_API_KEY"] = "o", "g"
	ch, err := s.Resolve("", "")
	if err != nil || ch.Settings.Provider != ai.GeminiID || ch.KeyFrom != "GOOGLE_API_KEY" {
		t.Fatalf("from the environment: %+v %v", ch, err)
	}
	if _, err := s.Login(ai.Settings{Provider: ai.OpenRouterID, Key: "saved", Model: "a/b"}); err != nil {
		t.Fatal(err)
	}
	ch, _ = s.Resolve("", "")
	if ch.Settings.Provider != ai.OpenRouterID || ch.Settings.Key != "saved" || ch.Settings.Model != "a/b" || ch.KeyFrom != InKeyring {
		t.Fatalf("the saved choice wins over keys in the environment: %+v", ch)
	}
	env[EnvProvider], env[EnvModel] = ai.OpenAIID, "from-env"
	if ch, _ = s.Resolve("", ""); ch.Settings.Provider != ai.OpenAIID || ch.Settings.Model != "from-env" || ch.Settings.Key != "o" {
		t.Fatalf("environment overrides: %+v", ch)
	}
	if ch, _ = s.Resolve(ai.GeminiID, "flag"); ch.Settings.Provider != ai.GeminiID || ch.Settings.Model != "flag" {
		t.Fatalf("flags override: %+v", ch)
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, configFile))
	if err != nil || strings.Contains(string(b), "saved") {
		t.Fatalf("the key must not be in config.json: %s %v", b, err)
	}
	if err := s.Logout(ai.OpenRouterID); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(service, ai.OpenRouterID); !errors.Is(err, keyring.ErrNotFound) {
		t.Errorf("logout must delete the key: %v", err)
	}
}

func TestSavedKeyStaysWithItsServer(t *testing.T) {
	keyring.MockInit()
	env := map[string]string{}
	s := store(t, env)
	if _, err := s.Login(ai.Settings{Provider: ai.CompatibleID, Key: "k", Model: "m", BaseURL: "https://a.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if ch, _ := s.Resolve("", ""); ch.Settings.Key != "k" {
		t.Fatalf("%+v", ch)
	}
	env[EnvBaseURL] = "https://b.example/v1"
	if ch, _ := s.Resolve("", ""); ch.Settings.Key != "" {
		t.Fatalf("a saved key went to another server: %+v", ch)
	}
}

func TestFileFallback(t *testing.T) {
	keyring.MockInitWithError(errors.New("no keychain here"))
	defer keyring.MockInit()
	s := store(t, map[string]string{})
	where, err := s.Login(ai.Settings{Provider: ai.OpenAIID, Key: "k"})
	if err != nil || where != InFile {
		t.Fatalf("%q %v", where, err)
	}
	if p, err := s.Provider("", ""); err != nil || p.Name() != ai.OpenAIID {
		t.Fatalf("%v %v", p, err)
	}
	if err := s.Logout(ai.OpenAIID); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, secretsFile))
	if strings.Contains(string(b), `"k"`) {
		t.Errorf("key left behind: %s", b)
	}
}

func TestOpenRouterLogin(t *testing.T) {
	var challenge string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		sum := sha256.Sum256([]byte(body["code_verifier"]))
		if body["code"] != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"key":"sk-or-test"}`)
	}))
	defer api.Close()
	o := NewOpenRouter(nil)
	o.KeysURL = api.URL
	o.Open = func(page string) {
		u, err := url.Parse(page)
		if err != nil {
			t.Error(err)
			return
		}
		challenge = u.Query().Get("code_challenge")
		back := u.Query().Get("callback_url")
		if !strings.HasPrefix(back, "http://127.0.0.1:") {
			t.Errorf("callback %q", back)
		}
		go func() { // the browser coming back
			resp, err := http.Get(back + "?code=the-code")
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key, err := o.Login(ctx)
	if err != nil || key != "sk-or-test" {
		t.Fatalf("%q %v", key, err)
	}
}
