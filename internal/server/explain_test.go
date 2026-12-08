package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/ai"
	"github.com/fabenejr/deplens/internal/apidiff"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/registry"
)

// fakeRegistry serves lib@1.0.0 and lib@2.0.0, where 2.0.0 drops `old`.
func fakeRegistry(t *testing.T) *registry.Client {
	t.Helper()
	pack := func(files map[string]string) []byte {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		tw := tar.NewWriter(zw)
		for name, body := range files {
			_ = tw.WriteHeader(&tar.Header{Name: "package/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
			_, _ = tw.Write([]byte(body))
		}
		_ = tw.Close()
		_ = zw.Close()
		return buf.Bytes()
	}
	tars := map[string][]byte{
		"1.0.0": pack(map[string]string{"package.json": `{"types":"index.d.ts"}`, "index.d.ts": "export declare function old(): void;\nexport declare function keep(): void;"}),
		"2.0.0": pack(map[string]string{"package.json": `{"types":"index.d.ts"}`, "index.d.ts": "export declare function keep(): void;", "CHANGELOG.md": "## 2.0.0\n- Removed old.\n"}),
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if v, ok := strings.CutPrefix(p, "t/"); ok {
			_, _ = w.Write(tars[v])
			return
		}
		name, v, _ := strings.Cut(p, "/")
		b, ok := tars[v]
		if name != "lib" || !ok {
			http.NotFound(w, r)
			return
		}
		sum := sha512.Sum512(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "lib", "version": v,
			"dist": map[string]string{"tarball": srv.URL + "/t/" + v, "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}})
	}))
	t.Cleanup(srv.Close)
	return registry.New(srv.URL, nil)
}

type stubProvider struct{ calls int }

func (*stubProvider) Name() string  { return "stub" }
func (*stubProvider) Model() string { return "m" }
func (p *stubProvider) Generate(context.Context, ai.Request) (string, error) {
	p.calls++
	return `{"summary":"old is gone","items":[{"claim":"old was removed","severity":"breaking","citations":["D1","E1"]}]}`, nil
}

// explainServer has one stored plan that moves lib from 1.0.0 to 2.0.0.
func explainServer(t *testing.T, provider ai.Provider) (*Server, string) {
	t.Helper()
	s, _ := planServer(t, fixture)
	s.plans.cfg.Explain = &ExplainConfig{
		Sources: explain.Sources{Registry: fakeRegistry(t), Cache: cache.New(t.TempDir()), API: apidiff.Extract},
	}
	s.SetProvider(provider)
	p := &planner.Plan{
		ID: "plan1", Op: planner.Op{Kind: planner.OpUpdate, Package: "lib"},
		Versions: []planner.VersionChange{
			{Name: "lib", Before: []string{"1.0.0"}, After: []string{"2.0.0"}},
			{Name: "added", Before: []string{}, After: []string{"1.0.0"}},
		},
		CodeScanned: true,
		Code:        []planner.CodeImpact{{Package: "lib", Workspace: "web", Symbols: []refs.SymbolUse{{Name: "old", Files: 1}}}},
	}
	s.plans.put(&planEntry{plan: p, view: planView(p, s.cur().graph)})
	return s, p.ID
}

func TestExplainPlan(t *testing.T) {
	prov := &stubProvider{}
	s, id := explainServer(t, prov)
	if got := s.plans.get(id).view.Explainable; len(got) != 1 || got[0] != (ExplainTarget{Package: "lib", From: "1.0.0", To: "2.0.0"}) {
		t.Fatalf("explainable = %+v", got)
	}

	rec := post(t, s, "/api/plans/"+id+"/explain", `{"package":"lib"}`, nil)
	if rec.Code != 200 {
		t.Fatalf("explain: %d %s", rec.Code, rec.Body)
	}
	var x Explanation
	if err := json.Unmarshal(rec.Body.Bytes(), &x); err != nil {
		t.Fatal(err)
	}
	if len(x.Evidence.API.Changes) != 1 || x.Evidence.API.Changes[0].Symbol != "old" || len(x.Evidence.Excerpts) != 1 {
		t.Fatalf("evidence = %+v", x.Evidence)
	}
	if x.Provider == nil || x.Report != nil || prov.calls != 0 || !strings.Contains(x.Payload.Prompt, "[D1] removed function old") {
		t.Fatalf("nothing is sent before the user asks: %+v, calls %d", x, prov.calls)
	}

	// The AI call must name the payload that was shown.
	if rec := post(t, s, "/api/plans/"+id+"/explain/ai", `{"package":"lib","payloadHash":"other","provider":"stub","model":"m"}`, nil); rec.Code != 409 || prov.calls != 0 {
		t.Fatalf("stale hash: %d calls %d", rec.Code, prov.calls)
	}
	rec = post(t, s, "/api/plans/"+id+"/explain/ai", `{"package":"lib","payloadHash":"`+x.Payload.Hash+`","provider":"stub","model":"m"}`, nil)
	if rec.Code != 200 || prov.calls != 1 {
		t.Fatalf("ai: %d %s", rec.Code, rec.Body)
	}
	var r AIReport
	_ = json.Unmarshal(rec.Body.Bytes(), &r)
	if len(r.Items) != 1 || r.Items[0].Guess || strings.Join(r.Items[0].Citations, ",") != "D1,E1" {
		t.Errorf("report = %+v", r)
	}

	// Looking it up again shows the cached summary, without a call.
	rec = post(t, s, "/api/plans/"+id+"/explain", `{"package":"lib"}`, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &x)
	if x.Report == nil || !x.Report.Cached || prov.calls != 1 {
		t.Errorf("cached report: %+v calls %d", x.Report, prov.calls)
	}
}

func TestExplainErrors(t *testing.T) {
	s, id := explainServer(t, nil)
	for _, tc := range []struct {
		path, body string
		headers    map[string]string
		want       int
	}{
		{"/api/plans/" + id + "/explain", `{"package":"added"}`, nil, 400},
		{"/api/plans/" + id + "/explain", `{"package":"zod"}`, nil, 400},
		{"/api/plans/" + id + "/explain", `{"package":"lib","x":1}`, nil, 400},
		{"/api/plans/nope/explain", `{"package":"lib"}`, nil, 404},
		{"/api/plans/" + id + "/explain", `{"package":"lib"}`, map[string]string{"Origin": "http://evil.example"}, 403},
		{"/api/plans/" + id + "/explain/ai", `{"package":"lib","payloadHash":"x"}`, nil, 503},
	} {
		if rec := post(t, s, tc.path, tc.body, tc.headers); rec.Code != tc.want {
			t.Errorf("%s %s: %d, want %d: %s", tc.path, tc.body, rec.Code, tc.want, rec.Body)
		}
	}
	s.plans.cfg.Explain = nil
	if rec := post(t, s, "/api/plans/"+id+"/explain", `{"package":"lib"}`, nil); rec.Code != 503 {
		t.Errorf("turned off: %d", rec.Code)
	}
}
