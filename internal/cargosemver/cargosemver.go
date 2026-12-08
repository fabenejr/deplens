// Package cargosemver is how Cargo writes versions and version requirements.
// A bare requirement is a caret one: "1.2" means "^1.2".
package cargosemver

import (
	"strconv"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// Scheme implements model.Versions for Cargo.
type Scheme struct{}

// Compare orders versions semantically. Versions that differ only in build
// metadata, and anything that is not a version, are ordered as text.
func (Scheme) Compare(a, b string) int {
	va, errA := semver.StrictNewVersion(a)
	vb, errB := semver.StrictNewVersion(b)
	switch {
	case errA == nil && errB == nil:
		if c := va.Compare(vb); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// Release implements model.Versions: Cargo.lock records published versions
// as they are, build metadata included.
func (Scheme) Release(v string) string {
	if _, err := semver.StrictNewVersion(v); err != nil {
		return ""
	}
	return v
}

// Satisfies implements model.Versions for a Cargo requirement: comparators
// separated by commas, all of which must hold. As in Cargo, a pre-release
// version matches only when a comparator names a pre-release of the same
// major.minor.patch. A requirement it cannot read counts as satisfied.
func (Scheme) Satisfies(rng, version string) bool {
	v, err := semver.StrictNewVersion(version)
	if err != nil || strings.TrimSpace(rng) == "" {
		return true
	}
	var comparators []comparator
	for _, part := range strings.Split(rng, ",") {
		c, ok := parse(part)
		if !ok {
			return true
		}
		comparators = append(comparators, c)
	}
	namesPre := false
	for _, c := range comparators {
		if !c.matches(v) {
			return false
		}
		namesPre = namesPre || c.pre != "" && c.n == 3 &&
			c.num == [3]uint64{v.Major(), v.Minor(), v.Patch()}
	}
	return v.Prerelease() == "" || namesPre
}

type comparator struct {
	op  string    // "=", ">", ">=", "<", "<=", "~", "^"; "*" for wildcards
	num [3]uint64 // major, minor, patch
	n   int       // how many of num were written
	pre string
}

func parse(s string) (comparator, bool) {
	s = strings.TrimSpace(s)
	c := comparator{op: "^"}
	explicit := false
	for _, op := range []string{">=", "<=", "=", ">", "<", "~", "^"} {
		if rest, ok := strings.CutPrefix(s, op); ok {
			c.op, s, explicit = op, strings.TrimSpace(rest), true
			break
		}
	}
	if s == "*" || s == "x" || s == "X" {
		c.op = "*"
		return c, !explicit
	}
	s, _, _ = strings.Cut(s, "+") // build metadata never matters
	s, c.pre, _ = strings.Cut(s, "-")
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return c, false
	}
	for i, p := range parts {
		if p == "*" || p == "x" || p == "X" {
			if i == 0 || c.pre != "" {
				return c, false
			}
			if !explicit {
				c.op = "*"
			}
			for _, rest := range parts[i:] {
				if rest != p {
					return c, false
				}
			}
			break
		}
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return c, false
		}
		c.num[i], c.n = n, i+1
	}
	return c, c.pre == "" || c.n == 3
}

func (c comparator) matches(v *semver.Version) bool {
	got := [3]uint64{v.Major(), v.Minor(), v.Patch()}
	switch c.op {
	case "*", "=":
		return c.sameParts(got, c.n) && (c.op == "*" || v.Prerelease() == c.pre)
	case ">":
		return c.order(got, v.Prerelease()) > 0
	case ">=":
		return c.sameParts(got, c.n) && v.Prerelease() == c.pre || c.order(got, v.Prerelease()) > 0
	case "<":
		return c.order(got, v.Prerelease()) < 0
	case "<=":
		return c.sameParts(got, c.n) && v.Prerelease() == c.pre || c.order(got, v.Prerelease()) < 0
	case "~":
		// "~1" allows any minor of 1; "~1.2" and "~1.2.3" only 1.2.x.
		return c.sameParts(got, min(c.n, 2)) && c.atLeast(got, v.Prerelease())
	default: // "^": nothing left of the first non-zero part may change
		fixed := 1
		for fixed < c.n && c.num[fixed-1] == 0 {
			fixed++
		}
		return c.sameParts(got, fixed) && c.atLeast(got, v.Prerelease())
	}
}

// sameParts reports whether the first n written parts equal those of got.
func (c comparator) sameParts(got [3]uint64, n int) bool {
	for i := range min(n, c.n) {
		if got[i] != c.num[i] {
			return false
		}
	}
	return true
}

// order compares a version with the written parts of c; parts left out make
// no difference, so ">1.2" does not match 1.2.9.
func (c comparator) order(got [3]uint64, pre string) int {
	for i := range c.n {
		if got[i] != c.num[i] {
			if got[i] > c.num[i] {
				return 1
			}
			return -1
		}
	}
	if c.n < 3 {
		return 0
	}
	return comparePre(pre, c.pre)
}

// atLeast reports whether the version is not below c, missing parts being 0.
func (c comparator) atLeast(got [3]uint64, pre string) bool {
	for i := range c.n {
		if got[i] != c.num[i] {
			return got[i] > c.num[i]
		}
	}
	return c.n < 3 || comparePre(pre, c.pre) >= 0
}

// comparePre orders pre-release tags; no tag is the release, above them all.
func comparePre(a, b string) int {
	va, errA := semver.StrictNewVersion(withPre(a))
	vb, errB := semver.StrictNewVersion(withPre(b))
	if errA != nil || errB != nil {
		return strings.Compare(a, b)
	}
	return va.Compare(vb)
}

func withPre(pre string) string {
	if pre == "" {
		return "0.0.0"
	}
	return "0.0.0-" + pre
}
