package aiconfig

// "Sign in with ChatGPT" for open-source, locally run apps: OAuth with PKCE
// and a client registered on the first sign-in (ADR-0019).
// https://developers.openai.com/siwc/token-sharing-open-source

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fabenejr/deplens/internal/ai"
)

const (
	chatGPTScopes   = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
	planScope       = "chatgpt.tokens.use.direct"
	chatGPTResource = "https://api.openai.com/v1"
	// newClient asks OpenAI to register a client during the sign-in.
	newClient = "dynamic_agent_client"
	// chatGPTLock keeps two users of the refresh token apart.
	chatGPTLock = "chatgpt.lock"
)

// ChatGPTIdentity is what OpenAI knows this installation by.
type ChatGPTIdentity struct {
	HostID   string `json:"hostId,omitempty"`
	ClientID string `json:"clientId,omitempty"`
}

// chatGPTSecret is what is kept in the keychain. Access tokens last an hour
// and stay in memory.
type chatGPTSecret struct {
	ClientID     string `json:"clientId"`
	RefreshToken string `json:"refreshToken"`
}

// ChatGPTTokens is the result of a sign-in or a refresh.
type ChatGPTTokens struct {
	ClientID, Access, Refresh string
	Expires                   time.Time
}

// ChatGPT talks to OpenAI's sign-in service.
type ChatGPT struct {
	Issuer string
	API    string
	HTTP   *http.Client
	Open   func(url string)
}

// NewChatGPT returns the flow for OpenAI.
func NewChatGPT(open func(string)) *ChatGPT {
	return &ChatGPT{
		Issuer: "https://auth.openai.com",
		API:    chatGPTResource,
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
			// Never carry a token or a code to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Open: open,
	}
}

// errSignInAgain means the saved session can no longer be refreshed.
var errSignInAgain = errors.New("the ChatGPT sign-in has expired; sign in again (AI settings, or `deplens auth login chatgpt`)")

// SignIn sends the user to the browser. clientID is the one issued by an
// earlier sign-in, or empty to register.
func (g *ChatGPT) SignIn(ctx context.Context, clientID, hostID string) (ChatGPTTokens, error) {
	var none ChatGPTTokens
	var secrets [3]string // verifier, state, nonce
	for i := range secrets {
		v, err := random()
		if err != nil {
			return none, err
		}
		secrets[i] = v
	}
	verifier, state, nonce := secrets[0], secrets[1], secrets[2]
	sum := sha256.Sum256([]byte(verifier))
	var redirect string
	mine := func(q url.Values) bool {
		return q.Get("state") == state && (q.Get("code") != "" || q.Get("error") != "")
	}
	q, err := awaitCallback(ctx, "/auth/callback", mine, func(callback string) {
		redirect = callback
		params := url.Values{
			"client_id":             {clientID},
			"ext_agent_host_id":     {hostID},
			"response_type":         {"code"},
			"redirect_uri":          {callback},
			"scope":                 {chatGPTScopes},
			"resource":              {chatGPTResource},
			"state":                 {state},
			"nonce":                 {nonce},
			"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
			"code_challenge_method": {"S256"},
		}
		if clientID == "" {
			params.Set("client_id", newClient)
			params.Set("agent_name_hint", "deplens")
		}
		g.Open(g.Issuer + "/api/accounts/authorize?" + params.Encode())
	})
	if err != nil {
		return none, err
	}
	if e := q.Get("error"); e != "" {
		return none, fmt.Errorf("the sign-in was refused (%q)", e)
	}
	issued := q.Get("client_id")
	switch {
	case clientID == "" && (issued == "" || issued == newClient):
		return none, errors.New("OpenAI did not register deplens; try again")
	case clientID != "" && issued != "" && issued != clientID:
		return none, errors.New("OpenAI answered for another client; try again with -new-account")
	case clientID != "":
		issued = clientID
	}
	t, idToken, scope, err := g.token(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {issued}, "code": {q.Get("code")},
		"code_verifier": {verifier}, "redirect_uri": {redirect}, "resource": {chatGPTResource},
	})
	if err != nil {
		return none, err
	}
	if err := g.checkIDToken(idToken, issued, nonce); err != nil {
		return none, err
	}
	if !slices.Contains(strings.Fields(scope), planScope) {
		return none, errors.New("you signed in but did not let deplens use your ChatGPT plan; sign in again and allow it, or use an API key (deplens auth login openai)")
	}
	t.ClientID = issued
	return t, nil
}

// Refresh exchanges a refresh token, which OpenAI replaces every time.
func (g *ChatGPT) Refresh(ctx context.Context, clientID, refresh string) (ChatGPTTokens, error) {
	t, _, _, err := g.token(ctx, url.Values{
		"grant_type": {"refresh_token"}, "client_id": {clientID}, "refresh_token": {refresh}, "resource": {chatGPTResource},
	})
	t.ClientID = clientID
	return t, err
}

func (g *ChatGPT) post(ctx context.Context, endpoint string, form url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return g.do(req)
}

func (g *ChatGPT) get(ctx context.Context, endpoint, bearer string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, nil, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return g.do(req)
}

func (g *ChatGPT) do(req *http.Request) (int, []byte, error) {
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("reaching OpenAI: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, b, err
}

func (g *ChatGPT) token(ctx context.Context, form url.Values) (t ChatGPTTokens, idToken, scope string, err error) {
	status, b, err := g.post(ctx, g.Issuer+"/api/accounts/oauth/token", form)
	if err != nil {
		return t, "", "", err
	}
	var out struct {
		Access    string          `json:"access_token"`
		Refresh   string          `json:"refresh_token"`
		ID        string          `json:"id_token"`
		Scope     string          `json:"scope"`
		ExpiresIn int             `json:"expires_in"`
		Error     json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(b, &out) // a failure may not be JSON
	if status != http.StatusOK || out.Access == "" || out.Refresh == "" {
		code := errorCode(out.Error)
		switch code {
		case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired",
			"refresh_token_invalidated", "refresh_token_reused":
			if form.Get("grant_type") == "refresh_token" {
				return t, "", "", errSignInAgain
			}
		}
		return t, "", "", fmt.Errorf("OpenAI answered %d to the sign-in %q", status, code)
	}
	t.Access, t.Refresh = out.Access, out.Refresh
	t.Expires = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	return t, out.ID, out.Scope, nil
}

// errorCode reads "error" as OAuth ("code") or as the API ({"code": ...}).
func errorCode(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var o struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &o) // no code is fine
		s = o.Code
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

// checkIDToken checks who the token is for. Its signature is not verified:
// it arrives directly from the token endpoint over TLS, which OpenID Connect
// Core 3.1.3.7 accepts instead, and deplens grants nothing based on it.
func (g *ChatGPT) checkIDToken(token, clientID, nonce string) error {
	bad := errors.New("OpenAI returned an identity token that does not match this sign-in")
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return bad
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return bad
	}
	var c struct {
		Issuer   string          `json:"iss"`
		Audience json.RawMessage `json:"aud"`
		Expires  int64           `json:"exp"`
		Nonce    string          `json:"nonce"`
	}
	if json.Unmarshal(payload, &c) != nil {
		return bad
	}
	var audiences []string
	var one string
	if json.Unmarshal(c.Audience, &one) == nil {
		audiences = []string{one}
	} else if json.Unmarshal(c.Audience, &audiences) != nil {
		return bad
	}
	if strings.TrimSuffix(c.Issuer, "/") != g.Issuer || !slices.Contains(audiences, clientID) ||
		c.Nonce != nonce || time.Now().After(time.Unix(c.Expires, 0)) {
		return bad
	}
	return nil
}

// Models lists the models the account can use, in the server's order.
func (g *ChatGPT) Models(ctx context.Context, access string) ([]string, error) {
	status, b, err := g.get(ctx, g.API+"/models", access)
	if err != nil {
		return nil, err
	}
	var out struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
		} `json:"models"`
	}
	if status != http.StatusOK || json.Unmarshal(b, &out) != nil {
		return nil, fmt.Errorf("OpenAI answered %d when listing models", status)
	}
	var models []string
	for _, m := range out.Models {
		if m.Visibility == "list" && m.Slug != "" {
			models = append(models, m.Slug)
		}
	}
	return models, nil
}

// Revoke ends the session on OpenAI's side.
func (g *ChatGPT) Revoke(ctx context.Context, clientID, refresh string) error {
	status, b, err := g.get(ctx, g.Issuer+"/.well-known/openid-configuration", "")
	if err != nil {
		return err
	}
	var conf struct {
		Revocation string `json:"revocation_endpoint"`
	}
	// The token is only ever sent back to the service that issued it.
	if status != http.StatusOK || json.Unmarshal(b, &conf) != nil || !strings.HasPrefix(conf.Revocation, g.Issuer+"/") {
		return errors.New("OpenAI did not say where to revoke the sign-in")
	}
	status, _, err = g.post(ctx, conf.Revocation, url.Values{
		"token": {refresh}, "token_type_hint": {"refresh_token"}, "client_id": {clientID},
	})
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("OpenAI answered %d when revoking the sign-in", status)
	}
	return err
}

// newHostID is a random UUID naming this installation.
func newHostID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// ChatGPTIdentity returns what to sign in with, creating the host id on the
// first use. newAccount forgets the registered client.
func (s *Store) ChatGPTIdentity(newAccount bool) (ChatGPTIdentity, error) {
	c, err := s.Load()
	if err != nil {
		return ChatGPTIdentity{}, err
	}
	if c.ChatGPT == nil {
		c.ChatGPT = &ChatGPTIdentity{}
	}
	if newAccount {
		c.ChatGPT.ClientID = ""
	}
	if c.ChatGPT.HostID == "" {
		if c.ChatGPT.HostID, err = newHostID(); err != nil {
			return ChatGPTIdentity{}, err
		}
	}
	return *c.ChatGPT, s.save(c)
}

// LoginChatGPT saves a sign-in and makes it the default provider.
func (s *Store) LoginChatGPT(t ChatGPTTokens, model string) (string, error) {
	// A refresh of the previous session must not replace the new one.
	ctx, cancel := context.WithTimeout(context.Background(), revokeTimeout)
	defer cancel()
	unlock, err := s.lock(ctx, chatGPTLock)
	if err != nil {
		return "", err
	}
	defer unlock()
	secret, err := json.Marshal(chatGPTSecret{ClientID: t.ClientID, RefreshToken: t.Refresh})
	if err != nil {
		return "", err
	}
	where, err := s.Login(ai.Settings{Provider: ai.ChatGPTID, Model: model, Key: string(secret)})
	if err != nil {
		return "", err
	}
	c, err := s.Load()
	if err != nil {
		return "", err
	}
	if c.ChatGPT == nil {
		c.ChatGPT = &ChatGPTIdentity{}
	}
	c.ChatGPT.ClientID = t.ClientID
	return where, s.save(c)
}

func (s *Store) chatGPTSecret() (chatGPTSecret, error) {
	var secret chatGPTSecret
	c, err := s.Load()
	if err != nil {
		return secret, err
	}
	raw, err := s.savedKey(ai.ChatGPTID, c.Providers[ai.ChatGPTID].KeyStore)
	if err != nil {
		return secret, err
	}
	if json.Unmarshal([]byte(raw), &secret) != nil || secret.RefreshToken == "" {
		return secret, errSignInAgain
	}
	return secret, nil
}

// RevokeChatGPT ends the saved session on OpenAI's side, if there is one.
func (s *Store) RevokeChatGPT(ctx context.Context, g *ChatGPT) error {
	secret, err := s.chatGPTSecret()
	if errors.Is(err, errSignInAgain) {
		return nil // nothing saved
	}
	if err != nil {
		return err
	}
	return g.Revoke(ctx, secret.ClientID, secret.RefreshToken)
}

// chatGPTTokens refreshes the saved session as access tokens are needed.
type chatGPTTokens struct {
	store *Store
	flow  *ChatGPT

	mu      sync.Mutex
	access  string
	expires time.Time
}

func (s *Store) chatGPTTokens(flow *ChatGPT) *chatGPTTokens {
	return &chatGPTTokens{store: s, flow: flow}
}

// Token implements ai.TokenSource.
func (t *chatGPTTokens) Token(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.access != "" && time.Until(t.expires) > time.Minute {
		return t.access, nil
	}
	// A refresh token works once: two processes must not use the same one.
	unlock, err := t.store.lock(ctx, chatGPTLock)
	if err != nil {
		return "", err
	}
	defer unlock()
	secret, err := t.store.chatGPTSecret()
	if err != nil {
		return "", err
	}
	fresh, err := t.flow.Refresh(ctx, secret.ClientID, secret.RefreshToken)
	if err != nil {
		return "", err
	}
	if err := t.store.replaceChatGPTSecret(chatGPTSecret{ClientID: secret.ClientID, RefreshToken: fresh.Refresh}); err != nil {
		return "", fmt.Errorf("saving the renewed ChatGPT sign-in: %w", err)
	}
	t.access, t.expires = fresh.Access, fresh.Expires
	return t.access, nil
}

func (s *Store) replaceChatGPTSecret(secret chatGPTSecret) error {
	b, err := json.Marshal(secret)
	if err != nil {
		return err
	}
	where, err := s.storeKey(ai.ChatGPTID, string(b))
	if err != nil {
		return err
	}
	c, err := s.Load()
	if err != nil {
		return err
	}
	saved := c.Providers[ai.ChatGPTID]
	if saved.KeyStore == where {
		return nil
	}
	saved.KeyStore = where
	c.Providers[ai.ChatGPTID] = saved
	return s.save(c)
}

// lock takes a lock file, breaking one left behind by a process that died.
func (s *Store) lock(ctx context.Context, name string) (func(), error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(s.Dir, name)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if info, serr := os.Stat(path); serr == nil && time.Since(info.ModTime()) > time.Minute {
			_ = os.Remove(path)
			continue
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for another deplens to renew the sign-in: %w", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}
