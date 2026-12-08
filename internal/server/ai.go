package server

// The AI settings of the web UI (ADR-0021). They change the user's own
// configuration, never anything in the analyzed repository. Keys only come
// in: no response carries one, and errors are cleared of the key that was
// sent.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/fabenejr/deplens/internal/ai"
	"github.com/fabenejr/deplens/internal/aiconfig"
)

// AIConfig lets the UI choose and set up the AI provider.
type AIConfig struct {
	Store *aiconfig.Store
	// Provider and Model are the -provider and -model flags, which win over
	// what is saved.
	Provider, Model string
	// Open shows a sign-in page; nil only returns its address to the UI.
	Open func(url string) error
	// NewChatGPT and NewOpenRouter default to the real services.
	NewChatGPT    func(open func(string)) *aiconfig.ChatGPT
	NewOpenRouter func(open func(string)) *aiconfig.OpenRouter
}

const (
	// aiTestTimeout bounds the test request; a local model may be slow to
	// load.
	aiTestTimeout = 2 * time.Minute
	maxKeyLen     = 4096
	maxURLLen     = 2048
)

// activeProvider is replaced as a whole, so a request never sees a mix.
type activeProvider struct {
	provider ai.Provider // nil when summaries are off
	// selected, settings and keyFrom say what provider was built from.
	selected string
	settings ai.Settings
	keyFrom  string
	problem  string
}

type aiSettings struct {
	cfg AIConfig
	// testBusy allows one test request at a time.
	testBusy chan struct{}

	// mu serializes every read and write of the store, and guards login.
	mu    sync.Mutex
	login struct {
		view   AILogin
		cancel context.CancelFunc // nil when none is waiting
		// seq tells a finished sign-in whether it is still the current one.
		seq int
	}
}

// SetProvider sets who summarizes evidence; nil turns summaries off.
func (s *Server) SetProvider(p ai.Provider) {
	a := &activeProvider{provider: p}
	if p != nil {
		a.selected = p.Name()
	}
	s.provider.Store(a)
}

func (s *Server) currentProvider() ai.Provider {
	if a := s.provider.Load(); a != nil {
		return a.provider
	}
	return nil
}

// EnableAI turns on the AI settings and selects the saved provider. It
// returns that provider, nil without an error when none is configured.
func (s *Server) EnableAI(cfg AIConfig) (ai.Provider, error) {
	if cfg.NewChatGPT == nil {
		cfg.NewChatGPT = aiconfig.NewChatGPT
	}
	if cfg.NewOpenRouter == nil {
		cfg.NewOpenRouter = aiconfig.NewOpenRouter
	}
	s.ai = &aiSettings{cfg: cfg, testBusy: make(chan struct{}, 1)}
	s.ai.login.view.Status = "none"
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	if err := s.reload(true); err != nil {
		return nil, err
	}
	return s.currentProvider(), nil
}

// reload selects the provider again. Unless forced, an unchanged choice
// keeps the provider it has, with the sign-in token it holds in memory. The
// caller holds ai.mu.
func (s *Server) reload(force bool) error {
	cfg := s.ai.cfg
	next := &activeProvider{}
	ch, err := cfg.Store.Resolve(cfg.Provider, cfg.Model)
	if err == nil {
		next.selected, next.settings, next.keyFrom = ch.Settings.Provider, ch.Settings, ch.KeyFrom
		old := s.provider.Load()
		if !force && old != nil && old.provider != nil && old.keyFrom == ch.KeyFrom && sameSettings(old.settings, ch.Settings) {
			return nil
		}
		next.provider, err = ai.New(ch.Settings)
	} else if errors.Is(err, ai.ErrNoKey) {
		err = nil // nothing configured
	}
	if err != nil {
		next.provider = nil
		err = scrubbed(err, ch.Settings.Key)
		next.problem = err.Error()
	}
	s.provider.Store(next)
	return err
}

func sameSettings(a, b ai.Settings) bool {
	return a.Provider == b.Provider && a.Model == b.Model && a.BaseURL == b.BaseURL && a.Key == b.Key
}

// scrubbed removes a key from an error before it can be sent or printed.
func scrubbed(err error, key string) error {
	if err == nil || key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[key]"))
}

// view describes the settings. The caller holds ai.mu.
func (s *Server) view(warning string) (AISettings, error) {
	cfg := s.ai.cfg
	c, err := cfg.Store.Load()
	if err != nil {
		return AISettings{}, err
	}
	env := func(k string) string { return strings.TrimSpace(cfg.Store.Env(k)) }
	out := AISettings{
		Providers: []AIProviderInfo{}, Default: c.Provider, Overrides: []AIOverride{},
		ConfigDir: cfg.Store.Dir, Warning: warning, Login: s.ai.login.view,
	}
	for _, spec := range ai.Specs() {
		saved, ok := c.Providers[spec.ID]
		info := AIProviderInfo{
			ID: spec.ID, Label: spec.Label, DefaultModel: spec.DefaultModel, KeyURL: spec.KeyURL,
			KeyOptional: spec.KeyOptional, CustomURL: spec.CustomURL, TakesKey: spec.ID != ai.ChatGPTID && spec.ID != ai.OllamaID,
			BrowserLogin: spec.ID == ai.ChatGPTID || spec.ID == ai.OpenRouterID,
			Saved:        ok, Model: saved.Model, BaseURL: shownURL(saved.BaseURL), KeyStore: saved.KeyStore,
		}
		if spec.CustomURL {
			info.DefaultBaseURL = spec.BaseURL
		}
		for _, name := range spec.EnvKeys {
			if env(name) != "" {
				info.EnvKey = name
				break
			}
		}
		out.Providers = append(out.Providers, info)
	}
	if a := s.provider.Load(); a != nil {
		out.Selected, out.Problem = a.selected, a.problem
		if a.provider != nil {
			out.Active = &AIProvider{Name: a.provider.Name(), Model: a.provider.Model()}
		}
	}
	override := func(setting, flag, flagValue, envName string) {
		switch {
		case flagValue != "":
			out.Overrides = append(out.Overrides, AIOverride{Source: flag, Setting: setting, Value: flagValue})
		case env(envName) != "":
			v := env(envName)
			if setting == "baseUrl" {
				v = shownURL(v)
			}
			out.Overrides = append(out.Overrides, AIOverride{Source: envName, Setting: setting, Value: v})
		}
	}
	override("provider", "-provider", cfg.Provider, aiconfig.EnvProvider)
	override("model", "-model", cfg.Model, aiconfig.EnvModel)
	override("baseUrl", "", "", aiconfig.EnvBaseURL)
	return out, nil
}

// shownURL leaves out the parts of a URL that can carry a secret.
func shownURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(not a server URL)"
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

// aiEnabled answers when the settings are off.
func (s *Server) aiEnabled(w http.ResponseWriter) bool {
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI settings are turned off")
		return false
	}
	return true
}

// writeSettings answers with the current settings. The caller holds ai.mu.
func (s *Server) writeSettings(w http.ResponseWriter, warning string) {
	v, err := s.view(warning)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, v)
}

func (s *Server) aiState(w http.ResponseWriter, _ *http.Request) {
	if !s.aiEnabled(w) {
		return
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	// `deplens auth` may have changed things; a problem is part of the view.
	_ = s.reload(false)
	s.writeSettings(w, "")
}

// checkInput rejects values that are clearly not what their field asks for,
// before any of them can reach an error message.
func checkInput(req AISaveRequest) error {
	if len(req.Key) > maxKeyLen || strings.IndexFunc(req.Key, func(r rune) bool {
		return r <= ' ' || r > '~' || r == '"' || r == '\\'
	}) >= 0 {
		return errors.New("that is not a key: it has spaces or other characters a key does not have")
	}
	if len(req.BaseURL) > maxURLLen {
		return errors.New("the server URL is too long")
	}
	if req.Key != "" && (strings.Contains(req.Model, req.Key) || strings.Contains(req.BaseURL, req.Key)) {
		return errors.New("the key must only go in the key field")
	}
	return nil
}

func (s *Server) aiSave(w http.ResponseWriter, r *http.Request) {
	var req AISaveRequest
	if !s.aiEnabled(w) || !decodeBody(w, r, &req) {
		return
	}
	req.Key, req.Model, req.BaseURL = strings.TrimSpace(req.Key), strings.TrimSpace(req.Model), strings.TrimSpace(req.BaseURL)
	if err := checkInput(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	spec, err := ai.Lookup(req.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unknown AI provider")
		return
	}
	if req.Key != "" && (spec.ID == ai.ChatGPTID || spec.ID == ai.OllamaID) {
		writeError(w, http.StatusBadRequest, spec.ID+" takes no key")
		return
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	set := ai.Settings{Provider: spec.ID, Model: req.Model, BaseURL: req.BaseURL, Key: req.Key}
	if _, _, err := s.ai.cfg.Store.Connect(set, true); err != nil {
		writeError(w, http.StatusBadRequest, scrubbed(err, req.Key).Error())
		return
	}
	_ = s.reload(true) // a problem is part of the view
	s.writeSettings(w, "")
}

func (s *Server) aiUse(w http.ResponseWriter, r *http.Request) {
	var req AIProviderRequest
	if !s.aiEnabled(w) || !decodeBody(w, r, &req) {
		return
	}
	if _, err := ai.Lookup(req.Provider); err != nil {
		writeError(w, http.StatusBadRequest, "unknown AI provider")
		return
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	// Only a provider that would work can become the default.
	ch, err := s.ai.cfg.Store.Resolve(req.Provider, "")
	if err == nil {
		_, err = ai.New(ch.Settings)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, scrubbed(err, ch.Settings.Key).Error())
		return
	}
	if err := s.ai.cfg.Store.Use(req.Provider, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.reload(true)
	s.writeSettings(w, "")
}

// aiTest sends one tiny request with the settings the provider would be used
// with. It never takes a key or a URL, so a key goes only where it was saved
// for.
func (s *Server) aiTest(w http.ResponseWriter, r *http.Request) {
	var req AIProviderRequest
	if !s.aiEnabled(w) || !decodeBody(w, r, &req) {
		return
	}
	if _, err := ai.Lookup(req.Provider); err != nil {
		writeError(w, http.StatusBadRequest, "unknown AI provider")
		return
	}
	select {
	case s.ai.testBusy <- struct{}{}:
		defer func() { <-s.ai.testBusy }()
	default:
		writeError(w, http.StatusConflict, "another test is running; try again when it finishes")
		return
	}

	s.ai.mu.Lock()
	cfg := s.ai.cfg
	var p ai.Provider
	var key string
	if a := s.provider.Load(); a != nil && a.provider != nil && a.selected == req.Provider {
		p, key = a.provider, a.settings.Key // exactly what summaries use
	}
	var err error
	if p == nil {
		var ch aiconfig.Choice
		if ch, err = cfg.Store.Resolve(req.Provider, ""); err == nil {
			key = ch.Settings.Key
			p, err = ai.New(ch.Settings)
		}
	}
	s.ai.mu.Unlock()
	if err != nil {
		writeError(w, http.StatusBadRequest, scrubbed(err, key).Error())
		return
	}

	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(aiTestTimeout + 10*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), aiTestTimeout)
	defer cancel()
	if err := aiconfig.Check(ctx, p); err != nil {
		writeError(w, http.StatusBadGateway, scrubbed(err, key).Error())
		return
	}
	writeJSON(w, AITestResult{Name: p.Name(), Model: p.Model()})
}

func (s *Server) aiLogout(w http.ResponseWriter, r *http.Request) {
	var req AIProviderRequest
	if !s.aiEnabled(w) || !decodeBody(w, r, &req) {
		return
	}
	if _, err := ai.Lookup(req.Provider); err != nil {
		writeError(w, http.StatusBadRequest, "unknown AI provider")
		return
	}
	// Revoking a ChatGPT session talks to OpenAI.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	if s.ai.login.view.Provider == req.Provider {
		s.stopLogin()
	}
	unconfirmed, err := s.ai.cfg.Store.SignOut(r.Context(), req.Provider, s.ai.cfg.NewChatGPT(nil))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	warning := ""
	if unconfirmed != nil {
		warning = "OpenAI did not confirm the sign-out (" + unconfirmed.Error() + "); you can disconnect deplens in ChatGPT's settings."
	}
	_ = s.reload(true)
	s.writeSettings(w, warning)
}

// stopLogin gives up the sign-in being waited for. The caller holds ai.mu.
func (s *Server) stopLogin() {
	if s.ai.login.cancel != nil {
		s.ai.login.cancel()
		s.ai.login.cancel = nil
	}
	s.ai.login.seq++
	s.ai.login.view = AILogin{Status: "none"}
}

// aiLogin starts a browser sign-in and answers with the page to visit. It is
// finished in the background; GET /api/ai/login says how it went. Starting
// another one replaces it.
func (s *Server) aiLogin(w http.ResponseWriter, r *http.Request) {
	var req AILoginRequest
	if !s.aiEnabled(w) || !decodeBody(w, r, &req) {
		return
	}
	req.Model = strings.TrimSpace(req.Model)
	if req.Provider != ai.ChatGPTID && req.Provider != ai.OpenRouterID {
		writeError(w, http.StatusBadRequest, "only chatgpt and openrouter sign in through the browser")
		return
	}

	s.ai.mu.Lock()
	cfg := s.ai.cfg
	var identity aiconfig.ChatGPTIdentity
	var err error
	if req.Provider == ai.ChatGPTID {
		identity, err = cfg.Store.ChatGPTIdentity(req.NewAccount)
	}
	if err == nil && req.Model != "" {
		// Reject a bad model name now, not after the user has signed in.
		_, err = ai.New(ai.Settings{Provider: ai.OpenRouterID, Model: req.Model, Key: "unused"})
	}
	if err != nil {
		s.ai.mu.Unlock()
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.stopLogin()
	ctx, cancel := context.WithTimeout(context.Background(), aiconfig.LoginTimeout)
	seq := s.ai.login.seq
	s.ai.login.cancel = cancel
	s.ai.login.view = AILogin{Status: "waiting", Provider: req.Provider}
	s.ai.mu.Unlock()

	page := make(chan string, 1)
	finished := make(chan struct{})
	open := func(u string) {
		page <- u
		if cfg.Open != nil {
			_ = cfg.Open(u) // the UI shows the address too
		}
	}
	go func() {
		defer close(finished)
		defer cancel()
		s.finishLogin(ctx, seq, req, identity, open)
	}()

	var address string
	select {
	case address = <-page:
	case <-finished: // it failed before there was a page
	case <-r.Context().Done():
		return
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	if s.ai.login.seq == seq && s.ai.login.view.Status == "waiting" {
		s.ai.login.view.URL = address
	}
	writeJSON(w, s.ai.login.view)
}

// finishLogin waits for the browser and saves the result, unless the sign-in
// was canceled or replaced meanwhile.
func (s *Server) finishLogin(ctx context.Context, seq int, req AILoginRequest, identity aiconfig.ChatGPTIdentity, open func(string)) {
	cfg := s.ai.cfg
	var key string
	var chatGPT aiconfig.ChatGPTSignIn
	var err error
	if req.Provider == ai.ChatGPTID {
		chatGPT, err = aiconfig.SignInChatGPT(ctx, cfg.NewChatGPT(open), identity, req.Model)
	} else {
		key, err = cfg.NewOpenRouter(open).Login(ctx)
	}

	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	if s.ai.login.seq != seq {
		return
	}
	s.ai.login.cancel = nil
	if err == nil {
		if req.Provider == ai.ChatGPTID {
			_, err = cfg.Store.LoginChatGPT(chatGPT.Tokens, chatGPT.Model)
		} else {
			_, _, err = cfg.Store.Connect(ai.Settings{Provider: ai.OpenRouterID, Model: req.Model, Key: key}, false)
		}
	}
	if err != nil {
		s.ai.login.view = AILogin{Status: "error", Provider: req.Provider, Error: scrubbed(scrubbed(err, key), chatGPT.Tokens.Refresh).Error()}
		return
	}
	_ = s.reload(true)
	s.ai.login.view = AILogin{Status: "done", Provider: req.Provider}
}

func (s *Server) aiLoginState(w http.ResponseWriter, _ *http.Request) {
	if !s.aiEnabled(w) {
		return
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	writeJSON(w, s.ai.login.view)
}

func (s *Server) aiLoginCancel(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !s.aiEnabled(w) || !decodeBody(w, r, &req) {
		return
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	s.stopLogin()
	writeJSON(w, s.ai.login.view)
}
