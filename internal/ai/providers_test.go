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

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

func TestNew(t *testing.T) {
	ok := []Settings{
		{Provider: GeminiID, Key: "k"},
		{Provider: AnthropicID},
		{Provider: OpenAIID, Key: "k"},
		{Provider: OpenRouterID, Key: "k", Model: "meta-llama/llama-x:free"},
		{Provider: OllamaID, Model: "qwen3:8b"},
		{Provider: CompatibleID, Model: "m", BaseURL: "https://api.example.com/v1", Key: "k"},
	}
	for _, s := range ok {
		if _, err := New(s); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := map[string]Settings{
		"unknown":         {Provider: "nope"},
		"no key":          {Provider: OpenAIID},
		"no model":        {Provider: OllamaID},
		"no url":          {Provider: CompatibleID, Model: "m"},
		"key over http":   {Provider: CompatibleID, Model: "m", Key: "k", BaseURL: "http://example.com/v1"},
		"url credentials": {Provider: CompatibleID, Model: "m", BaseURL: "https://u:p@example.com/v1"},
		"model traversal": {Provider: GeminiID, Key: "k", Model: "../evil"},
	}
	for name, s := range bad {
		if _, err := New(s); err == nil {
			t.Errorf("%s: accepted %+v", name, s)
		}
	}
	if _, err := New(bad["no key"]); !errors.Is(err, ErrNoKey) {
		t.Errorf("missing key: %v", err)
	}
	p, _ := New(Settings{Provider: CompatibleID, Model: "m", BaseURL: "https://api.example.com/v1"})
	if p.Name() != "compatible (api.example.com)" {
		t.Errorf("a custom server must be named: %q", p.Name())
	}
	// The base URL of a fixed provider cannot be redirected.
	p, _ = New(Settings{Provider: OpenAIID, Key: "k", BaseURL: "https://evil.example/v1"})
	if got := p.(*openAI).base; got != "https://api.openai.com/v1" {
		t.Errorf("base = %q", got)
	}
}

var testSchema = map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}

func TestOpenAIFallsBackWithoutSchemaSupport(t *testing.T) {
	var bodies []chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret-key" {
			http.Error(w, "bad request path", http.StatusNotFound)
			return
		}
		var body chatRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		if body.ResponseFormat != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"response_format is not supported"}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{}"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()
	p, err := New(Settings{Provider: CompatibleID, Model: "m", BaseURL: srv.URL + "/v1/", Key: "secret-key"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Generate(context.Background(), Request{System: "sys", Prompt: "hi", Schema: testSchema})
	if err != nil || out != "{}" {
		t.Fatalf("%q %v", out, err)
	}
	if len(bodies) != 2 || !strings.Contains(bodies[1].Messages[0].Content, "JSON Schema") || bodies[1].Messages[1].Content != "hi" {
		t.Errorf("requests: %+v", bodies)
	}
}

func TestOpenAIErrorsHideTheKeyAndDoNotRedirect(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the request followed a redirect")
	}))
	defer elsewhere.Close()
	for name, h := range map[string]http.HandlerFunc{
		"echo": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"bad key secret-key"}}`)
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
		},
		"cut off": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{"},"finish_reason":"length"}]}`)
		},
	} {
		srv := httptest.NewServer(h)
		_, err := newOpenAI("test", srv.URL, "secret-key", "m").Generate(context.Background(), Request{Prompt: "x"})
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "secret-key") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnthropicGenerate(t *testing.T) {
	var body map[string]any
	var path, key, beta string
	stop := "end_turn"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, key, beta = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("anthropic-beta")
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"claude-opus-5-5","stop_reason":"`+stop+`","content":[{"type":"thinking","thinking":"","signature":"s"},{"type":"text","text":"{\"a\":1}"}],"usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	defer srv.Close()
	p := NewAnthropic("secret-key", DefaultAnthropicModel, option.WithBaseURL(srv.URL))
	out, err := p.Generate(context.Background(), Request{System: "sys", Prompt: "hi", Schema: testSchema})
	if err != nil || out != `{"a":1}` {
		t.Fatalf("%q %v", out, err)
	}
	if path != "/v1/messages" || key != "Bearer secret-key" || !strings.Contains(beta, "server-side-fallback") {
		t.Errorf("path %q key %q beta %q", path, key, beta)
	}
	cfg, _ := body["output_config"].(map[string]any)
	if cfg["effort"] != "medium" || cfg["format"] == nil || body["fallbacks"] != "default" {
		t.Errorf("body: %v", body)
	}

	stop = "refusal"
	if _, err := p.Generate(context.Background(), Request{Prompt: "hi"}); err == nil {
		t.Error("a refusal must be an error")
	}

	stop = "end_turn"
	small := NewAnthropic("k", "claude-haiku-4-5", option.WithBaseURL(srv.URL))
	if _, err := small.Generate(context.Background(), Request{Prompt: "hi"}); err != nil {
		t.Fatal(err)
	}
	if body["fallbacks"] != nil || body["output_config"] != nil {
		t.Errorf("a small model must not get effort or fallbacks: %v", body)
	}
}
