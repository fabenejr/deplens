// Package changelog finds what a package's authors wrote about the versions
// between two releases: sections of a changelog file, or GitHub release
// notes. Every excerpt keeps where it came from (ADR-0008).
package changelog

import (
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// Section is the part of a changelog about one version.
type Section struct {
	Version string
	Text    string
}

var (
	atxRE     = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	setext1RE = regexp.MustCompile(`^=+\s*$`)
	setext2RE = regexp.MustCompile(`^-+\s*$`)
	// A version in a heading: "1.2.3", "v1.2.3", "[1.2.3]", "pkg@1.2.3".
	headingVersionRE = regexp.MustCompile(`(?:^|[\s\[(@/v])v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z][0-9A-Za-z.-]*)?)(?:$|[\s\]),:/]|\.\s|\.$)`)
)

const maxHeading = 160

// headingVersion returns the version a heading line is about.
func headingVersion(text string) string {
	if len(text) > maxHeading {
		return ""
	}
	m := headingVersionRE.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return m[1]
}

type heading struct {
	line, level int
	version     string
}

// headings finds the lines of text that start a version's section. Setext
// headings ("1.2.0 / 2020-01-01" underlined with "===") are common in older
// History.md files.
func headings(lines []string) []heading {
	var out []heading
	fence := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		if m := atxRE.FindStringSubmatch(l); m != nil {
			if v := headingVersion(m[2]); v != "" {
				out = append(out, heading{line: i, level: len(m[1]), version: v})
			}
			continue
		}
		if i+1 < len(lines) && t != "" && !strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "*") {
			level := 0
			switch {
			case setext1RE.MatchString(lines[i+1]):
				level = 1
			case setext2RE.MatchString(lines[i+1]):
				level = 2
			}
			if level > 0 {
				if v := headingVersion(t); v != "" {
					out = append(out, heading{line: i, level: level, version: v})
				}
			}
		}
	}
	return out
}

// Sections returns the changelog sections of versions v with from < v <= to,
// in the order they appear. A section runs until the next version heading of
// the same or a higher level. Pre-releases are left out unless to is one.
func Sections(text, from, to string) []Section {
	lo, err1 := semver.StrictNewVersion(from)
	hi, err2 := semver.StrictNewVersion(to)
	if err2 != nil || from != "" && err1 != nil {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	hs := headings(lines)
	seen := map[string]bool{}
	var out []Section
	for i, h := range hs {
		v, err := semver.StrictNewVersion(h.version)
		if err != nil || !InRange(v, lo, hi) {
			continue
		}
		if seen[v.String()] {
			continue
		}
		end := len(lines)
		for _, next := range hs[i+1:] {
			if next.level <= h.level {
				end = next.line
				break
			}
		}
		body := strings.TrimSpace(strings.Join(lines[h.line:end], "\n"))
		if body == "" {
			continue
		}
		seen[v.String()] = true
		out = append(out, Section{Version: v.String(), Text: body})
	}
	return out
}

// InRange reports whether lo < v <= hi; a nil lo has no lower bound.
// Pre-releases count only when hi is one.
func InRange(v, lo, hi *semver.Version) bool {
	if v.Prerelease() != "" && hi.Prerelease() == "" {
		return false
	}
	if v.GreaterThan(hi) {
		return false
	}
	return lo == nil || v.GreaterThan(lo)
}
