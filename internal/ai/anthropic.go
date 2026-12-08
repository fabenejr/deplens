package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultAnthropicModel is the Claude model used unless the user names one.
const DefaultAnthropicModel = "claude-opus-5-5"

// answerTokens bounds a report, thinking included.
const answerTokens = 16000

// claude calls the Messages API through the official SDK.
type claude struct {
	client anthropic.Client
	key    string
	model  string
}

// NewAnthropic returns a Claude provider. With an empty key the SDK finds
// its own credentials, such as the `ant auth login` browser sign-in.
func NewAnthropic(key, model string, opts ...option.RequestOption) Provider {
	all := []option.RequestOption{option.WithHTTPClient(httpClient())}
	if key != "" {
		all = append(all, option.WithAPIKey(key))
	}
	return &claude{client: anthropic.NewClient(append(all, opts...)...), key: key, model: model}
}

// Name implements Provider.
func (c *claude) Name() string { return AnthropicID }

// Model implements Provider.
func (c *claude) Model() string { return c.model }

// recent reports whether the model takes an effort level and server-side
// refusal fallbacks; older and smaller models reject them.
func recent(model string) bool {
	for _, m := range []string{"claude-fable-5-1", "claude-fable-5-2", "claude-opus-5", "claude-sonnet-5-5"} {
		if strings.HasPrefix(model, m) {
			return true
		}
	}
	return false
}

// Generate implements Provider.
func (c *claude) Generate(ctx context.Context, req Request) (string, error) {
	params := anthropic.BetaMessageNewParams{
		Model:     c.model,
		MaxTokens: answerTokens,
		System:    []anthropic.BetaTextBlockParam{{Text: req.System}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(req.Prompt))},
	}
	if req.Schema != nil {
		params.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: req.Schema}
	}
	if recent(c.model) {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffortMedium
		// A request the safety classifiers decline is served by another
		// model instead of failing.
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	resp, err := c.client.Beta.Messages.New(ctx, params, option.WithRequestTimeout(timeout))
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return "", scrub(fmt.Errorf("anthropic answered %d: %s", apiErr.StatusCode, clip(redact(errorMessage([]byte(apiErr.RawJSON())), c.key))), c.key)
		}
		return "", scrub(fmt.Errorf("calling Anthropic: %w", err), c.key)
	}
	switch resp.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return "", errors.New("claude declined the request")
	case anthropic.BetaStopReasonMaxTokens:
		return "", errors.New("the answer from Claude was cut off by its length limit")
	}
	var text strings.Builder
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	if text.Len() == 0 {
		return "", errors.New("claude returned an empty answer")
	}
	return text.String(), nil
}
