package nodeplan

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/lockfile/npm"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
)

const (
	pnpmFixture = "../../lockfile/pnpm/testdata/workspace"
	npmFixture  = "../../lockfile/npm/testdata/workspace"
)

func fixture(t *testing.T, dir string) (*planner.Snapshot, *model.Graph) {
	t.Helper()
	var g *model.Graph
	var err error
	if dir == npmFixture {
		g, err = npm.Adapter{}.Load(dir)
	} else {
		g, err = pnpm.Adapter{}.Load(dir)
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := Backend{}.Snapshot(dir, g)
	if err != nil {
		t.Fatal(err)
	}
	return s, g
}

func TestSnapshot(t *testing.T) {
	s, _ := fixture(t, pnpmFixture)
	for _, want := range []string{"package.json", "pnpm-lock.yaml", "pnpm-workspace.yaml", "apps/web/package.json", "packages/ui/package.json"} {
		if _, ok := s.Files[want]; !ok {
			t.Errorf("snapshot misses %s", want)
		}
	}
	if s.Workspaces[0] != "." {
		t.Errorf("workspaces = %v", s.Workspaces)
	}
	if _, ok := s.Files["apps/web/src/page.tsx"]; ok {
		t.Error("sources must not be copied")
	}
	again, _ := fixture(t, pnpmFixture)
	if h := s.Hash(); h != again.Hash() || len(h) != 64 {
		t.Error("hash is not stable")
	}
}

func TestEdit(t *testing.T) {
	tests := []struct {
		name string
		op   planner.Op
		want map[string][]string // file -> substrings expected in the new content
		not  map[string][]string // file -> substrings that must be gone
	}{
		{
			name: "update in every workspace",
			op:   planner.Op{Kind: planner.OpUpdate, Package: "zod", Spec: "^3.25.0"},
			want: map[string][]string{"apps/api/package.json": {`"zod": "^3.25.0"`}, "apps/web/package.json": {`"zod": "^3.25.0"`}},
		},
		{
			name: "update through the catalog leaves peers alone",
			op:   planner.Op{Kind: planner.OpUpdate, Package: "react", Spec: "19.2.0"},
			want: map[string][]string{pnpmWorkspaceFile: {"  react: 19.2.0\n"}},
		},
		{
			name: "update keeps the npm alias",
			op:   planner.Op{Kind: planner.OpUpdate, Package: "string-width-cjs", Spec: "4.2.4"},
			want: map[string][]string{"apps/api/package.json": {`"string-width-cjs": "npm:string-width@4.2.4"`}},
		},
		{
			name: "remove includes peers",
			op:   planner.Op{Kind: planner.OpRemove, Package: "react"},
			not:  map[string][]string{"apps/web/package.json": {`"react"`}, "packages/ui/package.json": {`"react"`}},
		},
		{
			name: "replace",
			op:   planner.Op{Kind: planner.OpReplace, Package: "zod", With: "valibot", Spec: "^1.0.0"},
			want: map[string][]string{"apps/api/package.json": {`"valibot": "^1.0.0"`}, "apps/web/package.json": {`"valibot": "^1.0.0"`}},
			not:  map[string][]string{"apps/api/package.json": {`"zod"`}, "apps/web/package.json": {`"zod"`}},
		},
		{
			name: "align on the highest version in use",
			op:   planner.Op{Kind: planner.OpAlign, Package: "zod"},
			want: map[string][]string{"apps/web/package.json": {`"zod": "3.24.1"`}},
		},
		{
			name: "move to the catalog",
			op:   planner.Op{Kind: planner.OpCatalog, Package: "zod"},
			want: map[string][]string{
				pnpmWorkspaceFile:       {"  zod: 3.24.1\n"},
				"apps/api/package.json": {`"zod": "catalog:"`},
				"apps/web/package.json": {`"zod": "catalog:"`},
			},
		},
		{
			name: "workspace filter",
			op:   planner.Op{Kind: planner.OpUpdate, Package: "zod", Spec: "3.24.1", Workspaces: []string{"apps/web"}},
			want: map[string][]string{"apps/web/package.json": {`"zod": "3.24.1"`}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, g := fixture(t, pnpmFixture)
			changed, _, err := planner.Edit(Backend{}, s, g, tt.op)
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]bool{}
			for f := range tt.want {
				files[f] = true
			}
			for f := range tt.not {
				files[f] = true
			}
			if len(changed) != len(files) {
				t.Errorf("changed %v, want %v", slices.Sorted(maps.Keys(changed)), slices.Sorted(maps.Keys(files)))
			}
			for f, subs := range tt.want {
				for _, sub := range subs {
					if !strings.Contains(string(changed[f]), sub) {
						t.Errorf("%s misses %q:\n%s", f, sub, changed[f])
					}
				}
			}
			for f, subs := range tt.not {
				for _, sub := range subs {
					if strings.Contains(string(changed[f]), sub) {
						t.Errorf("%s still has %q:\n%s", f, sub, changed[f])
					}
				}
			}
		})
	}
}

func TestEditErrors(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		op   planner.Op
		want error
	}{
		{"local package", pnpmFixture, planner.Op{Kind: planner.OpUpdate, Package: "@fixture/ui", Spec: "1"}, planner.ErrInvalidOp},
		{"workspace on npm", npmFixture, planner.Op{Kind: planner.OpUpdate, Package: "@fixture/ui", Spec: "1"}, planner.ErrInvalidOp},
		{"replace with a workspace", npmFixture, planner.Op{Kind: planner.OpReplace, Package: "zod", With: "@fixture/ui", Spec: "1"}, planner.ErrInvalidOp},
		{"transitive only", pnpmFixture, planner.Op{Kind: planner.OpUpdate, Package: "js-tokens", Spec: "1"}, planner.ErrNotDeclared},
		{"already aligned", pnpmFixture, planner.Op{Kind: planner.OpUpdate, Package: "zod", Spec: "3.24.1", Workspaces: []string{"apps/api"}}, planner.ErrNoChange},
		{"unknown workspace", pnpmFixture, planner.Op{Kind: planner.OpRemove, Package: "zod", Workspaces: []string{"apps/nope"}}, planner.ErrInvalidOp},
		{"catalog on npm", npmFixture, planner.Op{Kind: planner.OpCatalog, Package: "typescript"}, planner.ErrInvalidOp},
		{"flag-like name", pnpmFixture, planner.Op{Kind: planner.OpRemove, Package: "-rf"}, planner.ErrInvalidOp},
		{"control character", pnpmFixture, planner.Op{Kind: planner.OpUpdate, Package: "zod", Spec: "1\n2"}, planner.ErrInvalidOp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, g := fixture(t, tt.dir)
			if _, _, err := planner.Edit(Backend{}, s, g, tt.op); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestValidPackageName(t *testing.T) {
	for name, want := range map[string]bool{
		"react": true, "@types/react": true, "lodash.merge": true,
		"": false, "-rf": false, ".bin": false, "@scope": false, "@/x": false,
		"a b": false, "a/b": false, "../x": false,
	} {
		if got := validPackageName(name); got != want {
			t.Errorf("validPackageName(%q) = %v", name, got)
		}
	}
}
