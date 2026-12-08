package cargo

import (
	"bufio"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/model"
)

// TestAgainstCargoTree compares the links deplens reads, which are what 'why'
// walks, with the ones 'cargo tree' prints. It runs only when asked for: it
// needs Cargo, and the network for the crates.io index. CI runs it on Linux.
func TestAgainstCargoTree(t *testing.T) {
	if os.Getenv("DEPLENS_CARGO_TEST") == "" {
		t.Skip("set DEPLENS_CARGO_TEST=1 to compare with cargo tree")
	}
	for _, tt := range []struct {
		fixture string
		// extra stubs the targets the manifests name.
		extra []string
		// exact fails on links Cargo.lock has and cargo tree does not.
		// A registry lockfile can lock a few that no feature turns on.
		exact bool
	}{
		{"workspace", nil, true},
		{"ripgrep", []string{"build.rs", "crates/core/main.rs", "tests/tests.rs"}, false},
	} {
		t.Run(tt.fixture, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join("testdata", tt.fixture)
			if err := os.CopyFS(dir, os.DirFS(source)); err != nil {
				t.Fatal(err)
			}
			stub(t, dir, tt.extra)

			got := map[string]bool{}
			g := load(t, dir)
			for _, e := range g.Edges() {
				got[treeName(g, e.From)+" > "+treeName(g, e.To)] = true
			}
			want := cargoTree(t, dir, g)

			var missing, unused []string
			for e := range want {
				if !got[e] {
					missing = append(missing, e)
				}
			}
			for e := range got {
				if !want[e] {
					unused = append(unused, e)
				}
			}
			slices.Sort(missing)
			slices.Sort(unused)
			t.Logf("%d links in cargo tree, %d in deplens", len(want), len(got))
			if len(missing) > 0 {
				t.Errorf("cargo tree has, deplens does not:\n%s", strings.Join(missing, "\n"))
			}
			if len(unused) > 0 {
				report := t.Logf
				if tt.exact {
					report = t.Errorf
				}
				report("deplens has, cargo tree does not:\n%s", strings.Join(unused, "\n"))
			}
		})
	}
}

// stub creates the empty targets Cargo insists on.
func stub(t *testing.T, dir string, files []string) {
	t.Helper()
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, "/"+ManifestName) {
			files = append(files, strings.TrimSuffix(p, ManifestName)+"src/lib.rs")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// treeName is "name version", which is how both sides are compared.
func treeName(g *model.Graph, id string) string {
	n := g.Node(id)
	if n.Kind == model.KindPackage {
		return n.Name + " " + n.Version
	}
	return n.Name
}

// cargoTree returns the parent > child links of every member's tree, for all
// targets and features. Nothing is compiled.
func cargoTree(t *testing.T, dir string, g *model.Graph) map[string]bool {
	t.Helper()
	cmd := exec.Command("cargo", "tree", "--workspace", "--locked", "--all-features",
		"--target", "all", "--edges", "normal,build,dev", "--prefix", "depth", "--format", " {p}")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("cargo tree: %v", err)
	}
	members := map[string]bool{}
	for _, w := range g.Workspaces() {
		members[w.Name] = true
	}
	links := map[string]bool{}
	var stack []string
	lines := bufio.NewScanner(strings.NewReader(string(out)))
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 3 {
			continue
		}
		depth, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		name := fields[1]
		if !members[name] {
			name += " " + strings.TrimPrefix(fields[2], "v")
		}
		stack = append(stack[:depth], name)
		// A member listed under itself turns on its own features.
		if depth > 0 && stack[depth-1] != name {
			links[stack[depth-1]+" > "+name] = true
		}
	}
	return links
}
