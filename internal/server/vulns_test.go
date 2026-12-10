package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fabenejr/deplens/internal/vuln"
)

// fakeVulns reports advisories for every installed version of one package.
type fakeVulns struct {
	name  string
	calls atomic.Int32
	err   error
	block chan struct{}
	got   vuln.Request
}

func (f *fakeVulns) Name() string { return "osv" }

func (f *fakeVulns) Check(_ context.Context, req vuln.Request) (*vuln.Report, error) {
	f.calls.Add(1)
	f.got = req
	if f.block != nil {
		<-f.block
	}
	if f.err != nil {
		return nil, f.err
	}
	rep := &vuln.Report{Source: "osv", Status: vuln.StatusOK, Checked: len(req.Packages), Findings: []vuln.Finding{}}
	for _, p := range req.Packages {
		if p.Name != f.name {
			continue
		}
		rep.Findings = append(rep.Findings, vuln.Finding{Package: p, Advisories: []vuln.Advisory{
			{ID: "GHSA-1", Aliases: []string{"CVE-1"}, Severity: vuln.High, Summary: "bad", Fixed: "99.0.0", URL: "https://osv.dev/vulnerability/GHSA-1"},
			{ID: "GHSA-2", Severity: vuln.Critical, Summary: "worse", Fixed: "99.1.0"},
		}})
	}
	return rep, nil
}

func getJSON[T any](t *testing.T, s *Server, path string) T {
	t.Helper()
	rec := do(t, s, "GET", path, "127.0.0.1:1", "Bearer "+s.Token())
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVulnerabilities(t *testing.T) {
	s := newTestServer(t)
	// A package some workspace declares directly.
	name := ""
	for _, p := range s.cur().idx.installed {
		if p.Direct {
			name = p.Name
			break
		}
	}
	src := &fakeVulns{name: name}
	s.EnablePlanning(PlanConfig{})
	s.EnableVulnerabilities(VulnConfig{Source: src})

	rep := getJSON[VulnerabilityReport](t, s, "/api/vulnerabilities")
	if rep.Status != "ok" || rep.Source != "osv" || len(rep.Items) == 0 {
		t.Fatalf("report = %+v", rep)
	}
	it := rep.Items[0]
	if it.Name != name || it.Severity != "critical" || it.Fixed != "99.1.0" || !it.FixesAll || !it.Direct || len(it.Workspaces) == 0 || len(it.Advisories) != 2 {
		t.Fatalf("item = %+v", it)
	}
	if it.Fix == nil || it.Fix.Kind != "update" || it.Fix.Package != name || it.Fix.Spec != "^99.1.0" {
		t.Fatalf("fix = %+v", it.Fix)
	}
	for _, p := range src.got.Packages {
		if p.Version == "" || src.got.Ecosystem != "node" {
			t.Fatalf("request = %+v", src.got)
		}
	}
	ov := getJSON[Overview](t, s, "/api/overview")
	if ov.Counts.Vulnerable != len(rep.Items) || ov.Vulnerabilities.Status != "ok" || ov.Vulnerabilities.Source != "osv" {
		t.Fatalf("overview = %+v %+v", ov.Counts, ov.Vulnerabilities)
	}
	// The check runs once per graph.
	getJSON[VulnerabilityReport](t, s, "/api/vulnerabilities")
	if src.calls.Load() != 1 {
		t.Fatalf("calls = %d", src.calls.Load())
	}
	if got := s.vulnsOf(name, it.Version); len(got) != 2 {
		t.Fatalf("vulnsOf = %+v", got)
	}
}

func TestVulnerabilitiesStates(t *testing.T) {
	s := newTestServer(t)
	if rep := getJSON[VulnerabilityReport](t, s, "/api/vulnerabilities"); rep.Status != "off" || rep.Items == nil {
		t.Fatalf("off = %+v", rep)
	}
	if ov := getJSON[Overview](t, s, "/api/overview"); ov.Counts.Vulnerable != -1 || ov.Vulnerabilities.Source != "off" {
		t.Fatalf("overview off = %+v", ov.Vulnerabilities)
	}

	src := &fakeVulns{block: make(chan struct{})}
	s.EnableVulnerabilities(VulnConfig{Source: src})
	if rep := getJSON[VulnerabilityReport](t, s, "/api/vulnerabilities?wait=0"); rep.Status != "checking" {
		t.Fatalf("checking = %+v", rep)
	}
	if ov := getJSON[Overview](t, s, "/api/overview"); ov.Counts.Vulnerable != -1 || ov.Vulnerabilities.Status != "checking" {
		t.Fatalf("overview checking = %+v", ov.Vulnerabilities)
	}
	close(src.block)
	if rep := getJSON[VulnerabilityReport](t, s, "/api/vulnerabilities"); rep.Status != "ok" || len(rep.Items) != 0 {
		t.Fatalf("done = %+v", rep)
	}

	failing := newTestServer(t)
	failing.EnableVulnerabilities(VulnConfig{Source: &fakeVulns{err: errors.New("Snyk: not signed in")}, Timeout: time.Second})
	rep := getJSON[VulnerabilityReport](t, failing, "/api/vulnerabilities")
	if rep.Status != "error" || rep.Error != "Snyk: not signed in" || rep.Unchecked == 0 {
		t.Fatalf("error = %+v", rep)
	}
}

func TestFixSpec(t *testing.T) {
	for eco, want := range map[string]string{"node": "^1.2.3", "python": ">=1.2.3", "rust": "1.2.3"} {
		if got := fixSpec(eco, "1.2.3"); got != want {
			t.Errorf("%s: %q", eco, got)
		}
	}
}
