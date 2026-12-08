package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fabenejr/deplens/internal/server"
)

// serveUI runs "ui" until its first stdout line matching ready, calls use with
// that line while the server is up, and returns everything it printed.
func serveUI(t *testing.T, ready *regexp.Regexp, use func(line string), args ...string) (stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	original := uiContext
	uiContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	t.Cleanup(func() { uiContext = original })

	r, w := io.Pipe()
	var errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		code := Run(append([]string{"ui", "-no-open", "-dir", "../lockfile/pnpm/testdata/workspace"}, args...), w, &errOut)
		_ = w.Close()
		done <- code
	}()

	var out strings.Builder
	used := false
	for lines := bufio.NewScanner(r); lines.Scan(); {
		out.WriteString(lines.Text() + "\n")
		if !used && ready.MatchString(lines.Text()) {
			used = true
			use(lines.Text())
			cancel()
		}
	}
	if code := <-done; code != exitOK || !used {
		t.Fatalf("exit %d, ready %v\n%s%s", code, used, out.String(), errOut.String())
	}
	return out.String(), errOut.String()
}

func TestUIJSON(t *testing.T) {
	var s session
	stdout, stderr := serveUI(t, regexp.MustCompile(`^\{`), func(line string) {
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, s.URL+"/api/version", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+s.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var v server.VersionInfo
		if err := json.NewDecoder(res.Body).Decode(&v); err != nil || v.APIVersion != s.APIVersion || v.Version != Version {
			t.Errorf("GET /api/version = %d %+v (%v)", res.StatusCode, v, err)
		}
	}, "-json")

	if s.APIVersion != server.APIVersion || s.Version != Version || !regexp.MustCompile(`^http://127\.0\.0\.1:\d+$`).MatchString(s.URL) || len(s.Token) != 64 {
		t.Errorf("session = %+v", s)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Errorf("stdout has more than the session line:\n%s", stdout)
	}
	if strings.Contains(stderr, s.Token) || !strings.Contains(stderr, "deplens is serving") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

// The VS Code extension 0.0.1 reads this line.
func TestUIAnnouncement(t *testing.T) {
	open := regexp.MustCompile(`^open: http://127\.0\.0\.1:\d{1,5}/#token=[0-9a-f]{64}$`)
	stdout, _ := serveUI(t, open, func(string) {})
	if strings.Contains(stdout, `"token"`) {
		t.Errorf("JSON printed without -json:\n%s", stdout)
	}
}
