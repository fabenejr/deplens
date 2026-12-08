package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFromEnv(t *testing.T) {
	env := map[string]string{}
	lookup := func(k string) string { return env[k] }
	if _, err := fromLookup(lookup); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	env[EnvGoogleKey] = "g"
	p, err := fromLookup(lookup)
	if err != nil || p.Name() != "gemini" || p.Model() != DefaultGeminiModel {
		t.Fatalf("google key: %v %v", p, err)
	}
	env[EnvGeminiKey], env[EnvModel] = "k", "models/gemini-x-flash"
	p, _ = fromLookup(lookup)
	if p.Model() != "gemini-x-flash" || p.(*Gemini).key != "k" {
		t.Errorf("model %q", p.Model())
	}
	if NewGemini("k", "../evil").Model() != DefaultGeminiModel {
		t.Error("invalid model names fall back to the default")
	}
}

func TestGeminiGenerate(t *testing.T) {
	var got struct {
		path, key, query string
		body             map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.key, got.query = r.URL.Path, r.Header.Get("x-goog-api-key"), r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got.body)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"{\"summary\":"},{"text":"\"ok\"}"}]},"finishReason":"STOP"}]}`))
	}))
	defer srv.Close()
	g := NewGemini("secret-key", "m1")
	g.Base = srv.URL + "/v1beta/"
	out, err := g.Generate(context.Background(), Request{System: "sys", Prompt: "hi", Schema: map[string]any{"type": "OBJECT"}})
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"summary":"ok"}` {
		t.Errorf("text = %q", out)
	}
	if got.path != "/v1beta/models/m1:generateContent" || got.key != "secret-key" || got.query != "" {
		t.Errorf("request: %+v", got)
	}
	gc := got.body["generationConfig"].(map[string]any)
	if gc["responseMimeType"] != "application/json" || gc["responseSchema"] == nil || got.body["systemInstruction"] == nil {
		t.Errorf("body: %v", got.body)
	}
	for _, k := range []string{"temperature", "topP", "topK"} {
		if _, ok := gc[k]; ok {
			t.Errorf("%s must not be sent", k)
		}
	}
}

func TestGeminiErrors(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
		want   string
	}{
		"api error": {400, `{"error":{"code":400,"message":"API key not valid: secret-key","status":"INVALID_ARGUMENT"}}`, "API key not valid"},
		"blocked":   {200, `{"promptFeedback":{"blockReason":"SAFETY"}}`, "SAFETY"},
		"empty":     {200, `{"candidates":[{"content":{"parts":[]},"finishReason":"MAX_TOKENS"}]}`, "MAX_TOKENS"},
		"no answer": {200, `{}`, "no answer"},
		"not json":  {502, `<html>bad gateway</html>`, "502"},
	}
	for name, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		g := NewGemini("secret-key", "")
		g.Base = srv.URL + "/"
		_, err := g.Generate(context.Background(), Request{Prompt: "x"})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), "secret-key") {
			t.Errorf("%s: the key leaked into the error: %v", name, err)
		}
	}
}
