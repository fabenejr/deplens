// Package ai is the optional model layer (ADR-0008): a Provider turns a
// prompt into JSON that follows a schema. Users bring their own key; without
// one deplens works the same, minus the summary.
package ai

import (
	"context"
	"errors"
	"os"
	"strings"
)

// Request is one generation: instructions, the user content and the shape
// of the JSON answer.
type Request struct {
	System string
	Prompt string
	// Schema uses the OpenAPI subset common to providers: type (OBJECT,
	// ARRAY, STRING, ...), properties, items, enum, required.
	Schema map[string]any
}

// Provider is a model reachable with the user's own key.
type Provider interface {
	Name() string
	Model() string
	// Generate returns the model's JSON answer as text.
	Generate(ctx context.Context, req Request) (string, error)
}

// ErrNoKey means no provider is configured.
var ErrNoKey = errors.New("no AI key is set; set GEMINI_API_KEY to get a summary")

// Environment variables read by FromEnv.
const (
	EnvGeminiKey = "GEMINI_API_KEY"
	EnvGoogleKey = "GOOGLE_API_KEY"
	EnvModel     = "DEPLENS_AI_MODEL"
)

// FromEnv returns the provider configured in the environment.
func FromEnv() (Provider, error) {
	return fromLookup(os.Getenv)
}

func fromLookup(env func(string) string) (Provider, error) {
	key := strings.TrimSpace(env(EnvGeminiKey))
	if key == "" {
		key = strings.TrimSpace(env(EnvGoogleKey))
	}
	if key == "" {
		return nil, ErrNoKey
	}
	return NewGemini(key, strings.TrimSpace(env(EnvModel))), nil
}
