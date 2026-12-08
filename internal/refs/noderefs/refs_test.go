package noderefs

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner/javascript"
)

// The pnpm fixture has source files in each workspace, a tsconfig with a
// "@/*" alias that extends a base config with "@shared/*", an undeclared but
// hoisted import (clsx in apps/web), an import of a package that is not
// installed at all (left-pad), a root-only dev dependency (typescript) and
// "server-only", which Next.js provides.
const fixture = "../../lockfile/pnpm/testdata/workspace"

func buildFixture(t *testing.T) *refs.Index {
	t.Helper()
	g, err := pnpm.Adapter{}.Load(fixture)
	if err != nil {
		t.Fatal(err)
	}
	files, err := javascript.ScanDir(fixture, javascript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return Build(g, fixture, files)
}

func TestBuildResolvesThroughDeclaredDependencies(t *testing.T) {
	idx := buildFixture(t)
	var got []string
	for _, r := range idx.Refs {
		s := fmt.Sprintf("%s:%d %s -> %s", r.File, r.Line, r.Package, r.Target)
		if r.ViaRoot {
			s += " (root)"
		}
		got = append(got, s)
	}
	want := []string{
		"apps/api/src/server.js:1 express -> express@4.21.2",
		"apps/api/src/server.js:2 zod -> zod@3.24.1",
		"apps/api/src/server.js:6 string-width-cjs -> string-width@4.2.3",
		"apps/web/src/lib/cn.ts:1 server-only -> next@15.3.0(react-dom@19.1.0(react@19.1.0))(react@19.1.0)",
		"apps/web/src/page.tsx:1 react -> react@19.1.0",
		"apps/web/src/page.tsx:2 react -> react@19.1.0",
		"apps/web/src/page.tsx:3 zod -> zod@3.23.8",
		"apps/web/src/page.tsx:4 @fixture/ui -> ws:packages/ui",
		"apps/web/src/page.tsx:7 clsx -> ",
		"apps/web/src/page.tsx:8 typescript -> typescript@5.6.3 (root)",
		"apps/web/src/page.tsx:9 left-pad -> ",
		"apps/web/src/page.tsx:10 next -> next@15.3.0(react-dom@19.1.0(react@19.1.0))(react@19.1.0)",
		"packages/ui/src/index.tsx:1 react -> react@19.1.0",
		"packages/ui/src/index.tsx:2 clsx -> clsx@2.1.1",
		"scripts/check.mjs:1 typescript -> typescript@5.6.3",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("refs:\n got: %s\nwant: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
	if idx.Files != 5 {
		t.Errorf("Files = %d, want 5", idx.Files)
	}
}

func TestBuildUndeclared(t *testing.T) {
	idx := buildFixture(t)
	var got []string
	for _, u := range idx.Undeclared {
		got = append(got, fmt.Sprintf("%s %s installed=%v files=%d first=%s:%d", u.Workspace, u.Package, u.Installed, u.Files, u.First.File, u.First.Line))
	}
	want := []string{
		"ws:apps/web clsx installed=true files=1 first=apps/web/src/page.tsx:7",
		"ws:apps/web left-pad installed=false files=1 first=apps/web/src/page.tsx:9",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("undeclared:\n got: %q\nwant: %q", got, want)
	}
}

func TestTo(t *testing.T) {
	idx := buildFixture(t)
	found := idx.To("zod@3.23.8", "zod@3.24.1")
	var files []string
	for _, r := range found {
		files = append(files, r.File)
	}
	if !sort.StringsAreSorted(files) || len(files) != 2 {
		t.Errorf("To(zod) files = %v", files)
	}
	if r := idx.To("next@15.3.0(react-dom@19.1.0(react@19.1.0))(react@19.1.0)"); len(r) != 2 || r[1].Kind != "reexport" || !reflect.DeepEqual(r[1].Symbols, []string{"default"}) {
		t.Errorf("To(next) = %+v", r)
	}
}

func TestStripJSONC(t *testing.T) {
	in := `{
  // line comment with "quotes"
  "a": "keeps // and /* inside strings",  /* block
  comment */ "b": [1, 2,],
  "c": {"d": "e\"",},
}`
	want := `{"a":"keeps // and /* inside strings","b":[1,2],"c":{"d":"e\""}}`
	got := strings.Join(strings.Fields(string(stripJSONC([]byte(in)))), "")
	if got != strings.ReplaceAll(want, " ", "") {
		t.Errorf("stripJSONC = %s", got)
	}
}

func TestTypesPackage(t *testing.T) {
	for in, want := range map[string]string{"node": "@types/node", "@babel/core": "@types/babel__core"} {
		if got := typesPackage(in); got != want {
			t.Errorf("typesPackage(%q) = %q, want %q", in, got, want)
		}
	}
}
