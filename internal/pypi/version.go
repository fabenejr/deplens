// Package pypi is how Python packaging writes versions, version specifiers
// (PEP 440) and package names (PEP 503).
package pypi

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Scheme implements model.Versions for Python packages.
type Scheme struct{}

// Compare orders versions as PEP 440 does, and anything that is not a
// version lexically after them.
func (Scheme) Compare(a, b string) int {
	va, okA := parse(a)
	vb, okB := parse(b)
	switch {
	case okA && okB:
		return va.compare(vb)
	case okA:
		return -1
	case okB:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// Satisfies reports whether version matches the specifier set rng
// (">=1.4,<2"). A specifier or version it cannot read counts as satisfied.
// Pre-releases are not left out: the version asked about is installed.
func (Scheme) Satisfies(rng, version string) bool {
	rng = strings.TrimSpace(rng)
	if rng == "" || rng == "*" {
		return true
	}
	v, ok := parse(version)
	result := true
	for _, clause := range strings.Split(rng, ",") {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		// "===" compares text, so it also applies to non-versions.
		if want, arbitrary := strings.CutPrefix(clause, "==="); arbitrary {
			result = result && strings.EqualFold(strings.TrimSpace(want), strings.TrimSpace(version))
			continue
		}
		match, readable := matches(v, clause)
		if !readable || !ok {
			return true
		}
		result = result && match
	}
	return result
}

// Release returns v when it is a version, and "" otherwise.
func (Scheme) Release(v string) string {
	if _, ok := parse(v); ok {
		return v
	}
	return ""
}

// matches applies one clause to v. readable is false for a clause PEP 440
// does not define.
func matches(v version, clause string) (match, readable bool) {
	var op string
	for _, o := range []string{"~=", "==", "!=", "<=", ">=", "<", ">"} {
		if strings.HasPrefix(clause, o) {
			op = o
			break
		}
	}
	if op == "" {
		return false, false
	}
	text := strings.TrimSpace(clause[len(op):])
	text, wildcard := strings.CutSuffix(text, ".*")
	want, ok := parse(text)
	if !ok {
		return false, false
	}
	if wildcard {
		if (op != "==" && op != "!=") || want.pre != nil || want.post != nil || want.dev != nil || want.local != nil {
			return false, false
		}
		return v.hasPrefix(want.epoch, want.release) == (op == "=="), true
	}
	if want.local != nil && op != "==" && op != "!=" {
		return false, false
	}
	// Without a local label in the clause, the one of v does not count.
	public := v
	if want.local == nil {
		public.local = nil
	}
	c := public.compare(want)
	switch op {
	case "==":
		return c == 0, true
	case "!=":
		return c != 0, true
	case "<=":
		return c <= 0, true
	case ">=":
		return c >= 0, true
	case "<":
		// "<2.0" leaves out 2.0rc1, unless the clause names a pre-release.
		early := v.dev != nil || v.pre != nil
		if want.post == nil {
			early = early && v.sameBase(want)
		} else {
			final := v
			final.dev = nil
			early = early && final.compare(want) == 0
		}
		return c < 0 && (want.isPrerelease() || !early), true
	case ">":
		// ">1.0" leaves out 1.0.post1 and 1.0+cpu, which are 1.0 again.
		again := v
		again.local = nil
		if want.post == nil && v.post != nil {
			again.post, again.dev = nil, nil
		}
		return v.compare(want) > 0 && again.compare(want) != 0, true
	default: // "~="
		if len(want.release) < 2 {
			return false, false
		}
		return c >= 0 && v.hasPrefix(want.epoch, want.release[:len(want.release)-1]), true
	}
}

// version is a parsed PEP 440 version. A nil part is absent.
type version struct {
	epoch   uint64
	release []uint64
	pre     *prerelease
	post    *uint64
	dev     *uint64
	local   []string
}

type prerelease struct {
	rank int // a < b < rc
	n    uint64
}

var versionRE = regexp.MustCompile(`^v?(?:(\d+)!)?(\d+(?:\.\d+)*)` +
	`(?:[-_.]?(alpha|a|beta|b|preview|pre|rc|c)[-_.]?(\d*))?` +
	`(?:-(\d+)|[-_.]?(post|rev|r)[-_.]?(\d*))?` +
	`(?:[-_.]?(dev)[-_.]?(\d*))?` +
	`(?:\+([a-z0-9]+(?:[-_.][a-z0-9]+)*))?$`)

var preRank = map[string]int{"a": 0, "alpha": 0, "b": 1, "beta": 1, "c": 2, "rc": 2, "pre": 2, "preview": 2}

func parse(s string) (version, bool) {
	m := versionRE.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return version{}, false
	}
	ok := true
	number := func(digits string) uint64 {
		if digits == "" {
			return 0
		}
		n, err := strconv.ParseUint(digits, 10, 64)
		ok = ok && err == nil
		return n
	}
	v := version{epoch: number(m[1])}
	for _, part := range strings.Split(m[2], ".") {
		v.release = append(v.release, number(part))
	}
	if m[3] != "" {
		v.pre = &prerelease{rank: preRank[m[3]], n: number(m[4])}
	}
	switch {
	case m[5] != "":
		n := number(m[5])
		v.post = &n
	case m[6] != "":
		n := number(m[7])
		v.post = &n
	}
	if m[8] != "" {
		n := number(m[9])
		v.dev = &n
	}
	if m[10] != "" {
		v.local = strings.FieldsFunc(m[10], func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	}
	return v, ok
}

func (v version) isPrerelease() bool { return v.pre != nil || v.dev != nil }

// sameBase reports the same epoch and release number.
func (v version) sameBase(w version) bool {
	return v.epoch == w.epoch && compareRelease(v.release, w.release) == 0
}

// hasPrefix reports whether the release number of v starts with prefix,
// reading missing parts of v as zero.
func (v version) hasPrefix(epoch uint64, prefix []uint64) bool {
	if v.epoch != epoch {
		return false
	}
	for i, p := range prefix {
		if part(v.release, i) != p {
			return false
		}
	}
	return true
}

func part(release []uint64, i int) uint64 {
	if i < len(release) {
		return release[i]
	}
	return 0
}

// compareRelease reads "1.0" and "1.0.0" as equal.
func compareRelease(a, b []uint64) int {
	for i := range max(len(a), len(b)) {
		if c := cmp.Compare(part(a, i), part(b, i)); c != 0 {
			return c
		}
	}
	return 0
}

// preKey places a version among the pre-releases of its release number:
// 1.0.dev1 < 1.0a1 < 1.0rc1 < 1.0 < 1.0.post1.
func (v version) preKey() (group, rank int, n uint64) {
	switch {
	case v.pre != nil:
		return 1, v.pre.rank, v.pre.n
	case v.post == nil && v.dev != nil:
		return 0, 0, 0
	default:
		return 2, 0, 0
	}
}

func (v version) compare(w version) int {
	vg, vr, vn := v.preKey()
	wg, wr, wn := w.preKey()
	return cmp.Or(
		cmp.Compare(v.epoch, w.epoch),
		compareRelease(v.release, w.release),
		cmp.Compare(vg, wg),
		cmp.Compare(vr, wr),
		cmp.Compare(vn, wn),
		compareOptional(v.post, w.post, -1), // no post-release comes first
		compareOptional(v.dev, w.dev, 1),    // no dev-release comes last
		slices.CompareFunc(v.local, w.local, compareLocal),
	)
}

// compareOptional orders two numbers that may be absent; absent says where
// an absent one goes against a present one.
func compareOptional(a, b *uint64, absent int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return absent
	case b == nil:
		return -absent
	default:
		return cmp.Compare(*a, *b)
	}
}

// compareLocal orders one segment of a local label: numbers by value and
// after words.
func compareLocal(a, b string) int {
	na, errA := strconv.ParseUint(a, 10, 64)
	nb, errB := strconv.ParseUint(b, 10, 64)
	switch {
	case errA == nil && errB == nil:
		return cmp.Compare(na, nb)
	case errA == nil:
		return 1
	case errB == nil:
		return -1
	default:
		return strings.Compare(a, b)
	}
}
