package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// openAI speaks the Chat Completions protocol, which OpenAI, OpenRouter,
// Ollama, LM Studio, Groq, Mistral and many others serve.
type openAI struct {
	http  *http.Client
	name  string
	base  string
	key   string
	model string
}

func newOpenAI(name, base, key, model string) *openAI {
	return &openAI{http: httpClient(), name: name, base: strings.TrimRight(base, "/"), key: key, model: model}
}

// Name implements Provider.
func (o *openAI) Name() string { return o.name }

// Model implements Provider.
func (o *openAI) Model() string { return o.model }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Refusal string `json:"refusal,omitempty"`
}

type chatRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	ResponseFormat map[string]any `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message      chatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
}

type statusError struct {
	code int
	msg  string
}

func (e *statusError) Error() string { return e.msg }

// Generate implements Provider. Servers that do not support JSON schemas get
// a second request with the schema written into the instructions.
func (o *openAI) Generate(ctx context.Context, req Request) (string, error) {
	body := chatRequest{Model: o.model, Messages: []chatMessage{{Role: "system", Content: req.System}, {Role: "user", Content: req.Prompt}}}
	if req.Schema != nil {
		body.ResponseFormat = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "report", "strict": true, "schema": req.Schema}}
	}
	text, err := o.complete(ctx, body)
	var se *statusError
	if req.Schema != nil && errors.As(err, &se) && (se.code == http.StatusBadRequest || se.code == http.StatusUnprocessableEntity) {
		schema, jerr := json.Marshal(req.Schema)
		if jerr != nil {
			return "", jerr
		}
		body.ResponseFormat = nil
		body.Messages[0].Content = req.System + "\nAnswer with only a JSON object that follows this JSON Schema:\n" + string(schema)
		return o.complete(ctx, body)
	}
	return text, err
}

func (o *openAI) complete(ctx context.Context, body chatRequest) (string, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, o.base+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	if o.key != "" {
		hr.Header.Set("Authorization", "Bearer "+o.key)
	}
	resp, err := o.http.Do(hr)
	if err != nil {
		return "", scrub(fmt.Errorf("calling %s: %w", o.name, err), o.key)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return "", scrub(err, o.key)
	}
	if len(raw) > maxAnswer {
		return "", fmt.Errorf("the answer from %s is too large", o.name)
	}
	if resp.StatusCode != http.StatusOK {
		msg := fmt.Sprintf("%s answered %s", o.name, resp.Status)
		if m := errorMessage(raw); m != "" {
			msg += ": " + clip(redact(m, o.key))
		}
		return "", &statusError{code: resp.StatusCode, msg: scrub(errors.New(msg), o.key).Error()}
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("reading the answer from %s: %w", o.name, err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s returned no answer", o.name)
	}
	c := out.Choices[0]
	switch {
	case c.Message.Refusal != "":
		return "", fmt.Errorf("%s refused the request: %s", o.name, clip(redact(c.Message.Refusal, o.key)))
	case c.FinishReason == "length":
		return "", fmt.Errorf("the answer from %s was cut off by its length limit", o.name)
	case c.Message.Content == "":
		return "", fmt.Errorf("%s returned an empty answer (%s)", o.name, c.FinishReason)
	}
	return c.Message.Content, nil
}

// errorMessage reads the two error shapes in use: {"error":{"message":""}}
// and {"error":""}.
func errorMessage(raw []byte) string {
	var obj struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &obj) != nil || len(obj.Error) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(obj.Error, &s) == nil {
		return s
	}
	var m struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(obj.Error, &m)
	return m.Message
}
