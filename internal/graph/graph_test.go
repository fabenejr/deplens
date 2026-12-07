package graph_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
)

// The fixture is a real pnpm workspace; see internal/lockfile/pnpm/testdata.
func fixture(t *testing.T) *model.Graph {
	t.Helper()
	g, err := pnpm.Adapter{}.Load("../lockfile/pnpm/testdata/workspace")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func render(g *model.Graph, p graph.Path) string {
	parts := []string{g.Node(p.Workspace).Label()}
	for _, h := range p.Hops {
		parts = append(parts, g.Node(h.To).Label()+"["+string(h.Kind)+"]")
	}
	return strings.Join(parts, " > ")
}

func TestWhyMatchesPnpmWhy(t *testing.T) {
	g := fixture(t)
	res := graph.Why(g, "react", graph.WhyOptions{MaxPaths: 100})
	if len(res.Targets) != 1 || res.Truncated {
		t.Fatalf("targets=%d truncated=%v", len(res.Targets), res.Truncated)
	}
	// `pnpm why react -r` lists these direct dependents of react@19.1.0.
	wantDependents := []string{"@fixture/ui", "@fixture/web", "@testing-library/react-hooks@8.0.1", "next@15.3.0", "react-dom@19.1.0", "react-error-boundary@3.1.4", "styled-jsx@5.1.6"}
	got := map[string]bool{}
	var paths []string
	for _, p := range res.Paths {
		paths = append(paths, render(g, p))
		last := p.Hops[len(p.Hops)-1]
		got[g.Node(last.From).Label()] = true
	}
	for _, d := range wantDependents {
		if !got[d] {
			t.Errorf("missing dependent %s", d)
		}
	}
	if len(got) != len(wantDependents) {
		t.Errorf("dependents = %v, want %v", got, wantDependents)
	}
	if paths[0] != "@fixture/ui > react@19.1.0[dev]" && paths[0] != "@fixture/web > react@19.1.0[prod]" {
		t.Errorf("shortest path first, got %q", paths[0])
	}
	for _, p := range paths {
		if strings.HasPrefix(p, "@fixture/web > @fixture/ui") {
			t.Errorf("devDependency of a linked workspace must not propagate: %q", p)
		}
	}
}

func TestWhyThroughWorkspaceLink(t *testing.T) {
	g := fixture(t)
	res := graph.Why(g, "clsx", graph.WhyOptions{})
	var got []string
	for _, p := range res.Paths {
		got = append(got, render(g, p))
	}
	want := []string{"@fixture/ui > clsx@2.1.1[prod]", "@fixture/web > @fixture/ui[prod] > clsx@2.1.1[prod]"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paths = %q, want %q", got, want)
	}
}

func TestWhyMaxPaths(t *testing.T) {
	g := fixture(t)
	res := graph.Why(g, "react", graph.WhyOptions{MaxPaths: 2})
	if len(res.Paths) != 2 || !res.Truncated {
		t.Errorf("paths=%d truncated=%v", len(res.Paths), res.Truncated)
	}
}

func TestDrift(t *testing.T) {
	items := graph.Drift(fixture(t))
	if len(items) != 1 || items[0].Name != "zod" || !reflect.DeepEqual(items[0].Versions, []string{"3.23.8", "3.24.1"}) {
		t.Fatalf("drift = %+v", items)
	}
	if len(items[0].Usages) != 2 {
		t.Errorf("usages = %+v", items[0].Usages)
	}
}

func TestDuplicates(t *testing.T) {
	items := graph.Duplicates(fixture(t))
	got := map[string][]graph.VersionCount{}
	for _, it := range items {
		got[it.Name] = it.Versions
	}
	want := map[string][]graph.VersionCount{
		"encodeurl": {{Version: "1.0.4", Instances: 1}, {Version: "2.0.3", Instances: 1}},
		"ms":        {{Version: "2.0.0", Instances: 1}, {Version: "2.1.3", Instances: 1}},
		"zod":       {{Version: "3.23.8", Instances: 1}, {Version: "3.24.1", Instances: 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("duplicates = %+v", got)
	}
}

func TestPeersMatchesPnpmWarnings(t *testing.T) {
	// pnpm install reported exactly these two unmet peers for this fixture.
	issues := graph.Peers(fixture(t))
	want := []graph.PeerIssue{
		{Kind: graph.PeerInvalid, Package: "@testing-library/react-hooks@8.0.1", Peer: "react", Range: "^16.9.0 || ^17.0.0", Found: "19.1.0", Dependents: []string{"@fixture/web"}},
		{Kind: graph.PeerInvalid, Package: "@testing-library/react-hooks@8.0.1", Peer: "react-dom", Range: "^16.9.0 || ^17.0.0", Found: "19.1.0", Optional: true, Dependents: []string{"@fixture/web"}},
	}
	if !reflect.DeepEqual(issues, want) {
		t.Errorf("peers =\n%+v\nwant\n%+v", issues, want)
	}
}

func TestPeersMissingRequired(t *testing.T) {
	g := model.NewGraph("test", "1")
	g.AddNode(&model.Node{ID: "ws:.", Kind: model.KindWorkspace, Path: "."})
	g.AddNode(&model.Node{ID: "lib@1.0.0", Kind: model.KindPackage, Name: "lib", Version: "1.0.0",
		Peers: map[string]string{"react": "^19", "vue": "^3"}, OptionalPeers: map[string]bool{"vue": true}})
	g.AddEdge(model.Edge{From: "ws:.", To: "lib@1.0.0", Kind: model.DepProd})
	issues := graph.Peers(g)
	if len(issues) != 1 || issues[0].Kind != graph.PeerMissing || issues[0].Peer != "react" {
		t.Errorf("issues = %+v", issues)
	}
}

func TestWhyDependentsIncludeCycles(t *testing.T) {
	// core -> helper -(peer)-> core: helper is a dependent of core, but no
	// simple path from the workspace reaches core through helper.
	g := model.NewGraph("test", "1")
	g.AddNode(&model.Node{ID: "ws:.", Kind: model.KindWorkspace, Name: "root", Path: "."})
	g.AddNode(&model.Node{ID: "core@1", Kind: model.KindPackage, Name: "core", Version: "1"})
	g.AddNode(&model.Node{ID: "helper@1", Kind: model.KindPackage, Name: "helper", Version: "1"})
	g.AddEdge(model.Edge{From: "ws:.", To: "core@1", Kind: model.DepDev})
	g.AddEdge(model.Edge{From: "core@1", To: "helper@1", Kind: model.DepProd})
	g.AddEdge(model.Edge{From: "helper@1", To: "core@1", Kind: model.DepPeer})
	res := graph.Why(g, "core", graph.WhyOptions{})
	if len(res.Paths) != 1 || len(res.Dependents) != 2 {
		t.Errorf("paths=%d dependents=%+v", len(res.Paths), res.Dependents)
	}
}
