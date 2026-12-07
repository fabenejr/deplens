package npm

import (
	"errors"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
)

// testdata/workspace is a real npm 11 workspace (lockfile generated with
// `npm install --package-lock-only --legacy-peer-deps`): the same layout as the
// pnpm fixture, with version drift (zod nested under apps/web), an npm alias,
// an optional dependency, a deprecated package and an incompatible peer.
const fixture = "testdata/workspace"

func loadFixture(t *testing.T) *model.Graph {
	t.Helper()
	a := Adapter{}
	if !a.Detect(fixture) {
		t.Fatal("Detect: fixture lockfile not found")
	}
	g, err := a.Load(fixture)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return g
}

func findEdge(g *model.Graph, from, to string) (model.Edge, bool) {
	for _, e := range g.Out(from) {
		if e.To == to {
			return e, true
		}
	}
	return model.Edge{}, false
}

func TestLoadWorkspaces(t *testing.T) {
	g := loadFixture(t)
	if g.Manager != "npm" || g.LockfileVersion != "3" {
		t.Errorf("manager/version = %q/%q", g.Manager, g.LockfileVersion)
	}
	want := map[string]string{".": "fixture-root", "apps/api": "@fixture/api", "apps/web": "@fixture/web", "packages/ui": "@fixture/ui"}
	ws := g.Workspaces()
	if len(ws) != len(want) {
		t.Fatalf("got %d workspaces, want %d", len(ws), len(want))
	}
	for _, w := range ws {
		if want[w.Path] != w.Name {
			t.Errorf("workspace %q name = %q, want %q", w.Path, w.Name, want[w.Path])
		}
	}
}

func TestLoadEdges(t *testing.T) {
	g := loadFixture(t)
	tests := []struct {
		name, from, to string
		kind           model.DepKind
		alias, spec    string
	}{
		{"hoisted dependency", "ws:apps/web", "react@19.1.0", model.DepProd, "", "19.1.0"},
		{"nested copy wins over hoisted", "ws:apps/web", "zod@3.23.8", model.DepProd, "", "3.23.8"},
		{"hoisted copy for the other workspace", "ws:apps/api", "zod@3.24.1", model.DepProd, "", "3.24.1"},
		{"workspace link", "ws:apps/web", "ws:packages/ui", model.DepProd, "", "*"},
		{"dev dependency", "ws:apps/web", "@testing-library/react-hooks@8.0.1", model.DepDev, "", "8.0.1"},
		{"root dev dependency", "ws:.", "typescript@5.6.3", model.DepDev, "", "5.6.3"},
		{"npm alias", "ws:apps/api", "string-width@4.2.3", model.DepProd, "string-width-cjs", "npm:string-width@4.2.3"},
		{"optional dependency", "ws:apps/api", "fsevents@2.3.3", model.DepOptional, "", "2.3.3"},
		{"resolved peer is typed peer", "next@15.3.0", "react@19.1.0", model.DepPeer, "", ""},
		{"workspace dev dependency", "ws:packages/ui", "react@19.1.0", model.DepDev, "", "19.1.0"},
		{"nested transitive", "send@0.19.0", "ms@2.1.3", model.DepProd, "", ""},
		{"regular transitive", "react-dom@19.1.0", "scheduler@0.26.0", model.DepProd, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, ok := findEdge(g, tt.from, tt.to)
			if !ok {
				t.Fatalf("edge %s -> %s not found", tt.from, tt.to)
			}
			if e.Kind != tt.kind || e.Alias != tt.alias || e.Specifier != tt.spec {
				t.Errorf("edge = %+v; want kind=%s alias=%q spec=%q", e, tt.kind, tt.alias, tt.spec)
			}
		})
	}
	peer := false
	for _, e := range g.Out("ws:packages/ui") {
		peer = peer || (e.To == "react@19.1.0" && e.Kind == model.DepPeer && e.Specifier == "^18.0.0 || ^19.0.0")
	}
	if !peer {
		t.Error("npm installs a workspace's own peers: ws:packages/ui -> react@19.1.0 [peer] missing")
	}
	if _, ok := findEdge(g, "ws:apps/web", "zod@3.24.1"); ok {
		t.Error("apps/web must resolve its nested zod, not the hoisted one")
	}
}

func TestLoadPackageMeta(t *testing.T) {
	g := loadFixture(t)
	hooks := g.Node("@testing-library/react-hooks@8.0.1")
	if hooks == nil {
		t.Fatal("react-hooks missing")
	}
	if hooks.Peers["react"] != "^16.9.0 || ^17.0.0" || !hooks.OptionalPeers["react-dom"] || hooks.OptionalPeers["react"] {
		t.Errorf("peers = %v optional = %v", hooks.Peers, hooks.OptionalPeers)
	}
	if next := g.Node("next@15.3.0"); next == nil || !strings.Contains(next.Deprecated, "security vulnerability") {
		t.Errorf("next deprecation not loaded: %+v", next)
	}
}

// The health checks give the same answers as on the equivalent pnpm workspace.
func TestHealthMatchesPnpmFixture(t *testing.T) {
	g := loadFixture(t)

	drift := graph.Drift(g)
	if len(drift) != 1 || drift[0].Name != "zod" {
		t.Errorf("drift = %+v; want zod only", drift)
	}
	var peers []string
	for _, p := range graph.Peers(g) {
		peers = append(peers, p.Package+" "+p.Peer+" "+p.Kind+" "+p.Found)
	}
	want := "@testing-library/react-hooks@8.0.1 react invalid 19.1.0"
	if len(peers) == 0 || peers[0] != want {
		t.Errorf("peers = %q; want first %q", peers, want)
	}
}

func TestParseRejectsVersion1(t *testing.T) {
	_, err := Parse(strings.NewReader(`{"lockfileVersion": 1, "dependencies": {}}`))
	if !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("err = %v; want ErrUnsupportedVersion", err)
	}
}

func TestResolveWalksUpFolders(t *testing.T) {
	lf := &File{LockfileVersion: 3, Packages: map[string]Entry{
		"":                              {Name: "root", Dependencies: map[string]string{"a": "1"}},
		"node_modules/a":                {Version: "1.0.0", Dependencies: map[string]string{"b": "1", "c": "2"}},
		"node_modules/a/node_modules/b": {Version: "1.0.0", Dependencies: map[string]string{"c": "1"}},
		"node_modules/a/node_modules/b/node_modules/c": {Version: "1.0.0"},
		"node_modules/c":    {Version: "2.0.0"},
		"node_modules/@s/d": {Version: "1.0.0", Dependencies: map[string]string{"c": "2"}},
	}}
	g := Build(lf)
	for _, tt := range []struct{ from, to string }{
		{"a@1.0.0", "b@1.0.0"},
		{"a@1.0.0", "c@2.0.0"},
		{"b@1.0.0", "c@1.0.0"},
		{"@s/d@1.0.0", "c@2.0.0"},
	} {
		if _, ok := findEdge(g, tt.from, tt.to); !ok {
			t.Errorf("edge %s -> %s missing", tt.from, tt.to)
		}
	}
}
