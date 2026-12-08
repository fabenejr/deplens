package ai

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Provider ids.
const (
	GeminiID     = "gemini"
	AnthropicID  = "anthropic"
	OpenAIID     = "openai"
	OpenRouterID = "openrouter"
	OllamaID     = "ollama"
	ChatGPTID    = "chatgpt"
	CompatibleID = "compatible"
)

// Spec describes a provider a user can choose.
type Spec struct {
	ID    string
	Label string
	// EnvKeys are the environment variables that hold its key.
	EnvKeys []string
	// DefaultModel is empty when the user must name one.
	DefaultModel string
	// BaseURL is the API root; empty when the user must give one.
	BaseURL string
	// KeyURL is where a key is created.
	KeyURL string
	// KeyOptional providers work without a key.
	KeyOptional bool
	// CustomURL allows the user to point the provider at another server.
	CustomURL bool
}

// specs is in the order used to pick a provider from the environment.
var specs = []Spec{
	{ID: GeminiID, Label: "Google Gemini", EnvKeys: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"},
		DefaultModel: DefaultGeminiModel, BaseURL: geminiBase, KeyURL: "https://aistudio.google.com/apikey"},
	{ID: AnthropicID, Label: "Anthropic Claude", EnvKeys: []string{"ANTHROPIC_API_KEY"},
		DefaultModel: DefaultAnthropicModel, KeyURL: "https://platform.claude.com/settings/keys",
		// Without a key the SDK uses the `ant auth login` browser sign-in.
		KeyOptional: true},
	{ID: OpenAIID, Label: "OpenAI", EnvKeys: []string{"OPENAI_API_KEY"},
		DefaultModel: "gpt-6.2-astra", BaseURL: "https://api.openai.com/v1", KeyURL: "https://platform.openai.com/api-keys"},
	{ID: ChatGPTID, Label: "ChatGPT plan (browser sign-in, no key)"},
	{ID: OpenRouterID, Label: "OpenRouter (many models, browser sign-in)", EnvKeys: []string{"OPENROUTER_API_KEY"},
		DefaultModel: "google/gemini-3.6-flash", BaseURL: "https://openrouter.ai/api/v1", KeyURL: "https://openrouter.ai/keys"},
	{ID: OllamaID, Label: "Ollama (local models, no key)", BaseURL: "http://127.0.0.1:11434/v1",
		KeyOptional: true, CustomURL: true},
	{ID: CompatibleID, Label: "Other OpenAI-compatible server", EnvKeys: []string{"DEPLENS_AI_API_KEY"},
		KeyOptional: true, CustomURL: true},
}

// Specs lists the providers.
func Specs() []Spec { return append([]Spec(nil), specs...) }

// Lookup finds a provider by id.
func Lookup(id string) (Spec, error) {
	ids := make([]string, 0, len(specs))
	for _, s := range specs {
		if s.ID == id {
			return s, nil
		}
		ids = append(ids, s.ID)
	}
	return Spec{}, fmt.Errorf("unknown AI provider %q (choose %s)", id, strings.Join(ids, ", "))
}

// Settings configure one provider.
type Settings struct {
	Provider string
	Model    string // empty means the provider's default
	BaseURL  string // only for providers with CustomURL
	Key      string
	// Tokens replaces Key for chatgpt, which signs in instead.
	Tokens TokenSource
}

var modelRE = regexp.MustCompile(`^[A-Za-z0-9~][A-Za-z0-9._:/@-]{0,199}$`)

// New builds the adapter for s.
func New(s Settings) (Provider, error) {
	spec, err := Lookup(s.Provider)
	if err != nil {
		return nil, err
	}
	model := s.Model
	if model == "" {
		model = spec.DefaultModel
	}
	if model == "" {
		return nil, fmt.Errorf("%s needs a model name (-model)", spec.ID)
	}
	if !modelRE.MatchString(model) || strings.Contains(model, "..") {
		return nil, fmt.Errorf("%q is not a model name", model)
	}
	if spec.ID == ChatGPTID {
		if s.Tokens == nil {
			return nil, fmt.Errorf("%w: not signed in to ChatGPT (deplens auth login chatgpt)", ErrNoKey)
		}
		return newChatGPT(model, s.Tokens), nil
	}
	if s.Key == "" && !spec.KeyOptional {
		return nil, fmt.Errorf("%w: no key for %s", ErrNoKey, spec.ID)
	}
	base := spec.BaseURL
	if spec.CustomURL && s.BaseURL != "" {
		base = s.BaseURL
	}
	switch spec.ID {
	case GeminiID:
		if strings.ContainsAny(strings.TrimPrefix(model, "models/"), "/:") {
			return nil, fmt.Errorf("%q is not a Gemini model name", model)
		}
		return NewGemini(s.Key, model), nil
	case AnthropicID:
		return NewAnthropic(s.Key, model), nil
	}
	name := spec.ID
	if spec.CustomURL {
		if base == "" {
			return nil, fmt.Errorf("%s needs the server's URL (-base-url)", spec.ID)
		}
		host, err := checkBaseURL(base, s.Key != "")
		if err != nil {
			return nil, err
		}
		if spec.ID == CompatibleID || !loopback(host) {
			name = spec.ID + " (" + host + ")"
		}
	}
	return newOpenAI(name, base, s.Key, model), nil
}

// checkBaseURL accepts https, and plain http only on this machine or when
// there is no key to expose.
func checkBaseURL(base string, hasKey bool) (host string, err error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") {
		// The text is not echoed: it may carry a password or a key.
		return "", errors.New("that is not a server URL such as https://host/v1")
	}
	if u.Scheme == "http" && hasKey && !loopback(u.Host) {
		return "", fmt.Errorf("refusing to send a key over plain http to %s; use https", u.Host)
	}
	return u.Host, nil
}

func loopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
