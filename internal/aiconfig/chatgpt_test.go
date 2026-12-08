package aiconfig

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/fabenejr/deplens/internal/ai"
)

// fakeOpenAI issues rotating refresh tokens and remembers the nonce.
func fakeOpenAI(t *testing.T, scope string) (*ChatGPT, *string) {
	t.Helper()
	var nonce, revoked, base string
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/api/accounts/oauth/token":
			if r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") != "refresh-"+strconv.Itoa(count) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"refresh_token_reused"}`)
				return
			}
			count++
			claims, _ := json.Marshal(map[string]any{"iss": base, "aud": "oaiapp_1", "exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access-" + strconv.Itoa(count), "refresh_token": "refresh-" + strconv.Itoa(count),
				"id_token": "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s", "scope": scope, "expires_in": 3600,
			})
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{"revocation_endpoint": base + "/revoke"})
		case "/revoke":
			revoked = r.Form.Get("token")
		}
	}))
	t.Cleanup(srv.Close)
	base = srv.URL
	g := NewChatGPT(nil)
	g.Issuer = srv.URL
	g.Open = func(page string) {
		u, _ := url.Parse(page)
		q := u.Query()
		nonce = q.Get("nonce")
		if q.Get("client_id") != newClient || q.Get("agent_name_hint") != "deplens" || !strings.HasPrefix(q.Get("ext_agent_host_id"), "urn:uuid:") {
			t.Errorf("authorize: %s", page)
		}
		go func() {
			// A request without the right state is ignored.
			for _, state := range []string{"forged", q.Get("state")} {
				resp, err := http.Get(q.Get("redirect_uri") + "?code=c&client_id=oaiapp_1&state=" + url.QueryEscape(state))
				if err == nil {
					_ = resp.Body.Close()
				}
			}
		}()
	}
	return g, &revoked
}

func TestChatGPTSignInRefreshRevoke(t *testing.T) {
	keyring.MockInit()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := store(t, map[string]string{})
	g, revoked := fakeOpenAI(t, "openid "+planScope)
	id, err := s.ChatGPTIdentity(false)
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := g.SignIn(ctx, id.ClientID, id.HostID)
	if err != nil || tokens.ClientID != "oaiapp_1" {
		t.Fatalf("%+v %v", tokens, err)
	}
	if _, err := s.LoginChatGPT(tokens, "some-model"); err != nil {
		t.Fatal(err)
	}
	ch, err := s.Resolve("", "")
	if err != nil || ch.Settings.Provider != ai.ChatGPTID || ch.Settings.Key != "" || ch.Settings.Tokens == nil {
		t.Fatalf("%+v %v", ch, err)
	}
	// Each process refreshes once, and the replaced token is saved.
	for _, want := range []string{"access-2", "access-3"} {
		src := s.chatGPTTokens(g)
		for range 2 {
			if got, err := src.Token(ctx); err != nil || got != want {
				t.Fatalf("%q %v, want %q", got, err, want)
			}
		}
	}
	again, err := s.ChatGPTIdentity(false)
	if err != nil || again.ClientID != "oaiapp_1" || again.HostID != id.HostID {
		t.Fatalf("identity not kept: %+v %v", again, err)
	}
	if err := s.RevokeChatGPT(ctx, g); err != nil || *revoked != "refresh-3" {
		t.Fatalf("revoked %q, %v", *revoked, err)
	}
}

func TestChatGPTWithoutPlanPermission(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	g, _ := fakeOpenAI(t, "openid email")
	if _, err := g.SignIn(ctx, "", "urn:uuid:x"); err == nil || !strings.Contains(err.Error(), "did not let deplens") {
		t.Fatalf("%v", err)
	}
}
