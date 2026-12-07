package pnpm

import (
	"errors"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/model"
)

// testdata/workspace is a real pnpm 10 workspace (lockfile generated with
// `pnpm install --lockfile-only`): catalogs, a workspace: link, an npm alias,
// an optional dependency, version drift and an incompatible peer.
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
	if g.Manager != "pnpm" || g.LockfileVersion != "9.0" {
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
		{"catalog dependency", "ws:apps/web", "react@19.1.0", model.DepProd, "", "catalog:"},
		{"workspace link", "ws:apps/web", "ws:packages/ui", model.DepProd, "", "workspace:*"},
		{"dev dependency with peers", "ws:apps/web", "@testing-library/react-hooks@8.0.1(react-dom@19.1.0(react@19.1.0))(react@19.1.0)", model.DepDev, "", "8.0.1"},
		{"npm alias", "ws:apps/api", "string-width@4.2.3", model.DepProd, "string-width-cjs", "npm:string-width@4.2.3"},
		{"optional dependency", "ws:apps/api", "fsevents@2.3.3", model.DepOptional, "", "2.3.3"},
		{"resolved peer is typed peer", "next@15.3.0(react-dom@19.1.0(react@19.1.0))(react@19.1.0)", "react@19.1.0", model.DepPeer, "", ""},
		{"optional peer listed under optionalDependencies", "@testing-library/react-hooks@8.0.1(react-dom@19.1.0(react@19.1.0))(react@19.1.0)", "react-dom@19.1.0(react@19.1.0)", model.DepPeer, "", ""},
		{"regular transitive", "react-dom@19.1.0(react@19.1.0)", "scheduler@0.26.0", model.DepProd, "", ""},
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
}

func TestLoadPackageMeta(t *testing.T) {
	g := loadFixture(t)
	hooks := g.Node("@testing-library/react-hooks@8.0.1(react-dom@19.1.0(react@19.1.0))(react@19.1.0)")
	if hooks == nil {
		t.Fatal("react-hooks instance missing")
	}
	if hooks.Name != "@testing-library/react-hooks" || hooks.Version != "8.0.1" {
		t.Errorf("name/version = %q/%q", hooks.Name, hooks.Version)
	}
	if hooks.Peers["react"] != "^16.9.0 || ^17.0.0" || !hooks.OptionalPeers["react-dom"] || hooks.OptionalPeers["react"] {
		t.Errorf("peers = %v optional = %v", hooks.Peers, hooks.OptionalPeers)
	}
	next := g.Node("next@15.3.0(react-dom@19.1.0(react@19.1.0))(react@19.1.0)")
	if next == nil || !strings.Contains(next.Deprecated, "security vulnerability") {
		t.Errorf("next deprecation not loaded: %+v", next)
	}
}

func TestParseRejectsOldFormat(t *testing.T) {
	_, err := Parse(strings.NewReader("lockfileVersion: '6.0'\nimporters:\n  .: {}\n"))
	if !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("err = %v; want ErrUnsupportedVersion", err)
	}
}

func TestParseSkipsLeadingDocuments(t *testing.T) {
	src := "---\nlockfileVersion: '9.0'\npackageManagerDependencies:\n  pnpm: {}\n---\nlockfileVersion: '9.0'\nimporters:\n  .:\n    dependencies:\n      a:\n        specifier: ^1.0.0\n        version: 1.0.0\n"
	lf, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if lf.Importers["."].Dependencies["a"].Version != "1.0.0" {
		t.Errorf("importers = %+v", lf.Importers)
	}
}

func TestPeerVariantsAreSeparateInstances(t *testing.T) {
	src := `lockfileVersion: '9.0'
importers:
  a:
    dependencies:
      lib: {specifier: 1.0.0, version: 1.0.0(react@18.3.1)}
      react: {specifier: 18.3.1, version: 18.3.1}
  b:
    dependencies:
      lib: {specifier: 1.0.0, version: 1.0.0(react@19.1.0)}
      react: {specifier: 19.1.0, version: 19.1.0}
packages:
  lib@1.0.0:
    peerDependencies: {react: '>=18'}
  react@18.3.1: {}
  react@19.1.0: {}
snapshots:
  lib@1.0.0(react@18.3.1):
    dependencies: {react: 18.3.1}
  lib@1.0.0(react@19.1.0):
    dependencies: {react: 19.1.0}
  react@18.3.1: {}
  react@19.1.0: {}
`
	lf, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	g, err := Build(lf, nil)
	if err != nil {
		t.Fatal(err)
	}
	instances := 0
	for _, n := range g.Nodes() {
		if n.Name == "lib" {
			instances++
			if n.Version != "1.0.0" || n.Peers["react"] != ">=18" {
				t.Errorf("instance %+v", n)
			}
		}
	}
	if instances != 2 {
		t.Errorf("lib instances = %d, want 2", instances)
	}
}

func TestSplitKey(t *testing.T) {
	tests := map[string][2]string{
		"react@19.1.0":                           {"react", "19.1.0"},
		"@scope/a@1.0.0":                         {"@scope/a", "1.0.0"},
		"next@15.3.0(react-dom@19.1.0(react@x))": {"next", "15.3.0"},
		"@scope/a@1.0.0(@types/react@19.0.0)":    {"@scope/a", "1.0.0"},
		"react":                                  {"react", ""},
		"@scope/a":                               {"@scope/a", ""},
	}
	for in, want := range tests {
		if n, v := SplitKey(in); n != want[0] || v != want[1] {
			t.Errorf("SplitKey(%q) = %q, %q; want %q, %q", in, n, v, want[0], want[1])
		}
	}
}
