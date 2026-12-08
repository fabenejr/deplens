package server

import (
	"encoding/json"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/fabenejr/deplens/internal/ecosystem/python"
)

func TestPythonProject(t *testing.T) {
	const dir = "../lockfile/uv/testdata/workspace"
	eco := python.Ecosystem{}
	g, err := eco.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(eco, g, nil, "/repo", fstest.MapFS{"index.html": {Data: []byte("ui")}})
	if err != nil {
		t.Fatal(err)
	}
	get := func(target string, into any) {
		t.Helper()
		rec := do(t, s, "GET", target, "127.0.0.1", "Bearer "+s.Token())
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}

	var ov Overview
	get("/api/overview", &ov)
	c := ov.Capabilities
	if ov.Ecosystem.ID != "python" || ov.Ecosystem.DuplicateNote == "" || c.Peers || c.Code || c.Plan || c.Explain || c.Deprecations || len(c.Operations) != 0 {
		t.Errorf("overview = %+v %+v", ov.Ecosystem, c)
	}
	var detail PackageDetail
	get("/api/package?name=PyYAML", &detail)
	if detail.Name != "pyyaml" || len(detail.Chains) == 0 {
		t.Errorf("detail = %+v", detail)
	}
	var hits []SearchHit
	get("/api/search?q=Typing_Ext", &hits)
	if len(hits) != 1 || hits[0].Name != "typing-extensions" {
		t.Errorf("hits = %+v", hits)
	}
	// The install map follows an extra only from those who ask for it.
	var installed []InstalledPackage
	get("/api/packages", &installed)
	worker := slices.IndexFunc(ov.Workspaces, func(w WorkspaceSummary) bool { return w.Label == "fixture-worker" })
	i := slices.IndexFunc(installed, func(p InstalledPackage) bool { return p.Name == "socksio" })
	if worker < 0 || i < 0 || slices.Contains(installed[i].Workspaces, worker) {
		t.Errorf("socksio = %+v, worker = %d", installed[i], worker)
	}
}
