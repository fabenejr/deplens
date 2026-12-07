package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	g, err := pnpm.Adapter{}.Load("../lockfile/pnpm/testdata/workspace")
	if err != nil {
		t.Fatal(err)
	}
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("<html>ui</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	s, err := New(g, "/repo", assets)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func do(t *testing.T, s *Server, method, target, host, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	req.Host = host
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestSecurity(t *testing.T) {
	s := newTestServer(t)
	bearer := "Bearer " + s.Token()
	tests := []struct {
		name, method, target, host, auth string
		want                             int
	}{
		{"api with token", "GET", "/api/overview", "127.0.0.1:4000", bearer, 200},
		{"api via localhost", "GET", "/api/overview", "localhost:4000", bearer, 200},
		{"api via ipv6 loopback", "GET", "/api/overview", "[::1]:4000", bearer, 200},
		{"api without token", "GET", "/api/overview", "127.0.0.1:4000", "", 401},
		{"api with wrong token", "GET", "/api/overview", "127.0.0.1:4000", "Bearer nope", 401},
		{"dns rebinding host", "GET", "/api/overview", "evil.example.com:4000", bearer, 403},
		{"dns rebinding on static", "GET", "/", "evil.example.com", "", 403},
		{"non-loopback ip", "GET", "/", "192.168.0.10:4000", "", 403},
		{"api is read-only", "POST", "/api/overview", "127.0.0.1:4000", bearer, 405},
		{"unknown api", "GET", "/api/nope", "127.0.0.1:4000", bearer, 404},
		{"static index without token", "GET", "/", "127.0.0.1:4000", "", 200},
		{"static asset", "GET", "/assets/app.js", "127.0.0.1:4000", "", 200},
		{"spa fallback", "GET", "/package/react", "127.0.0.1:4000", "", 200},
		{"static is read-only", "POST", "/", "127.0.0.1:4000", "", 405},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, s, tt.method, tt.target, tt.host, tt.auth)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
			if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
				t.Errorf("missing CSP header: %q", csp)
			}
		})
	}
	if s.Token() == "" || len(s.Token()) != 64 {
		t.Errorf("token = %q", s.Token())
	}
	other := newTestServer(t)
	if other.Token() == s.Token() {
		t.Error("tokens must be random per server")
	}
}

func get[T any](t *testing.T, s *Server, target string) (T, int) {
	t.Helper()
	rec := do(t, s, "GET", target, "127.0.0.1:1", "Bearer "+s.Token())
	var v T
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: invalid JSON: %v", target, err)
		}
	}
	return v, rec.Code
}

func TestOverview(t *testing.T) {
	ov, _ := get[Overview](t, newTestServer(t), "/api/overview")
	if ov.Manager != "pnpm" || ov.Root != "/repo" || len(ov.Workspaces) != 4 {
		t.Fatalf("overview = %+v", ov)
	}
	c := ov.Counts
	if c.Workspaces != 4 || c.Drift != 1 || c.Duplicates != 3 || c.Peers != 2 || c.Deprecated < 1 || c.Packages == 0 || c.Instances < c.Packages {
		t.Errorf("counts = %+v", c)
	}
}

func TestProblemLists(t *testing.T) {
	s := newTestServer(t)
	drift, _ := get[[]DriftItem](t, s, "/api/drift")
	if len(drift) != 1 || drift[0].Name != "zod" {
		t.Errorf("drift = %+v", drift)
	}
	peers, _ := get[[]PeerIssue](t, s, "/api/peers")
	if len(peers) != 2 || peers[0].Name != "@testing-library/react-hooks" {
		t.Errorf("peers = %+v", peers)
	}
	dep, _ := get[[]DeprecatedItem](t, s, "/api/deprecated")
	found := false
	for _, d := range dep {
		if d.Name == "next" && len(d.Dependents) == 1 && d.Dependents[0] == "@fixture/web" {
			found = true
		}
	}
	if !found {
		t.Errorf("deprecated = %+v", dep)
	}
}

func TestSearch(t *testing.T) {
	s := newTestServer(t)
	hits, _ := get[[]SearchHit](t, s, "/api/search?q=react")
	if len(hits) == 0 || hits[0].Name != "react" || !hits[0].Direct {
		t.Fatalf("hits = %+v", hits)
	}
	scoped, _ := get[[]SearchHit](t, s, "/api/search?q=react-hooks")
	if len(scoped) != 1 || scoped[0].Name != "@testing-library/react-hooks" {
		t.Errorf("scoped prefix = %+v", scoped)
	}
	if _, code := get[[]SearchHit](t, s, "/api/search?q="+strings.Repeat("a", 300)); code != 400 {
		t.Errorf("long query code = %d", code)
	}
}

func TestPackage(t *testing.T) {
	s := newTestServer(t)
	d, code := get[PackageDetail](t, s, "/api/package?name=react")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if len(d.Instances) != 1 || len(d.Dependents) != 7 || len(d.Chains) == 0 {
		t.Errorf("detail: instances=%d dependents=%d chains=%d", len(d.Instances), len(d.Dependents), len(d.Chains))
	}
	for _, e := range append(d.Dependents, d.Dependencies...) {
		if _, ok := d.Nodes[e.From]; !ok {
			t.Errorf("node %s missing from nodes", e.From)
		}
		if _, ok := d.Nodes[e.To]; !ok {
			t.Errorf("node %s missing from nodes", e.To)
		}
	}

	hooks, _ := get[PackageDetail](t, s, "/api/package?name=@testing-library/react-hooks")
	if hooks.Peers["react"] == "" || len(hooks.OptionalPeers) != 3 || len(hooks.Dependencies) == 0 {
		t.Errorf("hooks = peers %v optional %v deps %d", hooks.Peers, hooks.OptionalPeers, len(hooks.Dependencies))
	}

	for target, want := range map[string]int{
		"/api/package":                          400,
		"/api/package?name=left-pad":            404,
		"/api/package?name=react&version=1.0.0": 404,
		"/api/package?name=zod&version=3.23.8":  200,
	} {
		if _, code := get[PackageDetail](t, s, target); code != want {
			t.Errorf("%s: code = %d, want %d", target, code, want)
		}
	}
}
