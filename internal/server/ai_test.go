package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/fabenejr/deplens/internal/aiconfig"
)

// canary stands for a user's key: no response may carry it, or part of it.
const canary = "sk-canary-0123456789abcdefghij"

// aiServer has the AI settings on, away from the user's configuration.
type aiServer struct {
	*Server
	t      *testing.T
	env    map[string]string
	planID string
}

func newAIServer(t *testing.T, cfg AIConfig, env map[string]string) *aiServer {
	t.Helper()
	keyring.MockInit()
	s, id := explainServer(t, nil)
	if env == nil {
		env = map[string]string{}
	}
	cfg.Store = &aiconfig.Store{Dir: t.TempDir(), Env: func(k string) string { return env[k] }}
	if _, err := s.EnableAI(cfg); err != nil {
		t.Logf("EnableAI: %v", err)
	}
	return &aiServer{Server: s, t: t, env: env, planID: id}
}

// clean fails when a response carries a secret.
func (s *aiServer) clean(rec *httptest.ResponseRecorder, secrets ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	for _, secret := range append(secrets, canary) {
		// A prefix catches a message that was cut in the middle of it.
		if strings.Contains(rec.Body.String(), secret[:min(len(secret), 8)]) {
			s.t.Fatalf("a secret is in the response: %s", rec.Body)
		}
	}
	return rec
}

func (s *aiServer) post(path, body string, want int) *httptest.ResponseRecorder {
	s.t.Helper()
	rec := s.clean(post(s.t, s.Server, path, body, nil))
	if rec.Code != want {
		s.t.Fatalf("POST %s: %d, want %d: %s", path, rec.Code, want, rec.Body)
	}
	return rec
}

func (s *aiServer) settings() AISettings {
	s.t.Helper()
	rec := s.clean(do(s.t, s.Server, "GET", "/api/ai", host, "Bearer "+s.Token()))
	if rec.Code != 200 {
		s.t.Fatalf("GET /api/ai: %d %s", rec.Code, rec.Body)
	}
	return decode[AISettings](s.t, rec)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return v
}

func provider(v AISettings, id string) AIProviderInfo {
	for _, p := range v.Providers {
		if p.ID == id {
			return p
		}
	}
	return AIProviderInfo{}
}

// fakeModel speaks Chat Completions and remembers the credentials it got.
type fakeModel struct {
	*httptest.Server
	mu   sync.Mutex
	auth []string
	fail bool // echo the credentials in an error
}

func newFakeModel(t *testing.T) *fakeModel {
	t.Helper()
	f := &fakeModel{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		if f.fail {
			w.WriteHeader(http.StatusUnauthorized)
			// The padding puts the key across the place where messages are cut.
			_ = json.NewEncoder(w).Encode(map[string]string{"error": strings.Repeat("x", 280) + " " + r.Header.Get("Authorization")})
			return
		}
		answer := `{"summary":"old is gone","items":[{"claim":"old was removed","severity":"breaking","citations":["D1","E1"]}]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]string{"content": answer}, "finish_reason": "stop"}}})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeModel) lastAuth() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.auth) == 0 {
		return "(not called)"
	}
	return f.auth[len(f.auth)-1]
}

func (f *fakeModel) setFail(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = v
}

func save(id, model, baseURL, key string) string {
	b, _ := json.Marshal(AISaveRequest{Provider: id, Model: model, BaseURL: baseURL, Key: key})
	return string(b)
}

func TestAIKeyNeverComesBack(t *testing.T) {
	model := newFakeModel(t)
	s := newAIServer(t, AIConfig{}, nil)

	s.post("/api/ai/save", save("compatible", "m", model.URL, canary), 200)
	v := s.settings()
	if p := provider(v, "compatible"); !p.Saved || p.KeyStore != "keychain" || v.Active == nil || v.Active.Model != "m" {
		t.Fatalf("%+v", v)
	}
	s.post("/api/ai/use", `{"provider":"compatible"}`, 200)
	s.post("/api/ai/test", `{"provider":"compatible"}`, 200)
	if model.lastAuth() != "Bearer "+canary {
		t.Fatalf("the key was not used: %q", model.lastAuth())
	}

	// A server that echoes the key in its errors, and in a summary request.
	model.setFail(true)
	s.post("/api/ai/test", `{"provider":"compatible"}`, 502)
	x := decode[Explanation](t, s.post("/api/plans/"+s.planID+"/explain", `{"package":"lib"}`, 200))
	s.post("/api/plans/"+s.planID+"/explain/ai", `{"package":"lib","payloadHash":"`+x.Payload.Hash+`","provider":"`+x.Provider.Name+`","model":"m"}`, 502)

	// Requests that are refused do not repeat what was sent.
	for _, body := range []string{
		save("compatible", "m", "http://far.example/v1", canary),                  // plain http
		save("compatible", "m", "https://u:"+canary+"@h.example/v1", "other-key"), // password in the URL
		save("compatible", "m", "https://h.example/v1?key="+canary, ""),
		save("compatible", canary, model.URL, canary), // key in the model field
		save("compatible", "m", canary, canary),
		save("openai", "m", "https://evil.example/v1", canary),
		save("nope", "m", "", canary),
		save("chatgpt", "m", "", canary),
		save("gemini", "bad model "+canary, "", canary),
		`{"provider":"openai","key":"` + canary + `","extra":1}`,
		`{"provider":"openai","key":` + canary,
		save("openai", "", "", canary+" two words"),
	} {
		s.post("/api/ai/save", body, 400)
	}
	for _, path := range []string{"/api/ai/use", "/api/ai/test", "/api/ai/logout"} {
		s.post(path, `{"provider":"`+canary+`"}`, 400)
	}

	// Keys and URLs from the environment stay there.
	s.env["OPENAI_API_KEY"] = canary
	s.env["DEPLENS_AI_BASE_URL"] = "https://user:" + canary + "@proxy.example/v1?k=" + canary
	v = s.settings()
	if provider(v, "openai").EnvKey != "OPENAI_API_KEY" || v.Active != nil || v.Problem == "" {
		t.Fatalf("%+v", v)
	}
	s.post("/api/ai/test", `{"provider":"compatible"}`, 400)
	delete(s.env, "DEPLENS_AI_BASE_URL")

	v = decode[AISettings](t, s.post("/api/ai/logout", `{"provider":"compatible"}`, 200))
	if provider(v, "compatible").Saved || v.Default != "" {
		t.Fatalf("%+v", v)
	}
}

func TestAIProviderChangesWhileServing(t *testing.T) {
	first, second := newFakeModel(t), newFakeModel(t)
	s := newAIServer(t, AIConfig{}, nil)
	x := decode[Explanation](t, s.post("/api/plans/"+s.planID+"/explain", `{"package":"lib"}`, 200))
	if x.Provider != nil {
		t.Fatalf("%+v", x.Provider)
	}
	ask := func(name, model string) string {
		return `{"package":"lib","payloadHash":"` + x.Payload.Hash + `","provider":"` + name + `","model":"` + model + `"}`
	}
	s.post("/api/plans/"+s.planID+"/explain/ai", ask("", ""), 503)

	s.post("/api/ai/save", save("ollama", "one", first.URL, ""), 200)
	s.post("/api/ai/save", save("compatible", "two", second.URL, canary), 200)
	// The user was shown ollama, which is no longer selected.
	s.post("/api/plans/"+s.planID+"/explain/ai", ask("ollama", "one"), 409)
	if second.lastAuth() != "(not called)" {
		t.Fatal("sent to a provider the user was not shown")
	}
	s.post("/api/ai/use", `{"provider":"ollama"}`, 200)
	s.post("/api/plans/"+s.planID+"/explain/ai", ask("ollama", "one"), 200)
	if first.lastAuth() != "" {
		t.Fatalf("ollama got %q", first.lastAuth())
	}

	// Concurrent requests see one provider or the other.
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := []string{"ollama", "compatible"}[i%2]
			if rec := post(t, s.Server, "/api/ai/use", `{"provider":"`+id+`"}`, nil); rec.Code != 200 {
				t.Errorf("use: %d %s", rec.Code, rec.Body)
			}
			do(t, s.Server, "GET", "/api/ai", host, "Bearer "+s.Token())
			post(t, s.Server, "/api/plans/"+s.planID+"/explain", `{"package":"lib"}`, nil)
		}()
	}
	wg.Wait()
}

func TestAISavedKeyStaysWithItsServer(t *testing.T) {
	first, second := newFakeModel(t), newFakeModel(t)
	s := newAIServer(t, AIConfig{}, nil)
	s.post("/api/ai/save", save("compatible", "m", first.URL, canary), 200)

	// A new model for the same server keeps the key.
	s.post("/api/ai/save", save("compatible", "other", first.URL, ""), 200)
	s.post("/api/ai/test", `{"provider":"compatible"}`, 200)
	if first.lastAuth() != "Bearer "+canary {
		t.Fatalf("%q", first.lastAuth())
	}
	// Another server does not get it, and it is gone.
	v := decode[AISettings](t, s.post("/api/ai/save", save("compatible", "m", second.URL, ""), 200))
	s.post("/api/ai/test", `{"provider":"compatible"}`, 200)
	if second.lastAuth() != "" || provider(v, "compatible").KeyStore != "" {
		t.Fatalf("%q %+v", second.lastAuth(), provider(v, "compatible"))
	}
	// A cloud provider cannot be saved without a key.
	s.post("/api/ai/save", save("openai", "", "", ""), 400)
	s.post("/api/ai/use", `{"provider":"openai"}`, 400)
}

func TestAIShowsWhatOverrides(t *testing.T) {
	model := newFakeModel(t)
	s := newAIServer(t, AIConfig{Provider: "ollama", Model: "flagged"},
		map[string]string{"DEPLENS_AI_PROVIDER": "openai", "DEPLENS_AI_BASE_URL": model.URL})
	v := decode[AISettings](t, s.post("/api/ai/save", save("compatible", "m", model.URL, ""), 200))
	if v.Default != "compatible" || v.Selected != "ollama" || v.Active == nil || v.Active.Model != "flagged" {
		t.Fatalf("%+v", v)
	}
	want := []AIOverride{
		{Source: "-provider", Setting: "provider", Value: "ollama"},
		{Source: "-model", Setting: "model", Value: "flagged"},
		{Source: "DEPLENS_AI_BASE_URL", Setting: "baseUrl", Value: model.URL},
	}
	if len(v.Overrides) != len(want) {
		t.Fatalf("%+v", v.Overrides)
	}
	for i, o := range want {
		if v.Overrides[i] != o {
			t.Errorf("%+v, want %+v", v.Overrides[i], o)
		}
	}
}

func TestAIWriteProtection(t *testing.T) {
	s := newAIServer(t, AIConfig{}, nil)
	for _, path := range []string{"save", "use", "test", "logout", "login", "login/cancel"} {
		for name, headers := range map[string]map[string]string{
			"no origin":    {"Origin": ""},
			"other origin": {"Origin": "http://evil.example"},
			"form post":    {"Content-Type": "text/plain"},
			"no token":     {"Authorization": ""},
		} {
			rec := post(t, s.Server, "/api/ai/"+path, save("openai", "", "", canary), headers)
			if rec.Code != 401 && rec.Code != 403 && rec.Code != 415 {
				t.Errorf("%s %s: %d", path, name, rec.Code)
			}
		}
	}
	if v := s.settings(); v.Default != "" {
		t.Errorf("something was saved: %+v", v)
	}
	// Without EnableAI there is nothing to change.
	off, _ := explainServer(t, nil)
	if rec := post(t, off, "/api/ai/save", save("openai", "", "", canary), nil); rec.Code != 503 {
		t.Errorf("%d", rec.Code)
	}
}

// visit plays the browser: it follows a sign-in page back to deplens.
func visit(address string) {
	go func() {
		resp, err := http.Get(address)
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
}

func (s *aiServer) waitLogin() AILogin {
	s.t.Helper()
	for range 500 {
		l := decode[AILogin](s.t, s.clean(do(s.t, s.Server, "GET", "/api/ai/login", host, "Bearer "+s.Token())))
		if l.Status != "waiting" {
			return l
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatal("the sign-in did not finish")
	return AILogin{}
}

func TestAIOpenRouterSignIn(t *testing.T) {
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"key": canary})
	}))
	t.Cleanup(keys.Close)
	var approve bool
	var mu sync.Mutex
	s := newAIServer(t, AIConfig{
		Open: func(page string) error {
			mu.Lock()
			defer mu.Unlock()
			if u, err := url.Parse(page); err == nil && approve {
				visit(u.Query().Get("callback_url") + "?code=c")
			}
			return nil
		},
		NewOpenRouter: func(open func(string)) *aiconfig.OpenRouter {
			o := aiconfig.NewOpenRouter(open)
			o.KeysURL = keys.URL
			return o
		},
	}, nil)

	s.post("/api/ai/login", `{"provider":"gemini"}`, 400)
	s.post("/api/ai/login", `{"provider":"openrouter","model":"not a model"}`, 400)
	l := decode[AILogin](t, s.post("/api/ai/login", `{"provider":"openrouter"}`, 200))
	if l.Status != "waiting" || !strings.HasPrefix(l.URL, "https://openrouter.ai/auth?") {
		t.Fatalf("%+v", l)
	}
	if c := decode[AILogin](t, s.post("/api/ai/login/cancel", `{}`, 200)); c.Status != "none" {
		t.Fatalf("%+v", c)
	}

	mu.Lock()
	approve = true
	mu.Unlock()
	s.post("/api/ai/login", `{"provider":"openrouter"}`, 200)
	if l := s.waitLogin(); l.Status != "done" {
		t.Fatalf("%+v", l)
	}
	v := s.settings()
	if v.Default != "openrouter" || v.Active == nil || provider(v, "openrouter").KeyStore != "keychain" {
		t.Fatalf("%+v", v)
	}
}

func TestAIChatGPTSignIn(t *testing.T) {
	const access, refresh = "access-secret-token", "refresh-secret-token"
	var mu sync.Mutex
	var nonce, revoked string
	var openAI *httptest.Server
	openAI = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/api/accounts/oauth/token":
			claims, _ := json.Marshal(map[string]any{"iss": openAI.URL, "aud": "app_1", "exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": access, "refresh_token": refresh, "expires_in": 3600, "scope": "chatgpt.tokens.use.direct",
				"id_token": "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s",
			})
		case "/models":
			_, _ = io.WriteString(w, `{"models":[{"slug":"plan-model","visibility":"list"}]}`)
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{"revocation_endpoint": openAI.URL + "/revoke"})
		case "/revoke":
			revoked = r.Form.Get("token")
		}
	}))
	t.Cleanup(openAI.Close)

	s := newAIServer(t, AIConfig{
		Open: func(page string) error {
			u, err := url.Parse(page)
			if err != nil {
				return err
			}
			q := u.Query()
			mu.Lock()
			nonce = q.Get("nonce")
			mu.Unlock()
			visit(q.Get("redirect_uri") + "?code=c&client_id=app_1&state=" + url.QueryEscape(q.Get("state")))
			return nil
		},
		NewChatGPT: func(open func(string)) *aiconfig.ChatGPT {
			g := aiconfig.NewChatGPT(open)
			g.Issuer, g.API = openAI.URL, openAI.URL
			return g
		},
	}, nil)

	s.clean(s.post("/api/ai/login", `{"provider":"chatgpt"}`, 200), access, refresh)
	if l := s.waitLogin(); l.Status != "done" {
		t.Fatalf("%+v", l)
	}
	v := s.settings()
	if v.Active == nil || v.Active.Name != "chatgpt" || v.Active.Model != "plan-model" {
		t.Fatalf("%+v", v)
	}
	// The model can change without signing in again.
	v = decode[AISettings](t, s.clean(s.post("/api/ai/save", save("chatgpt", "another", "", ""), 200), access, refresh))
	if v.Active == nil || v.Active.Model != "another" || provider(v, "chatgpt").KeyStore == "" {
		t.Fatalf("%+v", v)
	}
	s.clean(s.post("/api/ai/logout", `{"provider":"chatgpt"}`, 200), access, refresh)
	mu.Lock()
	defer mu.Unlock()
	if revoked != refresh {
		t.Errorf("revoked %q", revoked)
	}
}
