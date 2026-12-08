package changelog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/model"

	"github.com/Masterminds/semver/v3"
)

const keepAChangelog = `# Changelog

All notable changes.

## [Unreleased]
- wip

## [3.0.0] - 2026-01-02
### Breaking
- removed ` + "`foo`" + `

## [2.1.0] - 2025-12-01
### Added
- bar

## 2.0.1
- fix

## [2.0.0-beta.1]
- beta

## [2.0.0] - 2025-01-01
- old
`

const history = `4.2.0 / 2025-03-01
==================

  * add thing

4.1.1 / 2025-02-01
==================

  * fix
  * see 9.9.9 notes

4.1.0 / 2025-01-01
==================

  * first
`

func versions(ss []Section) string {
	var v []string
	for _, s := range ss {
		v = append(v, s.Version)
	}
	return strings.Join(v, ",")
}

func TestSections(t *testing.T) {
	got := Sections(keepAChangelog, "2.0.0", "3.0.0")
	if versions(got) != "3.0.0,2.1.0,2.0.1" {
		t.Fatalf("versions = %s", versions(got))
	}
	if !strings.Contains(got[0].Text, "removed `foo`") || strings.Contains(got[0].Text, "bar") {
		t.Errorf("3.0.0 section = %q", got[0].Text)
	}
	if !strings.Contains(got[0].Text, "### Breaking") {
		t.Errorf("sub-headings belong to the section: %q", got[0].Text)
	}

	if v := versions(Sections(history, "4.1.0", "4.2.0")); v != "4.2.0,4.1.1" {
		t.Errorf("setext versions = %s", v)
	}
	if v := versions(Sections(history, "", "4.1.1")); v != "4.1.1,4.1.0" {
		t.Errorf("no lower bound = %s", v)
	}
	if v := versions(Sections(keepAChangelog, "1.0.0", "2.0.0-beta.1")); v != "2.0.0-beta.1" {
		t.Errorf("pre-release target = %s", v)
	}
	if Sections(keepAChangelog, "x", "3.0.0") != nil || Sections(keepAChangelog, "", "latest") != nil {
		t.Error("invalid versions must give nothing")
	}
	fenced := "## 1.1.0\n```\n## 1.0.5\n```\nend\n## 1.0.0\n"
	if s := Sections(fenced, "1.0.0", "1.1.0"); len(s) != 1 || !strings.Contains(s[0].Text, "end") {
		t.Errorf("headings in code fences: %+v", s)
	}
	if v := versions(Sections("# pkg@1.2.0\n\n## Patch Changes\n- x\n\n# pkg@1.1.0\n", "1.1.0", "1.2.0")); v != "1.2.0" {
		t.Errorf("changesets = %s", v)
	}
}

func TestParseRepository(t *testing.T) {
	cases := map[string]string{
		`"github:o/r"`:                                  "o/r",
		`"o/r"`:                                         "o/r",
		`"https://github.com/o/r"`:                      "o/r",
		`"git+https://github.com/o/r.git"`:              "o/r",
		`"git://github.com/o/r.git#main"`:               "o/r",
		`"git@github.com:o/r.git"`:                      "o/r",
		`"git+ssh://git@github.com/o/r.git"`:            "o/r",
		`{"type":"git","url":"https://github.com/o/r"}`: "o/r",
		`"https://gitlab.com/o/r"`:                      "",
		`"https://github.com/o"`:                        "",
		`"https://github.com/o/r/tree/main"`:            "",
		`"https://github.com/../r"`:                     "",
		`"gitlab:o/r"`:                                  "",
		`42`:                                            "",
		`"https://github.com.evil.com/o/r"`:             "",
		`{"url":"https://github.com/o/r","directory":"packages/x"}`: "o/r",
	}
	for raw, want := range cases {
		r, ok := ParseRepository(json.RawMessage(raw))
		got := ""
		if ok {
			got = r.String()
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}
	r, _ := ParseRepository(json.RawMessage(`{"url":"github:o/r","directory":"packages/x/"}`))
	if r.Directory != "packages/x" {
		t.Errorf("directory = %q", r.Directory)
	}
	r, _ = ParseRepository(json.RawMessage(`{"url":"github:o/r","directory":"../x"}`))
	if r.Directory != "" {
		t.Errorf("unsafe directory kept: %q", r.Directory)
	}
}

func TestTagVersion(t *testing.T) {
	cases := []struct{ tag, pkg, want string }{
		{"v1.2.3", "x", "1.2.3"},
		{"1.2.3", "x", "1.2.3"},
		{"x@1.2.3", "x", "1.2.3"},
		{"@s/x@1.2.3", "@s/x", "1.2.3"},
		{"x-v1.2.3", "@s/x", "1.2.3"},
		{"y@1.2.3", "x", ""},
		{"react-dom@19.0.0", "react", ""},
		{"v2.0.0-rc.1", "x", "2.0.0-rc.1"},
		{"nightly", "x", ""},
	}
	for _, c := range cases {
		if got := tagVersion(c.tag, c.pkg); got != c.want {
			t.Errorf("tagVersion(%q, %q) = %q, want %q", c.tag, c.pkg, got, c.want)
		}
	}
}

func TestCollect(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/repos/o/r/releases":
			auth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"tag_name": "v3.0.0", "html_url": "https://github.com/o/r/releases/tag/v3.0.0", "body": "## Breaking\n- dropped node 18"},
				{"tag_name": "v2.5.0", "html_url": "u2", "body": "minor"},
				{"tag_name": "other@2.6.0", "html_url": "u3", "body": "not ours"},
				{"tag_name": "v2.7.0", "html_url": "u4", "body": "draft", "draft": true},
			})
		case "/raw/o/r/HEAD/packages/x/CHANGELOG.md":
			_, _ = w.Write([]byte("## 2.4.0\n- from repo\n## 2.3.0\n- older\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := NewFetcher("tok", nil)
	f.GitHubAPI, f.Raw = srv.URL+"/api/", srv.URL+"/raw/"
	repo := json.RawMessage(`{"url":"https://github.com/o/r","directory":"packages/x"}`)
	ctx := context.Background()

	// The tarball covers the target version: nothing else is read.
	pkg := &model.Published{Name: "x", Version: "3.0.0", Files: map[string]string{"CHANGELOG.md": "## 3.0.0\n- big\n## 2.9.0\n- mid\n## 2.3.0\n"}}
	res, err := f.Collect(ctx, pkg, "2.3.0", "3.0.0", repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Excerpts) != 2 || res.Excerpts[0].Source != SourcePackage || res.Excerpts[0].Location != "x@3.0.0/CHANGELOG.md" || auth != "" {
		t.Fatalf("tarball only: %+v (auth %q)", res, auth)
	}

	// No changelog in the tarball: releases, then the repository file.
	pkg.Files = map[string]string{"package.json": "{}"}
	res, err = f.Collect(ctx, pkg, "2.3.0", "3.0.0", repo)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range res.Excerpts {
		got = append(got, e.Version+":"+e.Source)
	}
	if strings.Join(got, ",") != "3.0.0:release,2.5.0:release" || auth != "Bearer tok" {
		t.Fatalf("releases: %v (auth %q)", got, auth)
	}

	// Releases do not cover the target: the repository changelog fills in.
	res, err = f.Collect(ctx, pkg, "2.3.0", "2.4.0", repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Excerpts) != 1 || res.Excerpts[0].Source != SourceRepository ||
		res.Excerpts[0].Location != "https://github.com/o/r/blob/HEAD/packages/x/CHANGELOG.md" {
		t.Fatalf("repository: %+v", res)
	}

	// Not on GitHub: a note, no error.
	res, err = f.Collect(ctx, pkg, "1.0.0", "2.0.0", json.RawMessage(`"https://gitlab.com/o/r"`))
	if err != nil || len(res.Notes) == 0 || len(res.Excerpts) != 0 {
		t.Fatalf("not GitHub: %+v %v", res, err)
	}
}

func TestBudget(t *testing.T) {
	got := map[string]Excerpt{}
	big := strings.Repeat("x", MaxExcerpt)
	for _, v := range []string{"1.0.1", "1.0.2", "1.0.3", "1.0.4", "1.0.5", "1.0.6", "1.0.7", "1.0.8", "1.1.0", "2.0.0"} {
		got[v] = Excerpt{Version: v, Text: big}
	}
	kept, omitted := budget(got)
	if len(kept) != MaxTotal/MaxExcerpt || omitted != 10-len(kept) {
		t.Fatalf("kept %d, omitted %d", len(kept), omitted)
	}
	if kept[0].Version != "2.0.0" || kept[1].Version != "1.1.0" {
		t.Errorf("majors and minors are kept first, newest first: %s, %s", kept[0].Version, kept[1].Version)
	}
	if cut("héllo", 2) != "h" || cut("ab\ncdefgh", 5) != "ab\ncd" || cut("abcdef\ngh", 8) != "abcdef" {
		t.Errorf("cut: %q %q %q", cut("héllo", 2), cut("ab\ncdefgh", 5), cut("abcdef\ngh", 8))
	}
}

func TestMissingMajors(t *testing.T) {
	got := map[string]Excerpt{"4.1.0": {}, "5.0.0": {}}
	missing := missingMajors(got, semver.MustParse("3.24.1"), semver.MustParse("6.2.0"))
	if strings.Join(missing, " ") != "4.0.0 6.0.0" {
		t.Fatalf("missing = %v", missing)
	}
	if m := missingMajors(got, semver.MustParse("4.0.0"), semver.MustParse("4.1.0")); m != nil {
		t.Fatalf("same major: %v", m)
	}
}

func TestIsFile(t *testing.T) {
	for name, want := range map[string]bool{
		"CHANGELOG.md": true, "changelog": true, "History.md": true, "CHANGES.txt": true, "RELEASES.md": true,
		"README.md": false, "changelog.js": false,
	} {
		if IsFile(name) != want {
			t.Errorf("IsFile(%q) = %v", name, !want)
		}
	}
}
