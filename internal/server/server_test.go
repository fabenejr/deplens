package server

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fabenejr/deplens/internal/ecosystem/node"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/refs/noderefs"
	"github.com/fabenejr/deplens/internal/scanner/javascript"
)

const fixture = "../lockfile/pnpm/testdata/workspace"

func newTestServer(t *testing.T) *Server {
	t.Helper()
	g, err := pnpm.Adapter{}.Load(fixture)
	if err != nil {
		t.Fatal(err)
	}
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("<html>ui</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	files, err := javascript.ScanDir(fixture, javascript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(node.Ecosystem{}, g, noderefs.Build(g, fixture, files), "/repo", assets)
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
	if !ov.CodeScanned || c.SourceFiles != 5 || c.Undeclared != 2 {
		t.Errorf("code: scanned=%v files=%d undeclared=%d", ov.CodeScanned, c.SourceFiles, c.Undeclared)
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
	und, _ := get[[]UndeclaredItem](t, s, "/api/undeclared")
	if len(und) != 2 || und[0] != (UndeclaredItem{Workspace: "@fixture/web", Package: "clsx", Installed: true, Files: 1, File: "apps/web/src/page.tsx", Line: 7}) {
		t.Errorf("undeclared = %+v", und)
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

	if d.Usage == nil || d.Usage.Files != 2 || len(d.Usage.References) != 3 || d.Usage.References[0].Workspace != "@fixture/web" || d.Usage.References[0].Version != "19.1.0" {
		t.Errorf("usage = %+v", d.Usage)
	}

	zod, _ := get[PackageDetail](t, s, "/api/package?name=zod&version=3.24.1")
	if zod.Usage == nil || len(zod.Usage.References) != 1 || zod.Usage.References[0].File != "apps/api/src/server.js" || zod.Usage.References[0].Kind != "cjs" {
		t.Errorf("zod@3.24.1 usage = %+v", zod.Usage)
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

func TestInstalledPackages(t *testing.T) {
	s := newTestServer(t)
	ov, _ := get[Overview](t, s, "/api/overview")
	all, _ := get[[]InstalledPackage](t, s, "/api/packages")
	if len(all) != ov.Counts.Packages {
		t.Fatalf("packages = %d, overview counts %d", len(all), ov.Counts.Packages)
	}
	by := map[string]InstalledPackage{}
	for _, p := range all {
		by[p.Name+"@"+p.Version] = p
		if len(p.Workspaces) == 0 {
			t.Errorf("%s@%s: no workspace installs it", p.Name, p.Version)
		}
	}
	hooks := by["@testing-library/react-hooks@8.0.1"]
	if !hooks.Direct || !slices.Contains(hooks.Problems, "peer") {
		t.Errorf("react-hooks = %+v", hooks)
	}
	transitive := 0
	for _, p := range all {
		if !p.Direct {
			transitive++
		}
	}
	if transitive == 0 || transitive == len(all) {
		t.Errorf("transitive = %d of %d", transitive, len(all))
	}
}

func TestEmbeddingAllowsOnlyTheEditor(t *testing.T) {
	s := newTestServer(t)
	if csp := do(t, s, "GET", "/", "127.0.0.1:4000", "").Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none';") {
		t.Fatalf("framing must be refused by default: %q", csp)
	}

	s = newTestServer(t)
	s.AllowEmbedding()
	for _, target := range []string{"/", "/api/overview"} {
		csp := do(t, s, "GET", target, "127.0.0.1:4000", "Bearer "+s.Token()).Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors vscode-webview: vscode-file:;") {
			t.Errorf("%s: CSP = %q, want only the editor as frame ancestor", target, csp)
		}
		if strings.Contains(csp, "frame-ancestors *") || strings.Contains(csp, "http:") || strings.Contains(csp, "https:") {
			t.Errorf("%s: CSP lets web pages frame the UI: %q", target, csp)
		}
	}
}
