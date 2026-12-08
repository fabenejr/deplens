package aiconfig

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// OpenRouter signs the user in through the browser with OAuth PKCE and
// returns a key that belongs to their account. It is the provider that
// offers this to third-party command line tools.
type OpenRouter struct {
	AuthURL string
	KeysURL string
	HTTP    *http.Client
	// Open shows the sign-in page to the user.
	Open func(url string)
}

// NewOpenRouter returns the flow for openrouter.ai.
func NewOpenRouter(open func(string)) *OpenRouter {
	return &OpenRouter{
		AuthURL: "https://openrouter.ai/auth",
		KeysURL: "https://openrouter.ai/api/v1/auth/keys",
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		Open:    open,
	}
}

// Login waits for the browser to come back to a one-time address on this
// machine, then exchanges the code for a key.
func (o *OpenRouter) Login(ctx context.Context) (string, error) {
	verifier, err := random()
	if err != nil {
		return "", err
	}
	nonce, err := random()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	hasCode := func(q url.Values) bool { return q.Get("code") != "" }
	q, err := awaitCallback(ctx, "/callback/"+nonce, hasCode, func(callback string) {
		o.Open(o.AuthURL + "?" + url.Values{
			"callback_url":          {callback},
			"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
			"code_challenge_method": {"S256"},
		}.Encode())
	})
	if err != nil {
		return "", err
	}
	return o.exchange(ctx, q.Get("code"), verifier)
}

func (o *OpenRouter) exchange(ctx context.Context, code, verifier string) (string, error) {
	b, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "code_challenge_method": "S256"})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.KeysURL, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("finishing the sign-in: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("finishing the sign-in: OpenRouter answered %s", resp.Status)
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil || out.Key == "" {
		return "", errors.New("finishing the sign-in: OpenRouter returned no key")
	}
	return out.Key, nil
}
