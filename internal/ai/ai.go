// Package ai is the optional model layer (ADR-0008, ADR-0018): a Provider
// turns a prompt into JSON that follows a schema. One adapter per wire
// protocol (Gemini, Anthropic, OpenAI-compatible) sits behind it, so the
// rest of deplens does not know which model the user chose.
package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Request is one generation: instructions, the user content and the shape
// of the JSON answer.
type Request struct {
	System string
	Prompt string
	// Schema is a JSON Schema using only type, properties, items, enum,
	// required and additionalProperties=false, with every property required:
	// the subset all providers accept. Adapters translate it as needed.
	Schema map[string]any
}

// Provider is a model the user has access to.
type Provider interface {
	// Name says who receives the data, including the host for custom
	// endpoints.
	Name() string
	Model() string
	// Generate returns the model's JSON answer as text.
	Generate(ctx context.Context, req Request) (string, error)
}

// ErrNoKey means no provider is configured.
var ErrNoKey = errors.New("no AI provider is configured; run `deplens auth login`")

const (
	timeout   = 3 * time.Minute
	maxAnswer = 1 << 20
)

// httpClient never follows redirects: a redirect would carry the key to
// wherever the server points.
func httpClient() *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// redact removes the key from a server's message. It must run before clip,
// which could otherwise cut the key in half and leave part of it.
func redact(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, "[key]")
}

// scrub removes the key from an error, should anything ever echo it.
func scrub(err error, key string) error {
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(redact(err.Error(), key))
}

func clip(s string) string {
	const n = 300
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}
