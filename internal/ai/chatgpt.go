package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ChatGPTUsageURL is where a user sees and limits what apps spend of their
// ChatGPT plan.
const ChatGPTUsageURL = "https://chatgpt.com/settings/usage"

const chatGPTAPI = "https://api.openai.com/v1"

// maxStream bounds the whole event stream, which repeats the answer.
const maxStream = 8 << 20

// TokenSource gives a short-lived access token of a signed-in user.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// chatGPT spends the user's ChatGPT plan through the Responses API ("Sign in
// with ChatGPT"). The API requires store=false and stream=true.
type chatGPT struct {
	http   *http.Client
	base   string
	tokens TokenSource
	model  string
}

func newChatGPT(model string, tokens TokenSource) *chatGPT {
	return &chatGPT{http: httpClient(), base: chatGPTAPI, tokens: tokens, model: model}
}

func (c *chatGPT) Name() string  { return ChatGPTID }
func (c *chatGPT) Model() string { return c.model }

func (c *chatGPT) Generate(ctx context.Context, r Request) (string, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"model":        c.model,
		"instructions": r.System,
		"input":        []map[string]string{{"role": "user", "content": r.Prompt}},
		"store":        false,
		"stream":       true,
	}
	if r.Schema != nil {
		body["text"] = map[string]any{"format": map[string]any{"type": "json_schema", "name": "answer", "strict": true, "schema": r.Schema}}
	}
	out, status, err := c.send(ctx, token, body)
	// Not every model takes a response format: ask for the shape in words.
	if status == http.StatusBadRequest && r.Schema != nil {
		schema, merr := json.Marshal(r.Schema)
		if merr != nil {
			return "", merr
		}
		delete(body, "text")
		body["instructions"] = r.System + "\nAnswer with only a JSON object that follows this JSON Schema:\n" + string(schema)
		out, _, err = c.send(ctx, token, body)
	}
	if err != nil {
		return "", scrub(err, token)
	}
	return out, nil
}

func (c *chatGPT) send(ctx context.Context, token string, body map[string]any) (string, int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/responses", bytes.NewReader(b))
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("calling ChatGPT: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16)) // best effort for the message
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(raw, &e) // the body may not be JSON
		msg := e.Error.Message
		if msg == "" {
			msg = e.Detail
		}
		return "", resp.StatusCode, chatGPTError(e.Error.Code, resp.Status+" "+redact(msg, token))
	}
	out, err := readStream(io.LimitReader(resp.Body, maxStream), token)
	return out, resp.StatusCode, err
}

// chatGPTError turns the plan-usage codes into advice.
func chatGPTError(code, detail string) error {
	switch code {
	case "subscription_sharing_usage_limit_exceeded":
		return errors.New("your ChatGPT plan's usage limit was reached; see " + ChatGPTUsageURL)
	case "subscription_sharing_user_not_eligible":
		return errors.New("this account or workspace cannot use its ChatGPT plan in other apps; use an API key instead (deplens auth login openai)")
	}
	return fmt.Errorf("ChatGPT answered: %s", clip(strings.TrimSpace(code+" "+detail)))
}

type streamEvent struct {
	Type     string `json:"type"`
	Delta    string `json:"delta"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Response struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"response"`
}

// readStream collects the answer from the server-sent events. Only
// response.completed means success.
func readStream(r io.Reader, token string) (string, error) {
	var out strings.Builder
	lines := bufio.NewReader(r)
	for {
		line, err := lines.ReadString('\n')
		var ev streamEvent
		if data, ok := strings.CutPrefix(line, "data:"); ok && json.Unmarshal([]byte(strings.TrimSpace(data)), &ev) == nil {
			switch ev.Type {
			case "response.output_text.delta":
				if out.Len()+len(ev.Delta) > maxAnswer {
					return "", errors.New("the model's answer is too long")
				}
				out.WriteString(ev.Delta)
			case "response.refusal.delta":
				return "", errors.New("ChatGPT refused the request")
			case "response.completed":
				if out.Len() == 0 {
					return "", errors.New("ChatGPT returned an empty answer")
				}
				return out.String(), nil
			case "response.failed":
				return "", chatGPTError(ev.Response.Error.Code, redact(ev.Response.Error.Message, token))
			case "response.incomplete":
				return "", errors.New("the model stopped before finishing its answer")
			case "error":
				return "", chatGPTError(ev.Code, redact(ev.Message, token))
			}
		}
		if err != nil {
			return "", errors.New("the answer from ChatGPT was interrupted")
		}
	}
}
