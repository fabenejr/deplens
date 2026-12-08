package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// DefaultGeminiModel is a current Flash model; DEPLENS_AI_MODEL overrides it.
const DefaultGeminiModel = "gemini-3.6-flash"

const geminiBase = "https://generativelanguage.googleapis.com/v1beta/"

// Gemini calls the Gemini API's generateContent. The key travels only in the
// x-goog-api-key header, never in a URL or an error message.
type Gemini struct {
	HTTP  *http.Client
	Base  string // API base with a trailing slash; tests point it elsewhere
	key   string
	model string
}

var geminiModelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// NewGemini returns a Gemini provider; an empty or invalid model means
// DefaultGeminiModel.
func NewGemini(key, model string) *Gemini {
	model = strings.TrimPrefix(model, "models/")
	if !geminiModelRE.MatchString(model) {
		model = DefaultGeminiModel
	}
	return &Gemini{HTTP: httpClient(), Base: geminiBase, key: key, model: model}
}

// Name implements Provider.
func (g *Gemini) Name() string { return "gemini" }

// Model implements Provider.
func (g *Gemini) Model() string { return g.model }

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  struct {
		ResponseMimeType string         `json:"responseMimeType"`
		ResponseSchema   map[string]any `json:"responseSchema,omitempty"`
	} `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

// Generate implements Provider.
func (g *Gemini) Generate(ctx context.Context, req Request) (string, error) {
	var body geminiRequest
	if req.System != "" {
		body.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: req.System}}}
	}
	body.Contents = []geminiContent{{Role: "user", Parts: []geminiPart{{Text: req.Prompt}}}}
	body.GenerationConfig.ResponseMimeType = "application/json"
	body.GenerationConfig.ResponseSchema = geminiSchema(req.Schema)
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	u := g.Base + "models/" + url.PathEscape(g.model) + ":generateContent"
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("x-goog-api-key", g.key)
	resp, err := g.HTTP.Do(hr)
	if err != nil {
		return "", scrub(fmt.Errorf("calling Gemini: %w", err), g.key)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return "", scrub(err, g.key)
	}
	if len(raw) > maxAnswer {
		return "", errors.New("the Gemini answer is too large")
	}
	var out geminiResponse
	jerr := json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		msg := resp.Status
		if jerr == nil && out.Error != nil && out.Error.Message != "" {
			msg = fmt.Sprintf("%s: %s", resp.Status, clip(redact(out.Error.Message, g.key)))
		}
		return "", scrub(fmt.Errorf("gemini answered %s", msg), g.key)
	}
	if jerr != nil {
		return "", fmt.Errorf("reading the Gemini answer: %w", jerr)
	}
	if out.PromptFeedback.BlockReason != "" {
		return "", fmt.Errorf("gemini refused the request: %s", out.PromptFeedback.BlockReason)
	}
	if len(out.Candidates) == 0 {
		return "", errors.New("gemini returned no answer")
	}
	var text strings.Builder
	for _, p := range out.Candidates[0].Content.Parts {
		text.WriteString(p.Text)
	}
	if text.Len() == 0 {
		return "", fmt.Errorf("gemini returned an empty answer (%s)", out.Candidates[0].FinishReason)
	}
	return text.String(), nil
}

// geminiSchema rewrites a JSON Schema into Gemini's OpenAPI subset: type
// names in capitals and no additionalProperties.
func geminiSchema(s map[string]any) map[string]any {
	if s == nil {
		return nil
	}
	out := make(map[string]any, len(s))
	for k, v := range s {
		switch k {
		case "additionalProperties":
			continue
		case "type":
			if t, ok := v.(string); ok {
				v = strings.ToUpper(t)
			}
		case "items":
			if m, ok := v.(map[string]any); ok {
				v = geminiSchema(m)
			}
		case "properties":
			if props, ok := v.(map[string]any); ok {
				mapped := make(map[string]any, len(props))
				for name, p := range props {
					if m, ok := p.(map[string]any); ok {
						p = geminiSchema(m)
					}
					mapped[name] = p
				}
				v = mapped
			}
		}
		out[k] = v
	}
	return out
}
