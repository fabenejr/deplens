package planner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/scanner"
)

// fakeRunner rewrites the copied lockfile instead of running the package
// manager, so plans can be tested offline.
type fakeRunner struct {
	replace []string // old, new pairs
	err     error
}

func (f fakeRunner) Run(_ context.Context, dir, manager string) error {
	if f.err != nil {
		return f.err
	}
	p := filepath.Join(dir, pnpmLockFile)
	if manager == "npm" {
		p = filepath.Join(dir, npmLockFile)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	s := strings.NewReplacer(f.replace...).Replace(string(b))
	return os.WriteFile(p, []byte(s), 0o644)
}

const (
	webZod    = "      zod:\n        specifier: 3.23.8\n        version: 3.23.8\n"
	apiZod    = "      zod:\n        specifier: 3.24.1\n        version: 3.24.1\n"
	oldZodPkg = "  zod@3.23.8:\n    resolution: {integrity: sha512-XBx9AXhXktjUqnepgTiE5flcKIYWi/rme0Eaj+5Y0lftuGBq+jyRu/md4WnuxqgP1ubdpNCsYEYPxrzVHD8d6g==}\n\n"
	oldZodSnp = "  zod@3.23.8: {}\n\n"
)

func scanFixture(t *testing.T) []scanner.FileResult {
	t.Helper()
	files, err := scanner.ScanDir(pnpmFixture, scanner.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestBuildAlign(t *testing.T) {
	_, g := fixture(t, pnpmFixture)
	r := fakeRunner{replace: []string{webZod, apiZod, oldZodPkg, "", oldZodSnp, ""}}
	p, err := Build(context.Background(), pnpmFixture, g, Op{Kind: OpAlign, Package: "zod"}, Options{Runner: r, Files: scanFixture(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 2 || p.Files[0].Path != "apps/web/package.json" || !p.Files[1].Lockfile {
		t.Fatalf("files = %+v", p.Files)
	}
	if f := p.Files[0]; f.Added != 1 || f.Removed != 1 {
		t.Errorf("manifest diff +%d -%d: %+v", f.Added, f.Removed, f.Diff)
	}
	if len(p.Versions) != 1 || p.Versions[0].Name != "zod" || strings.Join(p.Versions[0].After, ",") != "3.24.1" {
		t.Errorf("versions = %+v", p.Versions)
	}
	if len(p.Direct) != 1 || p.Direct[0].BeforeVersion != "3.23.8" || p.Direct[0].AfterVersion != "3.24.1" {
		t.Errorf("direct = %+v", p.Direct)
	}
	if !hasZodProblem(p.Fixed, ProblemDrift) || !hasZodProblem(p.Fixed, ProblemDuplicate) {
		t.Errorf("fixed = %+v", p.Fixed)
	}
	if len(p.Introduced) != 0 {
		t.Errorf("introduced = %+v", p.Introduced)
	}
	if len(p.Code) != 2 {
		t.Fatalf("code = %+v", p.Code)
	}
	for _, c := range p.Code {
		if c.Package != "zod" || c.Files != 1 || c.Breaks || len(c.Symbols) == 0 {
			t.Errorf("code impact = %+v", c)
		}
	}
	if p.hash == "" || string(p.writes["apps/web/package.json"]) == "" || p.writes[pnpmLockFile] == nil {
		t.Error("plan must keep what apply writes")
	}
}

func TestBuildRemoveBreaksImports(t *testing.T) {
	_, g := fixture(t, pnpmFixture)
	r := fakeRunner{replace: []string{webZod, "", apiZod, "", oldZodPkg, "", oldZodSnp, "",
		"  zod@3.24.1:\n    resolution: {integrity: sha512-muH7gBL9sI1nciMZV67X5fTKKBLtwpZ5VBp1vsOQzj1MhrBZ4wlVCm3gedKZWLp0Oyel8sIGfeiz54Su+OVT+A==}\n", "",
		"  zod@3.24.1: {}\n", ""}}
	p, err := Build(context.Background(), pnpmFixture, g, Op{Kind: OpRemove, Package: "zod"}, Options{Runner: r, Files: scanFixture(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Versions) != 1 || len(p.Versions[0].After) != 0 {
		t.Errorf("versions = %+v", p.Versions)
	}
	if !hasZodProblem(p.Introduced, ProblemUndeclared) {
		t.Errorf("introduced = %+v", p.Introduced)
	}
	broken := 0
	for _, c := range p.Code {
		if c.Breaks {
			broken++
		}
	}
	if broken != 2 {
		t.Errorf("code = %+v", p.Code)
	}
}

func TestBuildLatest(t *testing.T) {
	_, g := fixture(t, pnpmFixture)
	latest := func(_ context.Context, manager, pkg string) (string, error) {
		if manager != "pnpm" || pkg != "zod" {
			t.Errorf("latest(%s, %s)", manager, pkg)
		}
		return "3.25.0", nil
	}
	p, err := Build(context.Background(), pnpmFixture, g, Op{Kind: OpUpdate, Package: "zod"}, Options{Runner: fakeRunner{}, Latest: latest})
	if err != nil {
		t.Fatal(err)
	}
	if p.Op.Spec != "^3.25.0" || p.CodeScanned || p.Code != nil {
		t.Errorf("plan = %+v", p)
	}
}

func TestBuildRunnerError(t *testing.T) {
	_, g := fixture(t, pnpmFixture)
	_, err := Build(context.Background(), pnpmFixture, g, Op{Kind: OpUpdate, Package: "zod", Spec: "9"}, Options{Runner: fakeRunner{err: os.ErrPermission}})
	if err == nil {
		t.Fatal("runner errors must fail the plan")
	}
}

// TestBuildNetwork resolves a real change with pnpm; it needs the registry.
func TestBuildNetwork(t *testing.T) {
	if os.Getenv("DEPLENS_NETWORK_TESTS") != "1" {
		t.Skip("set DEPLENS_NETWORK_TESTS=1 to run against the npm registry")
	}
	for _, dir := range []string{pnpmFixture, npmFixture} {
		t.Run(filepath.Base(filepath.Dir(filepath.Dir(dir))), func(t *testing.T) {
			_, g := fixture(t, dir)
			p, err := Build(context.Background(), dir, g, Op{Kind: OpAlign, Package: "zod"}, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !hasZodProblem(p.Fixed, ProblemDrift) || len(p.Files) != 2 {
				t.Errorf("files = %+v, fixed = %+v", p.Files, p.Fixed)
			}
		})
	}
}

func hasZodProblem(ps []Problem, kind string) bool {
	for _, p := range ps {
		if p.Kind == kind && p.Subject == "zod" {
			return true
		}
	}
	return false
}

func TestLineDiff(t *testing.T) {
	d := lineDiff("a\nb\nc\nd\ne\nf\ng\nh\ni\n", "a\nb\nc\nd\nE\nf\ng\nh\ni\n")
	var ops []string
	for _, l := range d {
		ops = append(ops, l.Op+l.Text)
	}
	want := "~1 unchanged line,=b,=c,=d,-e,+E,=f,=g,=h,~1 unchanged line"
	if got := strings.Join(ops, ","); got != want {
		t.Errorf("diff = %s", got)
	}
	if d := lineDiff("x\n", "x\n"); len(d) != 0 {
		t.Errorf("equal texts: %+v", d)
	}
	add, rem := countChanges(lineDiff("a\nb\n", "b\nc\n"))
	if add != 1 || rem != 1 {
		t.Errorf("+%d -%d", add, rem)
	}
}
