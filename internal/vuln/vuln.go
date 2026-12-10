// Package vuln finds known vulnerabilities in installed packages (ADR-0027).
//
// A Source checks a list of package names and versions. OSV.dev is the
// default and needs no account; Snyk is used when the user asks for it and
// has its CLI signed in. Only names and versions leave the machine, never
// source code.
package vuln

import (
	"context"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Severity ranks an advisory.
type Severity string

// Severities, from worst to unknown.
const (
	Critical Severity = "critical"
	High     Severity = "high"
	Medium   Severity = "medium"
	Low      Severity = "low"
	Unknown  Severity = "unknown"
)

// Rank orders severities: higher is worse.
func (s Severity) Rank() int {
	switch s {
	case Critical:
		return 4
	case High:
		return 3
	case Medium:
		return 2
	case Low:
		return 1
	}
	return 0
}

// Worst returns the worse of a and b.
func Worst(a, b Severity) Severity {
	if b.Rank() > a.Rank() {
		return b
	}
	if a == "" {
		return Unknown
	}
	return a
}

// Package is one installed name@version.
type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Range is a span of affected versions. Introduced "" or "0" means from the
// first version; Fixed "" means not fixed. LastAffected, when set, closes the
// range inclusively instead of Fixed.
type Range struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"lastAffected,omitempty"`
}

// Advisory is one published vulnerability.
type Advisory struct {
	// ID is the source's own identifier (GHSA-..., PYSEC-..., SNYK-...).
	ID string `json:"id"`
	// Aliases are the other identifiers of the same issue (CVE-..., GHSA-...).
	Aliases  []string `json:"aliases"`
	Severity Severity `json:"severity"`
	Summary  string   `json:"summary"`
	// Details is the advisory text, shortened.
	Details string `json:"details,omitempty"`
	// Fixed is the first version above the installed one that fixes it;
	// empty when none is known.
	Fixed string `json:"fixed,omitempty"`
	URL   string `json:"url"`
	// Ranges are the affected versions of this package, when the source
	// gives them; they say whether another version is affected too.
	Ranges []Range `json:"ranges,omitempty"`
	// Versions lists affected versions one by one, when the source does.
	Versions []string `json:"versions,omitempty"`
	// FixedIn lists the fixed versions of a source that gives no ranges, one
	// per release line.
	FixedIn []string `json:"fixedIn,omitempty"`
}

// Finding is an installed package with the advisories that affect it.
type Finding struct {
	Package    Package    `json:"package"`
	Advisories []Advisory `json:"advisories"`
}

// Status says how far a check got.
type Status string

// Statuses of a Report.
const (
	// StatusOK means every package was checked.
	StatusOK Status = "ok"
	// StatusPartial means some packages could not be checked, or were only
	// answered from an expired cache.
	StatusPartial Status = "partial"
	// StatusOffline means the source could not be reached and nothing was
	// cached: no package was checked.
	StatusOffline Status = "offline"
	// StatusError means the source failed for another reason.
	StatusError Status = "error"
)

// Report is the outcome of one check.
type Report struct {
	Source   string    `json:"source"`
	Status   Status    `json:"status"`
	Error    string    `json:"error,omitempty"`
	Findings []Finding `json:"findings"`
	// Checked and Unchecked count distinct packages.
	Checked   int `json:"checked"`
	Unchecked int `json:"unchecked"`
	// Stale counts the checked packages answered from an expired cache
	// because the source could not be reached.
	Stale int `json:"stale,omitempty"`
}

// Request is what a source checks.
type Request struct {
	// Root is the repository; only a source that runs a local tool uses it.
	Root string
	// Ecosystem is the ecosystem's deplens id: node, python or rust.
	Ecosystem string
	Packages  []Package
	// Compare orders two versions of the ecosystem.
	Compare func(a, b string) int
}

// Source checks packages against a vulnerability database.
type Source interface {
	// Name is the source's id: osv or snyk.
	Name() string
	Check(ctx context.Context, req Request) (*Report, error)
}

// osvEcosystems maps deplens ecosystems to OSV's names.
var osvEcosystems = map[string]string{"node": "npm", "python": "PyPI", "rust": "crates.io"}

// Supports reports whether vulnerabilities can be looked up for ecosystem.
func Supports(ecosystem string) bool { return osvEcosystems[ecosystem] != "" }

// Affects reports whether version is inside one of a's ranges or versions.
// known is false when a carries neither, so only the source can tell.
func (a Advisory) Affects(version string, compare func(a, b string) int) (affected, known bool) {
	for _, v := range a.Versions {
		if v == version {
			return true, true
		}
	}
	for _, r := range a.Ranges {
		if r.Introduced != "" && r.Introduced != "0" && compare(version, r.Introduced) < 0 {
			continue
		}
		if r.Fixed != "" && compare(version, r.Fixed) >= 0 {
			continue
		}
		if r.LastAffected != "" && compare(version, r.LastAffected) > 0 {
			continue
		}
		return true, true
	}
	return false, len(a.Ranges) > 0 || len(a.Versions) > 0
}

// FixedAt says whether version is free of a. known is false when that cannot
// be told: without ranges, a version between two fixes may belong to a release
// line that was fixed later.
func (a Advisory) FixedAt(version string, compare func(a, b string) int) (fixed, known bool) {
	if affected, ok := a.Affects(version, compare); ok {
		return !affected, true
	}
	if a.Fixed == "" {
		return false, false
	}
	if compare(version, a.Fixed) < 0 {
		return false, true
	}
	for _, f := range a.FixedIn {
		if compare(version, f) < 0 {
			return false, false
		}
	}
	return true, true
}

// CommonFix is the lowest known fixed version above version that is free of
// every advisory with a fix, or "" when none of the known ones is.
func CommonFix(as []Advisory, version string, compare func(a, b string) int) string {
	var candidates []string
	for _, a := range as {
		candidates = append(append(candidates, a.Fixed), a.FixedIn...)
		for _, r := range a.Ranges {
			candidates = append(candidates, r.Fixed)
		}
	}
	candidates = slices.DeleteFunc(candidates, func(c string) bool { return c == "" || compare(c, version) <= 0 })
	slices.SortFunc(candidates, compare)
	for _, c := range candidates {
		if !slices.ContainsFunc(as, func(a Advisory) bool {
			fixed, known := a.FixedAt(c, compare)
			return a.Fixed != "" && (!fixed || !known)
		}) {
			return c
		}
	}
	return ""
}

// FixedAbove is the lowest fixed version above version among ranges, or "".
func FixedAbove(ranges []Range, version string, compare func(a, b string) int) string {
	best := ""
	for _, r := range ranges {
		if r.Fixed == "" || compare(r.Fixed, version) <= 0 {
			continue
		}
		if best == "" || compare(r.Fixed, best) < 0 {
			best = r.Fixed
		}
	}
	return best
}

// sortFindings orders findings by name then version, and advisories by
// severity then id, so reports are stable.
func sortFindings(fs []Finding, compare func(a, b string) int) {
	for i := range fs {
		fs[i].Advisories = mergeAliases(fs[i].Advisories, compare)
	}
	for _, f := range fs {
		sort.Slice(f.Advisories, func(i, j int) bool {
			a, b := f.Advisories[i], f.Advisories[j]
			if a.Severity.Rank() != b.Severity.Rank() {
				return a.Severity.Rank() > b.Severity.Rank()
			}
			return a.ID < b.ID
		})
	}
	sort.Slice(fs, func(i, j int) bool {
		if fs[i].Package.Name != fs[j].Package.Name {
			return fs[i].Package.Name < fs[j].Package.Name
		}
		return compare(fs[i].Package.Version, fs[j].Package.Version) < 0
	})
}

// mergeAliases keeps one advisory per issue: databases publish the same
// issue under several ids that name each other as aliases. The worse
// severity and the higher fix win; ids are kept as aliases.
func mergeAliases(as []Advisory, compare func(a, b string) int) []Advisory {
	out := make([]Advisory, 0, len(as))
	for _, a := range as {
		merged := false
		for i := range out {
			if !sameIssue(out[i], a) {
				continue
			}
			o := &out[i]
			if a.Severity.Rank() > o.Severity.Rank() {
				o.Severity = a.Severity
			}
			if a.Fixed != "" && (o.Fixed == "" || compare(a.Fixed, o.Fixed) > 0) {
				o.Fixed = a.Fixed
			}
			o.Ranges = append(o.Ranges, a.Ranges...)
			o.Versions = append(o.Versions, a.Versions...)
			o.FixedIn = append(o.FixedIn, a.FixedIn...)
			o.Aliases = aliasIDs(o.ID, append(append(o.Aliases, a.ID), a.Aliases...))
			merged = true
			break
		}
		if !merged {
			out = append(out, a)
		}
	}
	return out
}

func sameIssue(a, b Advisory) bool {
	if a.ID == b.ID {
		return true
	}
	for _, x := range a.Aliases {
		if x == b.ID {
			return true
		}
	}
	for _, x := range b.Aliases {
		if x == a.ID {
			return true
		}
	}
	return false
}

// dedupe removes repeated and empty packages.
func dedupe(pkgs []Package) []Package {
	seen := map[Package]bool{}
	out := make([]Package, 0, len(pkgs))
	for _, p := range pkgs {
		if p.Name == "" || p.Version == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// maxDetails bounds the advisory text kept, so reports and AI payloads stay
// small.
const maxDetails = 1500

// shorten trims s to at most n bytes on a rune boundary.
func shorten(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return strings.TrimSpace(cut) + "…"
}

// aliasIDs keeps the CVE and GHSA ids among ids, without id itself.
func aliasIDs(id string, ids []string) []string {
	out := []string{}
	seen := map[string]bool{id: true}
	for _, a := range ids {
		a = strings.TrimSpace(a)
		if a == "" || seen[a] {
			continue
		}
		if strings.HasPrefix(a, "CVE-") || strings.HasPrefix(a, "GHSA-") {
			seen[a] = true
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}
