package cargo

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
)

func load(t *testing.T, dir string) *model.Graph {
	t.Helper()
	g, err := Adapter{}.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// edges renders every edge as "from > to kind [as alias] [requirement]".
func edges(g *model.Graph) []string {
	var out []string
	for _, e := range g.Edges() {
		s := g.Node(e.From).Label() + " > " + g.Node(e.To).Label() + " " + string(e.Kind)
		if e.Alias != "" {
			s += " as " + e.Alias
		}
		if e.Specifier != "" {
			s += " " + e.Specifier
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func TestLoadWorkspace(t *testing.T) {
	g := load(t, "testdata/workspace")
	var ws []string
	for _, w := range g.Workspaces() {
		ws = append(ws, w.Name+" "+w.Path)
	}
	if want := []string{"app crates/app", "engine crates/engine"}; !slices.Equal(ws, want) {
		t.Errorf("workspaces = %v, want %v", ws, want)
	}
	want := []string{
		"app > codegen@0.1.0 build",
		"app > engine prod",
		"app > extra@0.1.0 optional",
		"app > log@0.3.9 prod as old_log 0.3",
		"app > log@0.4.22 prod 0.4",
		"app > testkit@0.2.0 dev",
		"app > winshim@0.1.0 prod",
		"codegen@0.1.0 > log@0.3.9 prod",
		"engine > log@0.4.22 prod 0.4",
		"engine > testkit@0.2.0 dev",
		"testkit@0.2.0 > log@0.4.22 prod",
	}
	if got := edges(g); !slices.Equal(got, want) {
		t.Errorf("edges:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	dupes := graph.Duplicates(g)
	if len(dupes) != 1 || dupes[0].Name != "log" || len(dupes[0].Versions) != 2 || dupes[0].Versions[0].Version != "0.3.9" {
		t.Errorf("duplicates = %+v", dupes)
	}
	drift := graph.Drift(g)
	if len(drift) != 1 || drift[0].Name != "log" || !slices.Equal(drift[0].Versions, []string{"0.3.9", "0.4.22"}) {
		t.Errorf("drift = %+v", drift)
	}
}

// chain renders a path as its node labels.
func chain(g *model.Graph, p graph.Path) string {
	s := g.Node(p.Workspace).Label()
	for _, h := range p.Hops {
		s += " > " + g.Node(h.To).Label()
	}
	return s
}

func TestWhyWorkspace(t *testing.T) {
	g := load(t, "testdata/workspace")
	res := graph.Why(g, "log", graph.WhyOptions{Version: "0.3.9", MaxPaths: 50})
	var got []string
	for _, p := range res.Paths {
		got = append(got, chain(g, p))
	}
	slices.Sort(got)
	want := []string{"app > codegen@0.1.0 > log@0.3.9", "app > log@0.3.9"}
	if !slices.Equal(got, want) {
		t.Errorf("chains = %v, want %v", got, want)
	}
}

func TestLoadRipgrep(t *testing.T) {
	g := load(t, "testdata/ripgrep")
	if g.Manager != "cargo" || g.LockfileVersion != "3" {
		t.Errorf("manager %q version %q", g.Manager, g.LockfileVersion)
	}
	if n := len(g.Workspaces()); n != 10 {
		t.Errorf("%d workspaces, want 10", n)
	}
	got := edges(g)
	for _, want := range []string{
		"ripgrep > anyhow@1.0.87 prod 1.0.75",
		"ripgrep > grep prod 0.3.2",
		"ripgrep > jemallocator@0.5.4 prod 0.5.0", // only on musl targets
		"ripgrep > walkdir@2.5.0 dev 2",
		"grep-pcre2 > grep-matcher prod 0.1.7",
		"grep > grep-pcre2 optional 0.1.8",
		"pcre2-sys@0.2.9 > cc@1.1.18 prod", // a build dependency of a dependency
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing edge %q", want)
		}
	}
	// Every requirement a member writes accepts what the lockfile resolved.
	for _, e := range g.Edges() {
		to := g.Node(e.To)
		if to.Kind == model.KindPackage && !g.Satisfies(e.Specifier, to.Version) {
			t.Errorf("%q does not accept %s", e.Specifier, to.Label())
		}
	}
}

// write creates a repository from file contents.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const registry = "registry+https://github.com/rust-lang/crates.io-index"

func TestLoadSources(t *testing.T) {
	// Without [workspace] the path dependency is not a member. The same
	// name and version comes from a registry and from git, one renamed.
	dir := write(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"app\"\n[dependencies]\nlocal = { path = \"local\" }\n" +
			"dep = \"1\"\nfork = { package = \"dep\", git = \"https://example.com/dep\" }\n",
		"local/Cargo.toml": "[package]\nname = \"local\"\nversion = \"0.1.0\"\n",
		"Cargo.lock": `version = 4
[[package]]
name = "app"
version = "0.0.0"
dependencies = ["dep 1.0.0 (` + registry + `)", "dep 1.0.0 (git+https://example.com/dep)", "local"]
[[package]]
name = "dep"
version = "1.0.0"
source = "` + registry + `"
[[package]]
name = "dep"
version = "1.0.0"
source = "git+https://example.com/dep#abc123"
[[package]]
name = "local"
version = "0.1.0"
`,
	})
	g := load(t, dir)
	if n := len(g.Workspaces()); n != 1 {
		t.Fatalf("%d workspaces, want 1", n)
	}
	want := []string{"app > dep@1.0.0 prod 1", "app > dep@1.0.0 prod as fork", "app > local@0.1.0 prod"}
	if got := edges(g); !slices.Equal(got, want) {
		t.Errorf("edges = %v, want %v", got, want)
	}
	for _, e := range g.Edges() {
		if e.Alias == "fork" && !strings.Contains(e.To, "git+") {
			t.Errorf("the renamed dependency points at %s", e.To)
		}
	}
	if d := graph.Duplicates(g); len(d) != 1 || d[0].Versions[0].Instances != 2 {
		t.Errorf("duplicates = %+v", d)
	}
}

func TestMembersStayInsideTheRepository(t *testing.T) {
	outside := write(t, map[string]string{
		"secret/Cargo.toml": "[package]\nname = \"secret\"\n",
		"repo/Cargo.toml":   "[workspace]\nmembers = [\"../secret\"]\n[package]\nname = \"app\"\n[dependencies]\nsecret = { path = \"../secret\" }\n",
		"repo/Cargo.lock":   "version = 4\n[[package]]\nname = \"app\"\nversion = \"0.0.0\"\ndependencies = [\"secret\"]\n[[package]]\nname = \"secret\"\nversion = \"0.0.0\"\n",
	})
	g := load(t, filepath.Join(outside, "repo"))
	if n := len(g.Workspaces()); n != 1 {
		t.Errorf("%d workspaces, want only the one inside", n)
	}
}

func TestLoadErrors(t *testing.T) {
	const manifest = "[package]\nname = \"app\"\n"
	for _, tt := range []struct {
		name  string
		files map[string]string
		want  error
	}{
		{"newer format", map[string]string{"Cargo.toml": manifest, "Cargo.lock": "version = 99\n"}, ErrUnsupportedVersion},
		{"stale", map[string]string{"Cargo.toml": manifest, "Cargo.lock": "version = 4\n"}, ErrStale},
		{"no manifest", map[string]string{"Cargo.lock": "version = 4\n"}, os.ErrNotExist},
	} {
		if _, err := (Adapter{}).Load(write(t, tt.files)); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, err, tt.want)
		}
	}
	if _, err := (Adapter{}).Load(write(t, map[string]string{"Cargo.toml": manifest, "Cargo.lock": "[[package"})); err == nil {
		t.Error("malformed lockfile: no error")
	}
}
