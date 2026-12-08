package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fixedToken string

func (f fixedToken) Token(context.Context) (string, error) { return string(f), nil }

func TestChatGPT(t *testing.T) {
	var bodies []map[string]any
	reply := `data: {"type":"response.output_text.delta","delta":"{\"a\""}
data: {"type":"response.output_text.delta","delta":":1}"}
data: {"type":"response.completed"}
`
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		if b["text"] != nil { // this model takes no response format
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, reply)
	}))
	defer api.Close()
	c := newChatGPT("m", fixedToken("tok"))
	c.base = api.URL
	got, err := c.Generate(context.Background(), Request{System: "s", Prompt: "p", Schema: map[string]any{"type": "object"}})
	if err != nil || got != `{"a":1}` {
		t.Fatalf("%q %v", got, err)
	}
	last := bodies[len(bodies)-1]
	instructions, _ := last["instructions"].(string)
	if len(bodies) != 2 || last["store"] != false || last["stream"] != true || !strings.Contains(instructions, "JSON Schema") {
		t.Fatalf("requests: %+v", bodies)
	}

	for name, c := range map[string]struct{ stream, want string }{
		"cut":    {`data: {"type":"response.output_text.delta","delta":"half"}`, "interrupted"},
		"limit":  {`data: {"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded"}}}` + "\n", ChatGPTUsageURL},
		"refuse": {`data: {"type":"response.refusal.delta","delta":"no"}` + "\n", "refused"},
	} {
		if _, err := readStream(strings.NewReader(c.stream), ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
