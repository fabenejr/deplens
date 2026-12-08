package changelog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Masterminds/semver/v3"

	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/model"
)

// Where an excerpt comes from.
const (
	SourcePackage    = "package"    // a changelog file in the published tarball
	SourceRelease    = "release"    // a GitHub release
	SourceRepository = "repository" // the changelog file on the default branch
)

// Excerpt is what the authors wrote about one version.
type Excerpt struct {
	// ID is a short handle the AI must cite ("E1"); set by the caller.
	ID      string `json:"id,omitempty"`
	Version string `json:"version"`
	Source  string `json:"source"`
	// Location is a URL, or "name@version/FILE" for a file in the tarball.
	Location  string `json:"location"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Budgets keep the evidence small enough to read and to send.
const (
	MaxExcerpt = 4000
	MaxTotal   = 24000
)

// Result is what Collect found, and what it could not read.
type Result struct {
	Excerpts []Excerpt `json:"excerpts"`
	// Omitted counts versions in the range left out to stay within budget.
	Omitted int `json:"omitted,omitempty"`
	// MissingMajors are the major releases in the range with no entry.
	MissingMajors []string `json:"missingMajors,omitempty"`
	Notes         []string `json:"notes,omitempty"`
}

// Fetcher reads GitHub releases and repository changelogs. A token is
// optional and only raises GitHub's rate limit.
type Fetcher struct {
	HTTP      *http.Client
	GitHubAPI string // base URL with a trailing slash
	Raw       string // raw file host with a trailing slash
	Token     string
	Cache     *cache.Dir
}

// NewFetcher returns a Fetcher for github.com.
func NewFetcher(token string, c *cache.Dir) *Fetcher {
	return &Fetcher{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		GitHubAPI: "https://api.github.com/",
		Raw:       "https://raw.githubusercontent.com/",
		Token:     token,
		Cache:     c,
	}
}

// remoteTTL is how long releases and repository changelogs stay cached.
const remoteTTL = 12 * time.Hour

// Collect gathers excerpts for the versions v with from < v <= to of pkg.
// Sources are read in order (ADR-0008): changelog files in the published
// tarball of to, GitHub releases, the repository's CHANGELOG.md. A later
// source only fills versions the earlier ones did not cover, and is skipped
// once to is covered. Failures become notes; only a cancelled context is an
// error. A nil Fetcher reads only the tarball.
func (f *Fetcher) Collect(ctx context.Context, pkg *model.Published, from, to string, repository json.RawMessage) (*Result, error) {
	hi, err := semver.StrictNewVersion(to)
	if err != nil {
		return nil, fmt.Errorf("%q is not a version", to)
	}
	var lo *semver.Version
	if from != "" {
		if lo, err = semver.StrictNewVersion(from); err != nil {
			return nil, fmt.Errorf("%q is not a version", from)
		}
	}
	res := &Result{}
	got := map[string]Excerpt{}
	add := func(source, location, version, text string) {
		v, err := semver.StrictNewVersion(version)
		if err != nil || !InRange(v, lo, hi) || strings.TrimSpace(text) == "" {
			return
		}
		if _, ok := got[v.String()]; ok {
			return
		}
		e := Excerpt{Version: v.String(), Source: source, Location: location, Text: strings.TrimSpace(text)}
		if len(e.Text) > MaxExcerpt {
			e.Text, e.Truncated = cut(e.Text, MaxExcerpt), true
		}
		got[v.String()] = e
	}
	covered := func() bool { _, ok := got[hi.String()]; return ok }

	if pkg != nil {
		for _, name := range sortedFiles(pkg.Files) {
			if strings.Contains(name, "/") || !IsFile(name) {
				continue
			}
			for _, s := range Sections(pkg.Files[name], from, to) {
				add(SourcePackage, pkg.Name+"@"+pkg.Version+"/"+name, s.Version, s.Text)
			}
		}
	}

	repo, isGitHub := ParseRepository(repository)
	switch {
	case covered(), f == nil: // a nil Fetcher reads only the tarball
	case !isGitHub:
		res.Notes = append(res.Notes, "the package does not name a GitHub repository, so only its own files were read")
	default:
		name := ""
		if pkg != nil {
			name = pkg.Name
		}
		rels, err := f.releases(ctx, repo, name, lo)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			res.Notes = append(res.Notes, "GitHub releases of "+repo.String()+": "+err.Error())
		}
		for _, r := range rels {
			if r.Draft {
				continue
			}
			if v := tagVersion(r.Tag, name); v != "" {
				add(SourceRelease, r.URL, v, r.Body)
			}
		}
		if !covered() {
			text, loc, err := f.repoChangelog(ctx, repo)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			switch {
			case err != nil:
				res.Notes = append(res.Notes, "CHANGELOG.md of "+repo.String()+": "+err.Error())
			default:
				for _, s := range Sections(text, from, to) {
					add(SourceRepository, loc, s.Version, s.Text)
				}
			}
		}
	}
	res.Excerpts, res.Omitted = budget(got)
	res.MissingMajors = missingMajors(got, lo, hi)
	if len(res.Excerpts) == 0 {
		res.Notes = append(res.Notes, "no changelog entries were found for these versions")
	}
	return res, nil
}

// maxMissing bounds the list when versions jump far, as in date versioning.
const maxMissing = 5

// missingMajors lists the X.0.0 releases between lo and hi that no source
// described: usually the entries that matter most.
func missingMajors(got map[string]Excerpt, lo, hi *semver.Version) []string {
	if lo == nil {
		return nil
	}
	var out []string
	for m := lo.Major() + 1; m <= hi.Major() && len(out) < maxMissing; m++ {
		v := fmt.Sprintf("%d.0.0", m)
		if m == hi.Major() && hi.Prerelease() != "" {
			break
		}
		if _, ok := got[v]; !ok {
			out = append(out, v)
		}
	}
	return out
}

// budget keeps excerpts within MaxTotal, preferring major, then minor
// releases, then newer ones, and returns them newest first.
func budget(got map[string]Excerpt) ([]Excerpt, int) {
	type item struct {
		v *semver.Version
		e Excerpt
	}
	items := make([]item, 0, len(got))
	for _, e := range got {
		items = append(items, item{semver.MustParse(e.Version), e})
	}
	rank := func(v *semver.Version) int {
		switch {
		case v.Minor() == 0 && v.Patch() == 0:
			return 0
		case v.Patch() == 0:
			return 1
		}
		return 2
	}
	sort.Slice(items, func(i, j int) bool {
		if ri, rj := rank(items[i].v), rank(items[j].v); ri != rj {
			return ri < rj
		}
		return items[i].v.GreaterThan(items[j].v)
	})
	total, omitted := 0, 0
	var kept []item
	for _, it := range items {
		if total+len(it.e.Text) > MaxTotal {
			omitted++
			continue
		}
		total += len(it.e.Text)
		kept = append(kept, it)
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].v.GreaterThan(kept[j].v) })
	out := make([]Excerpt, len(kept))
	for i, it := range kept {
		out[i] = it.e
	}
	return out, omitted
}

// cut shortens s to at most n bytes at a line or rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	if i := strings.LastIndexByte(s, '\n'); i > n/2 {
		return s[:i]
	}
	for i := 0; i < utf8.UTFMax && !utf8.ValidString(s); i++ {
		s = s[:len(s)-1]
	}
	return s
}

func sortedFiles(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Repo is a GitHub repository, with the package's directory in a monorepo.
type Repo struct {
	Owner, Name, Directory string
}

func (r Repo) String() string { return r.Owner + "/" + r.Name }

var (
	segmentRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	shorthandRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// ParseRepository reads package.json's "repository" (a string or an object
// with "url" and "directory") and returns it when it is on github.com.
func ParseRepository(raw json.RawMessage) (Repo, bool) {
	var s string
	var dir string
	if json.Unmarshal(raw, &s) != nil {
		var o struct {
			URL       string `json:"url"`
			Directory string `json:"directory"`
		}
		if json.Unmarshal(raw, &o) != nil {
			return Repo{}, false
		}
		s, dir = o.URL, o.Directory
	}
	s = strings.TrimSpace(s)
	s, _, _ = strings.Cut(s, "#")
	s = strings.TrimPrefix(s, "git+")
	var p string
	switch {
	case strings.HasPrefix(s, "github:"):
		p = strings.TrimPrefix(s, "github:")
	case shorthandRE.MatchString(s):
		p = s
	case strings.HasPrefix(s, "git@github.com:"):
		p = strings.TrimPrefix(s, "git@github.com:")
	default:
		u, err := url.Parse(s)
		if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
			return Repo{}, false
		}
		p = u.Path
	}
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	owner, name, ok := strings.Cut(p, "/")
	if !ok || strings.Contains(name, "/") || !validSegment(owner) || !validSegment(name) {
		return Repo{}, false
	}
	r := Repo{Owner: owner, Name: name}
	if d := strings.Trim(strings.ReplaceAll(dir, `\`, "/"), "/"); d != "" {
		if c := path.Clean(d); c == d && !strings.HasPrefix(c, "..") && len(c) < 200 {
			r.Directory = c
		}
	}
	return r, true
}

func validSegment(s string) bool { return segmentRE.MatchString(s) && s != "." && s != ".." }

var tagRE = regexp.MustCompile(`^(.*?)v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z][0-9A-Za-z.-]*)?)$`)

// tagVersion returns the version a release tag is for, or "" when the tag
// belongs to another package of a monorepo ("other@1.2.3").
func tagVersion(tag, pkg string) string {
	m := tagRE.FindStringSubmatch(strings.TrimSpace(tag))
	if m == nil {
		return ""
	}
	prefix := strings.TrimRight(m[1], "@-_/ ")
	if prefix == "" || prefix == "v" || pkg == "" {
		return m[2]
	}
	short := pkg
	if _, n, ok := strings.Cut(pkg, "/"); ok && strings.HasPrefix(pkg, "@") {
		short = n
	}
	prefix = strings.TrimSuffix(prefix, "v")
	prefix = strings.TrimRight(prefix, "@-_/ ")
	if prefix == pkg || prefix == short || strings.HasSuffix(prefix, "/"+short) {
		return m[2]
	}
	return ""
}

type release struct {
	Tag   string `json:"tag_name"`
	URL   string `json:"html_url"`
	Body  string `json:"body"`
	Draft bool   `json:"draft"`
}

// maxReleasePages bounds how far back releases are read (100 per page).
const maxReleasePages = 5

// releases reads the repository's releases, newest first, page by page
// until one reaches a version at or below lo (the range is then covered).
func (f *Fetcher) releases(ctx context.Context, r Repo, pkg string, lo *semver.Version) ([]release, error) {
	key := r.String()
	if lo != nil {
		key += "@" + lo.String()
	}
	var rels []release
	if f.Cache.Get("releases", key, remoteTTL, &rels) {
		return rels, nil
	}
	for page := 1; page <= maxReleasePages; page++ {
		u := fmt.Sprintf("%srepos/%s/%s/releases?per_page=100&page=%d", f.GitHubAPI, url.PathEscape(r.Owner), url.PathEscape(r.Name), page)
		b, err := f.get(ctx, u, "application/vnd.github+json", true)
		if err != nil {
			if len(rels) > 0 {
				break // keep what was read
			}
			return nil, err
		}
		var batch []release
		if err := json.Unmarshal(b, &batch); err != nil {
			return nil, fmt.Errorf("reading releases: %w", err)
		}
		rels = append(rels, batch...)
		if len(batch) < 100 || lo == nil || reaches(batch, pkg, lo) {
			break
		}
	}
	_ = f.Cache.Put("releases", key, rels)
	return rels, nil
}

// reaches reports whether a page has a release of pkg at or below lo.
func reaches(batch []release, pkg string, lo *semver.Version) bool {
	for _, r := range batch {
		if v, err := semver.StrictNewVersion(tagVersion(r.Tag, pkg)); err == nil && !v.GreaterThan(lo) {
			return true
		}
	}
	return false
}

func (f *Fetcher) repoChangelog(ctx context.Context, r Repo) (text, location string, err error) {
	rel := "CHANGELOG.md"
	if r.Directory != "" {
		rel = r.Directory + "/" + rel
	}
	location = "https://github.com/" + r.String() + "/blob/HEAD/" + rel
	if f.Cache.Get("repo-changelog", r.String()+"/"+rel, remoteTTL, &text) {
		return text, location, nil
	}
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	u := f.Raw + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Name) + "/HEAD/" + strings.Join(parts, "/")
	b, err := f.get(ctx, u, "text/plain", false)
	if err != nil {
		return "", location, err
	}
	text = string(b)
	_ = f.Cache.Put("repo-changelog", r.String()+"/"+rel, text)
	return text, location, nil
}

const maxRemote = 8 << 20

var errNotFound = errors.New("not found")

func (f *Fetcher) get(ctx context.Context, u, accept string, api bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "deplens")
	if api {
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if f.Token != "" {
			req.Header.Set("Authorization", "Bearer "+f.Token)
		}
	}
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	case api && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests):
		return nil, errors.New("GitHub's rate limit was reached; set GITHUB_TOKEN to raise it")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxRemote+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxRemote {
		return nil, fmt.Errorf("larger than %d MiB", maxRemote>>20)
	}
	return b, nil
}

// IsFile reports whether a top-level file name looks like a changelog.
func IsFile(name string) bool {
	l := strings.ToLower(name)
	stem := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(l, ".md"), ".markdown"), ".txt")
	switch stem {
	case "changelog", "changes", "history", "releases", "release-notes", "release_notes":
		return true
	}
	return false
}
