package explain

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/ai"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/changelog"
	"github.com/fabenejr/deplens/internal/registry"
)

func tgz(t *testing.T, files map[string]string) []byte {
	t.Helper()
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

// fakeSources serves lib@1.0.0 and lib@2.0.0 (latest); 2.0.0 ships a
// changelog and removes `old`.
func fakeSources(t *testing.T) Sources {
	t.Helper()
	tars := map[string][]byte{
		"1.0.0": tgz(t, map[string]string{
			"package.json": `{"name":"lib","types":"index.d.ts"}`,
			"index.d.ts":   "export declare function old(): void;\nexport declare function keep(a: string): void;\nexport declare function other(): void;",
		}),
		"2.0.0": tgz(t, map[string]string{
			"package.json": `{"name":"lib","types":"index.d.ts"}`,
			"index.d.ts":   "export declare function keep(a: string, b?: number): void;\nexport declare function other(): number;",
			"CHANGELOG.md": "# 2.0.0\n- Removed `old`.\n# 1.5.0\n- Added b to keep.\n# 1.0.0\n- First.\n",
		}),
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasSuffix(p, ".tgz") {
			_, _ = w.Write(tars[strings.TrimSuffix(strings.TrimPrefix(p, "t/"), ".tgz")])
			return
		}
		name, version, _ := strings.Cut(p, "/")
		if version == "latest" {
			version = "2.0.0"
		}
		b, ok := tars[version]
		if name != "lib" || !ok {
			http.NotFound(w, r)
			return
		}
		sum := sha512.Sum512(b)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name": "lib", "version": version, "repository": "https://gitlab.com/o/r",
			"dist": map[string]string{"tarball": srv.URL + "/t/" + version + ".tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])},
		})
	}))
	t.Cleanup(srv.Close)
	c := cache.New(t.TempDir())
	return Sources{Registry: registry.New(srv.URL, c), Changelog: changelog.NewFetcher("", c), Cache: c}
}

func TestGatherAndPayload(t *testing.T) {
	src := fakeSources(t)
	ctx := context.Background()
	e, err := Gather(ctx, src, Request{Package: "lib", From: "1.0.0", To: "latest", Used: []string{"old", "keep"}})
	if err != nil {
		t.Fatal(err)
	}
	if e.To != "2.0.0" || !e.Scanned {
		t.Fatalf("evidence: %+v", e)
	}
	if len(e.API.Changes) != 2 || e.API.Changes[0].ID != "D1" || e.API.Changes[0].Symbol != "old" || e.API.Changes[0].Change != "removed" {
		t.Fatalf("api: %+v", e.API)
	}
	if e.API.Changed != 2 { // keep and other; other is not used
		t.Errorf("whole-API totals: %+v", e.API)
	}
	if len(e.Excerpts) != 2 || e.Excerpts[0].ID != "E1" || e.Excerpts[0].Version != "2.0.0" {
		t.Fatalf("excerpts: %+v", e.Excerpts)
	}

	p := BuildPayload(e)
	for _, want := range []string{"Package: lib", "Upgrade: 1.0.0 -> 2.0.0", "imports from it: keep, old", "[D1] removed function old", "[E1] version 2.0.0, from lib@2.0.0/CHANGELOG.md", "Removed `old`"} {
		if !strings.Contains(p.Prompt, want) {
			t.Errorf("payload lacks %q:\n%s", want, p.Prompt)
		}
	}
	if strings.Contains(p.Prompt, "function other") {
		t.Error("unused symbols must not be sent")
	}
	if len(p.Hash) != 64 || BuildPayload(e).Hash != p.Hash {
		t.Error("the hash must be stable")
	}

	if _, err := Gather(ctx, src, Request{Package: "lib", From: "2.0.0", To: "2.0.0"}); !errors.Is(err, ErrSameVersion) {
		t.Errorf("same version: %v", err)
	}
	if _, err := Gather(ctx, src, Request{Package: "../x", To: "1.0.0"}); !errors.Is(err, registry.ErrInvalid) {
		t.Errorf("invalid name: %v", err)
	}
	fresh, err := Gather(ctx, src, Request{Package: "lib", To: "2.0.0"})
	if err != nil || fresh.API.Unsupported == "" || fresh.Scanned || len(fresh.Notes) == 0 {
		t.Errorf("new package: %+v %v", fresh, err)
	}
}

type fakeProvider struct {
	answer string
	calls  int
	got    ai.Request
}

func (f *fakeProvider) Name() string  { return "fake" }
func (f *fakeProvider) Model() string { return "m" }
func (f *fakeProvider) Generate(_ context.Context, r ai.Request) (string, error) {
	f.calls++
	f.got = r
	return f.answer, nil
}

func TestRunChecksCitations(t *testing.T) {
	src := fakeSources(t)
	e, err := Gather(context.Background(), src, Request{Package: "lib", From: "1.0.0", To: "2.0.0", Used: []string{"old"}})
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeProvider{answer: "```json\n" + `{"summary":"Needs a change.","items":[
		{"claim":"old was removed","severity":"breaking","symbols":["old"],"citations":["D1","[E1]","E1","E99"]},
		{"claim":"probably faster","severity":"wild","citations":[]},
		{"claim":"  ","severity":"info","citations":["E1"]}
	]}` + "\n```"}
	r, err := Run(context.Background(), p, e, src.Cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Items) != 2 || r.Provider != "fake" || r.PayloadHash != BuildPayload(e).Hash {
		t.Fatalf("report: %+v", r)
	}
	if c := r.Items[0]; strings.Join(c.Citations, ",") != "D1,E1" || c.Guess {
		t.Errorf("citations: %+v", c)
	}
	if g := r.Items[1]; !g.Guess || g.Severity != SeverityInfo {
		t.Errorf("guess: %+v", g)
	}
	if p.got.System == "" || p.got.Schema == nil || p.got.Prompt != BuildPayload(e).Prompt {
		t.Error("the provider must receive exactly the payload")
	}

	// The second time comes from the cache.
	r2, err := Run(context.Background(), p, e, src.Cache)
	if err != nil || !r2.Cached || p.calls != 1 {
		t.Errorf("cache: %+v calls=%d err=%v", r2, p.calls, err)
	}

	p.answer = "not json"
	e.Used = []string{"keep"} // a different payload: no cache hit
	if _, err := Run(context.Background(), p, e, src.Cache); !errors.Is(err, ErrBadAnswer) {
		t.Errorf("bad answer: %v", err)
	}
}

func TestExact(t *testing.T) {
	for in, want := range map[string]string{"1.2.3": "1.2.3", "1.2.3(react@18.0.0)": "1.2.3", "1.2.3_peer": "1.2.3", "2.0.0-rc.1": "2.0.0-rc.1", "link:../x": ""} {
		if got := Exact(in); got != want {
			t.Errorf("Exact(%q) = %q", in, got)
		}
	}
}
