package uv_test

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/lockfile/uv"
	"github.com/fabenejr/deplens/internal/model"
)

// The fixtures are projects locked by uv 0.13 with `uv lock --no-build`, and
// uv-tree.txt is `uv tree --frozen --universal --all-groups --no-dedupe` of
// each. "workspace" has extras, a dev group, a version forked by Python
// version and two members that conflict; "virtual" has a root that is not a
// project, a path dependency and extras that ask for each other.
var fixtures = []string{"testdata/workspace", "testdata/virtual"}

func load(t *testing.T, dir string) *model.Graph {
	t.Helper()
	if !(uv.Adapter{}).Detect(dir) {
		t.Fatalf("Detect: no lockfile in %s", dir)
	}
	g, err := uv.Adapter{}.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return g
}

var treeLine = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*)(?:\[[^\]]*\])? v(\S+)(?: \((extra|group): [^)]*\))?(?: \(\*\))?$`)

// treeChains turns the output of `uv tree` into every chain from a workspace
// down to a package, written "name > name@version > ...".
func treeChains(t *testing.T, g *model.Graph, file string) []string {
	t.Helper()
	members := map[string]bool{}
	for _, w := range g.Workspaces() {
		members[w.Name] = true
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	set := map[string]bool{}
	var stack []string
	for s := bufio.NewScanner(f); s.Scan(); {
		line := strings.TrimRight(s.Text(), "\r")
		rest := strings.TrimLeft(line, "│├└─ ")
		depth := utf8.RuneCountInString(line[:len(line)-len(rest)]) / 4
		m := treeLine.FindStringSubmatch(rest)
		if m == nil {
			if strings.HasPrefix(rest, "(*)") { // the legend
				continue
			}
			t.Fatalf("unexpected line %q", line)
		}
		label := m[1] + "@" + m[2]
		if members[m[1]] {
			label = m[1]
		}
		// A dependency group of a root that is not a project has no parent.
		if depth == 0 && m[3] == "group" {
			stack = []string{"."}
			depth = 1
		}
		stack = append(stack[:depth], label)
		// A chain never visits a node twice.
		if depth > 0 && !members[m[1]] && !slices.Contains(stack[:depth], label) && !repeats(stack) {
			set[strings.Join(stack, " > ")] = true
		}
	}
	return sorted(set)
}

func repeats(chain []string) bool {
	seen := map[string]bool{}
	for _, c := range chain {
		if seen[c] {
			return true
		}
		seen[c] = true
	}
	return false
}

// whyChains is the same list, asked package by package of graph.Why.
func whyChains(t *testing.T, g *model.Graph) []string {
	t.Helper()
	set := map[string]bool{}
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage {
			continue
		}
		res := graph.Why(g, n.Name, graph.WhyOptions{MaxPaths: 100_000})
		if res.Truncated {
			t.Fatalf("%s: truncated", n.Name)
		}
		for _, p := range res.Paths {
			chain := []string{g.Node(p.Workspace).Label()}
			for _, h := range p.Hops {
				chain = append(chain, g.Node(h.To).Label())
			}
			set[strings.Join(chain, " > ")] = true
		}
	}
	return sorted(set)
}

func sorted(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestWhyMatchesUvTree(t *testing.T) {
	for _, dir := range fixtures {
		g := load(t, dir)
		want := treeChains(t, g, filepath.Join(dir, "uv-tree.txt"))
		got := whyChains(t, g)
		if len(want) == 0 {
			t.Fatalf("%s: no chains in uv-tree.txt", dir)
		}
		for _, c := range want {
			if !slices.Contains(got, c) {
				t.Errorf("%s: uv tree has, why lacks: %s", dir, c)
			}
		}
		for _, c := range got {
			if !slices.Contains(want, c) {
				t.Errorf("%s: why has, uv tree lacks: %s", dir, c)
			}
		}
	}
}

func edge(g *model.Graph, from, to string, kind model.DepKind) (model.Edge, bool) {
	for _, e := range g.Out(from) {
		if e.To == to && e.Kind == kind {
			return e, true
		}
	}
	return model.Edge{}, false
}

func TestEdges(t *testing.T) {
	g := load(t, fixtures[0])
	if g.Manager != "uv" || g.LockfileVersion != "1" {
		t.Errorf("manager/version = %q/%q", g.Manager, g.LockfileVersion)
	}
	for _, tt := range []struct {
		from, to              string
		kind                  model.DepKind
		spec, extra, requests string
	}{
		{"ws:.", "ws:packages/core", model.DepProd, "", "", ""},
		{"ws:.", "pytest@9.2.0", model.DepDev, ">=8", "", ""},
		{"ws:packages/web", "ws:packages/core", model.DepProd, "", "", "socks"},
		{"ws:packages/web", "networkx@3.3", model.DepProd, "<3.4", "", ""},
		{"ws:packages/web", "networkx@3.7", model.DepProd, ">=3.4", "", ""},
		{"ws:packages/core", "httpx@0.29.0", model.DepOptional, ">=0.27", "socks", "socks"},
		{"httpx@0.29.0", "socksio@1.0.0", model.DepOptional, "", "socks", ""},
	} {
		e, ok := edge(g, tt.from, tt.to, tt.kind)
		if !ok {
			t.Errorf("no %s edge %s -> %s", tt.kind, tt.from, tt.to)
			continue
		}
		if e.Specifier != tt.spec || e.Extra != tt.extra || e.Requests != tt.requests {
			t.Errorf("%s -> %s: %+v", tt.from, tt.to, e)
		}
	}
}

func TestVirtualRootAndPathDependency(t *testing.T) {
	g := load(t, fixtures[1])
	if e, ok := edge(g, "ws:.", "ruff@0.17.6", model.DepDev); !ok || e.Specifier != ">=0.1" {
		t.Errorf("group of the root: %+v %v", e, ok)
	}
	if n := g.Node("ws:libs/app"); n == nil || n.Name != "fixture-app" {
		t.Errorf("member = %+v", n)
	}
	// A path dependency outside the workspace is a package, not a member.
	if n := g.Node("local-lib@0.3.0"); n == nil || n.Kind != model.KindPackage {
		t.Errorf("local-lib = %+v", n)
	}
}

func TestHealth(t *testing.T) {
	g := load(t, fixtures[0])
	var drift []string
	for _, d := range graph.Drift(g) {
		drift = append(drift, d.Name+" "+strings.Join(d.Versions, " "))
	}
	// networkx is forked inside one member: not drift between workspaces.
	if want := []string{"typing-extensions 4.12.2 4.16.0"}; !slices.Equal(drift, want) {
		t.Errorf("drift = %q", drift)
	}
	var dupes []string
	for _, d := range graph.Duplicates(g) {
		dupes = append(dupes, d.Name)
	}
	if want := []string{"anyio", "networkx", "typing-extensions"}; !slices.Equal(dupes, want) {
		t.Errorf("dupes = %q", dupes)
	}
}

func TestReachable(t *testing.T) {
	g := load(t, fixtures[0])
	if !slices.Contains(graph.Reachable(g, "ws:packages/web"), "socksio@1.0.0") {
		t.Error("web asks for the socks extra")
	}
	// worker uses httpx and fixture-core without it.
	if slices.Contains(graph.Reachable(g, "ws:packages/worker"), "socksio@1.0.0") {
		t.Error("worker does not")
	}
}

func TestWhyNormalizesNames(t *testing.T) {
	g := load(t, fixtures[0])
	for _, name := range []string{"PyYAML", "Typing_Extensions"} {
		if len(graph.Why(g, name, graph.WhyOptions{}).Targets) == 0 {
			t.Errorf("%s not found", name)
		}
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := uv.Parse(strings.NewReader("version = 2")); !errors.Is(err, uv.ErrUnsupportedVersion) {
		t.Errorf("version 2: %v", err)
	}
	if _, err := uv.Parse(strings.NewReader("not toml [")); err == nil {
		t.Error("invalid TOML accepted")
	}
}

func TestSameVersionFromTwoSources(t *testing.T) {
	lf, err := uv.Parse(strings.NewReader(`
version = 1
[[package]]
name = "app"
source = { virtual = "." }
dependencies = [
  { name = "lib", version = "1.0", source = { registry = "https://a.example" } },
  { name = "lib", version = "1.0", source = { git = "https://b.example/lib" } },
]
[[package]]
name = "lib"
version = "1.0"
source = { registry = "https://a.example" }
[[package]]
name = "lib"
version = "1.0"
source = { git = "https://b.example/lib" }
[[package]]
name = "dynamic"
source = { directory = "../elsewhere" }
`))
	if err != nil {
		t.Fatal(err)
	}
	g := uv.Build(lf)
	if got := len(g.Out("ws:.")); got != 2 {
		t.Errorf("edges = %d", got)
	}
	d := graph.Duplicates(g)
	if len(d) != 1 || d[0].Versions[0].Instances != 2 {
		t.Errorf("dupes = %+v", d)
	}
	if g.Node("dynamic@local") == nil {
		t.Error("a package without a version")
	}
}
