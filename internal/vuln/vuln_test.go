package vuln

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/npmsemver"
)

var compare = npmsemver.Scheme{}.Compare

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fakeOSV answers querybatch and vulns from the fixtures; it never calls
// the network.
func fakeOSV(t *testing.T, batches *atomic.Int32) *httptest.Server {
	t.Helper()
	vulns := map[string][]byte{
		"GHSA-35jh-r3h4-6jhm": fixture(t, "osv-lodash.json"),
		"PYSEC-LIKE-1":        fixture(t, "osv-minimist.json"),
		"GHSA-old":            fixture(t, "osv-withdrawn.json"),
	}
	byPkg := map[string][]osvRef{
		"lodash@4.17.20": {{ID: "GHSA-35jh-r3h4-6jhm", Modified: "2024-01-02T00:00:00Z"}, {ID: "GHSA-old", Modified: "2023-01-01T00:00:00Z"}},
		"minimist@1.2.5": {{ID: "PYSEC-LIKE-1", Modified: "2024-03-01T00:00:00Z"}},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/querybatch":
			batches.Add(1)
			var body struct {
				Queries []osvQuery `json:"queries"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "bad", http.StatusBadRequest)
				return
			}
			var res osvBatchResponse
			for _, q := range body.Queries {
				if q.Package.Ecosystem != "npm" {
					t.Errorf("ecosystem %q", q.Package.Ecosystem)
				}
				refs := byPkg[q.Package.Name+"@"+q.Version]
				res.Results = append(res.Results, struct {
					Vulns         []osvRef `json:"vulns"`
					NextPageToken string   `json:"next_page_token"`
				}{Vulns: refs})
			}
			_ = json.NewEncoder(w).Encode(res)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/vulns/"):
			// Answer only with a fixture, never with the request's text.
			for id, b := range vulns {
				if r.URL.Path == "/v1/vulns/"+id {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(b)
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
}

func request() Request {
	return Request{Ecosystem: "node", Compare: compare, Packages: []Package{
		{Name: "lodash", Version: "4.17.20"},
		{Name: "lodash", Version: "4.17.20"},
		{Name: "minimist", Version: "1.2.5"},
		{Name: "react", Version: "18.2.0"},
	}}
}

func TestOSVCheck(t *testing.T) {
	var batches atomic.Int32
	srv := fakeOSV(t, &batches)
	defer srv.Close()
	o := &OSV{BaseURL: srv.URL, Client: srv.Client(), Cache: cache.New(t.TempDir())}

	rep, err := o.Check(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != StatusOK || rep.Checked != 3 || rep.Unchecked != 0 || len(rep.Findings) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	lodash := rep.Findings[0]
	if lodash.Package.Name != "lodash" || len(lodash.Advisories) != 1 {
		t.Fatalf("withdrawn advisory kept or lodash missing: %+v", lodash)
	}
	a := lodash.Advisories[0]
	if a.Severity != High || a.Fixed != "4.17.21" || a.Summary != "Command Injection in lodash" ||
		len(a.Aliases) != 1 || a.Aliases[0] != "CVE-2021-23337" || a.URL != "https://osv.dev/vulnerability/GHSA-35jh-r3h4-6jhm" {
		t.Fatalf("lodash advisory = %+v", a)
	}
	m := rep.Findings[1].Advisories[0]
	// No severity word: read from the CVSS vector (9.8). No summary: the
	// first line of the details.
	if m.Severity != Critical || m.Fixed != "1.2.6" || m.Summary != "Prototype pollution in minimist." || len(m.Aliases) != 1 {
		t.Fatalf("minimist advisory = %+v", m)
	}
	if aff, known := m.Affects("1.2.6", compare); aff || !known {
		t.Fatal("1.2.6 is fixed")
	}
	if aff, _ := m.Affects("0.2.3", compare); !aff {
		t.Fatal("0.2.3 is affected")
	}

	// A second check reads the cache only.
	if _, err := o.Check(context.Background(), request()); err != nil || batches.Load() != 1 {
		t.Fatalf("batches = %d, err = %v", batches.Load(), err)
	}
}

func TestOSVOffline(t *testing.T) {
	var batches atomic.Int32
	srv := fakeOSV(t, &batches)
	dir := t.TempDir()
	o := &OSV{BaseURL: srv.URL, Client: srv.Client(), Cache: cache.New(dir)}
	req := request()
	req.Packages = req.Packages[:1]
	if _, err := o.Check(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	srv.Close()

	// The cached package stays checked; a new one is not.
	o2 := &OSV{BaseURL: srv.URL, Client: srv.Client(), Cache: cache.New(dir)}
	rep, err := o2.Check(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != StatusPartial || rep.Checked != 1 || rep.Unchecked != 2 || rep.Error == "" || len(rep.Findings) != 1 {
		t.Fatalf("report = %+v", rep)
	}

	// With no cache at all nothing is checked.
	o3 := &OSV{BaseURL: srv.URL, Client: srv.Client()}
	rep, err = o3.Check(context.Background(), request())
	if err != nil || rep.Status != StatusOffline || rep.Checked != 0 {
		t.Fatalf("report = %+v, err = %v", rep, err)
	}
}

func TestOSVOnlySendsNamesAndVersions(t *testing.T) {
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = make([]byte, r.ContentLength)
		_, _ = r.Body.Read(got)
		_, _ = w.Write([]byte(`{"results":[{}]}`))
	}))
	defer srv.Close()
	o := &OSV{BaseURL: srv.URL, Client: srv.Client()}
	_, err := o.Check(context.Background(), Request{Ecosystem: "python", Compare: compare, Root: "/secret/path", Packages: []Package{{Name: "requests", Version: "2.0.0"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"queries":[{"package":{"name":"requests","ecosystem":"PyPI"},"version":"2.0.0"}]}`
	if string(got) != want {
		t.Fatalf("body = %s", got)
	}
}

func TestOSVUnsupportedEcosystem(t *testing.T) {
	if _, err := (&OSV{}).Check(context.Background(), Request{Ecosystem: "go"}); err == nil {
		t.Fatal("expected an error")
	}
	if Supports("go") || !Supports("rust") {
		t.Fatal("Supports")
	}
}

func TestEventsToRanges(t *testing.T) {
	var v osvVuln
	_ = json.Unmarshal([]byte(`{"affected":[{"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"1.0"},{"last_affected":"1.4"},{"introduced":"2.0"}]}]}]}`), &v)
	r := eventsToRanges(v.Affected[0].Ranges[0].Events)
	if len(r) != 2 || r[0].LastAffected != "1.4" || r[1].Introduced != "2.0" || r[1].Fixed != "" {
		t.Fatalf("ranges = %+v", r)
	}
	a := Advisory{Ranges: r}
	for v, want := range map[string]bool{"0.9.0": false, "1.4.0": true, "1.5.0": false, "3.0.0": true} {
		if got, _ := a.Affects(v, compare); got != want {
			t.Errorf("Affects(%s) = %v", v, got)
		}
	}
}

func TestCVSS3Score(t *testing.T) {
	for vector, want := range map[string]float64{
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H": 9.8,
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N": 6.1,
		"CVSS:3.0/AV:L/AC:H/PR:H/UI:R/S:U/C:L/I:N/A:N": 1.8,
		"CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:C/C:H/I:H/A:H": 9.9,
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:N": 0,
	} {
		if got, ok := CVSS3Score(vector); !ok || got != want {
			t.Errorf("%s = %v, %v; want %v", vector, got, ok, want)
		}
	}
	for _, bad := range []string{"", "CVSS:4.0/AV:N", "CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"} {
		if _, ok := CVSS3Score(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestSnykCheck(t *testing.T) {
	var gotArgs []string
	s := &Snyk{Path: "snyk", Run: func(_ context.Context, dir, _ string, args ...string) ([]byte, int, error) {
		if dir != "/repo" {
			t.Errorf("dir = %q", dir)
		}
		gotArgs = args
		return fixture(t, "snyk-all-projects.json"), 1, nil
	}}
	req := request()
	req.Root = "/repo"
	rep, err := s.Check(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotArgs, " ") != "test --json --all-projects --dev" {
		t.Fatalf("args = %v", gotArgs)
	}
	if rep.Source != "snyk" || rep.Status != StatusOK || rep.Checked != 3 || len(rep.Findings) != 1 {
		t.Fatalf("report = %+v", rep)
	}
	a := rep.Findings[0].Advisories
	if len(a) != 1 || a[0].ID != "SNYK-JS-LODASH-1040724" || a[0].Fixed != "4.17.21" || a[0].Severity != High ||
		strings.Join(a[0].Aliases, ",") != "CVE-2021-23337,GHSA-35jh-r3h4-6jhm" || a[0].URL != "https://security.snyk.io/vuln/SNYK-JS-LODASH-1040724" {
		t.Fatalf("advisories = %+v", a)
	}
}

func TestSnykFailure(t *testing.T) {
	for name, run := range map[string]Runner{
		"error json": func(context.Context, string, string, ...string) ([]byte, int, error) {
			return []byte(`{"ok":false,"error":"Authentication failed. Please check the API token","path":"x"}`), 2, nil
		},
		"no output": func(context.Context, string, string, ...string) ([]byte, int, error) {
			return nil, 3, nil
		},
		"cannot run": func(context.Context, string, string, ...string) ([]byte, int, error) {
			return nil, -1, errors.New("not found")
		},
	} {
		_, err := (&Snyk{Path: "snyk", Run: run}).Check(context.Background(), request())
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
		if name == "error json" && !strings.Contains(err.Error(), "Authentication failed") {
			t.Errorf("error = %v", err)
		}
	}
}

func TestSnykAvailable(t *testing.T) {
	t.Setenv("SNYK_TOKEN", "")
	ok := &Snyk{Path: "snyk", Run: func(_ context.Context, _, _ string, args ...string) ([]byte, int, error) {
		if args[0] != "whoami" {
			t.Errorf("args = %v", args)
		}
		return []byte("me"), 0, nil
	}}
	if !ok.Available(context.Background()) {
		t.Fatal("signed in")
	}
	no := &Snyk{Path: "snyk", Run: func(context.Context, string, string, ...string) ([]byte, int, error) { return nil, 2, nil }}
	if no.Available(context.Background()) {
		t.Fatal("not signed in")
	}
}

func TestParseSource(t *testing.T) {
	for in, want := range map[string]string{"": "osv", "OSV": "osv", "snyk": "snyk", "off": "off", "auto": "auto"} {
		if got, err := ParseSource(in); err != nil || got != want {
			t.Errorf("ParseSource(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseSource("nvd"); err == nil {
		t.Fatal("nvd accepted")
	}
}

func TestShorten(t *testing.T) {
	if got := shorten("ação", 2); got != "a…" {
		t.Fatalf("shorten = %q", got)
	}
}

func TestMergeAliases(t *testing.T) {
	got := mergeAliases([]Advisory{
		{ID: "GHSA-a", Aliases: []string{"CVE-1", "GHSA-b"}, Severity: Medium, Fixed: "0.1.10"},
		{ID: "GHSA-b", Aliases: []string{"CVE-1", "GHSA-a"}, Severity: High, Fixed: "0.1.12"},
		{ID: "GHSA-c", Severity: Low},
	}, compare)
	if len(got) != 2 || got[0].Severity != High || got[0].Fixed != "0.1.12" || strings.Join(got[0].Aliases, ",") != "CVE-1,GHSA-b" {
		t.Fatalf("merged = %+v", got)
	}
}

func TestSnykDoesNotCallUntestedPackagesClean(t *testing.T) {
	answer := func(out string) *Snyk {
		return &Snyk{Path: "snyk", Run: func(context.Context, string, string, ...string) ([]byte, int, error) {
			return []byte(out), 0, nil
		}}
	}
	nested := `[{"ok":true,"packageManager":"npm","displayTargetFile":"tools/package-lock.json","vulnerabilities":[]}]`
	rep, err := answer(nested).Check(context.Background(), request())
	if err != nil || rep.Status != StatusPartial || rep.Checked != 0 || rep.Unchecked != 3 {
		t.Fatalf("nested only: %+v, %v", rep, err)
	}
	failed := `[{"ok":true,"packageManager":"npm","displayTargetFile":"package-lock.json"},{"ok":false,"error":"boom"}]`
	if rep, err := answer(failed).Check(context.Background(), request()); err != nil || rep.Status != StatusPartial {
		t.Fatalf("failed sub-project: %+v, %v", rep, err)
	}
	other := `{"ok":true,"packageManager":"pip","displayTargetFile":"requirements.txt"}`
	if _, err := answer(other).Check(context.Background(), request()); err == nil {
		t.Fatal("another ecosystem counted")
	}
	req := request()
	req.Ecosystem = "rust"
	if _, err := answer(nested).Check(context.Background(), req); err == nil {
		t.Fatal("Cargo accepted")
	}
}

func TestFixedAtAndCommonFix(t *testing.T) {
	snyk := Advisory{Fixed: "1.2.6", FixedIn: []string{"1.2.6", "2.0.4"}}
	for v, want := range map[string][2]bool{"1.2.0": {false, true}, "2.0.1": {false, false}, "2.0.4": {true, true}, "3.0.0": {true, true}} {
		if fixed, known := snyk.FixedAt(v, compare); fixed != want[0] || known != want[1] {
			t.Errorf("FixedAt(%s) = %v, %v", v, fixed, known)
		}
	}
	a := Advisory{Fixed: "2.0.0", Ranges: []Range{{Introduced: "0", Fixed: "2.0.0"}}}
	b := Advisory{Fixed: "1.5.0", Ranges: []Range{{Introduced: "0", Fixed: "1.5.0"}, {Introduced: "2.0.0", Fixed: "2.3.0"}}}
	if got := CommonFix([]Advisory{a, b}, "1.0.0", compare); got != "2.3.0" {
		t.Fatalf("CommonFix = %q", got)
	}
}

func TestOSVStaleCacheIsReported(t *testing.T) {
	var batches atomic.Int32
	srv := fakeOSV(t, &batches)
	defer srv.Close()
	dir := t.TempDir()
	o := &OSV{BaseURL: srv.URL, Client: srv.Client(), Cache: cache.New(dir)}
	if _, err := o.Check(context.Background(), request()); err != nil {
		t.Fatal(err)
	}
	expire(t, filepath.Join(dir, "vuln-osv-query"))
	o.BaseURL = "http://127.0.0.1:0"
	rep, err := o.Check(context.Background(), request())
	if err != nil || rep.Status != StatusPartial || rep.Stale != 3 || rep.Unchecked != 0 || !strings.Contains(rep.Error, "2020-01-02") {
		t.Fatalf("report = %+v, %v", rep, err)
	}
}

// expire dates every cache entry in dir back to 2020.
func expire(t *testing.T, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no cache entries: %v", err)
	}
	for _, f := range files {
		var e map[string]any
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &e) != nil {
			t.Fatal("bad entry")
		}
		e["stored"] = "2020-01-02T00:00:00Z"
		b, _ = json.Marshal(e)
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
