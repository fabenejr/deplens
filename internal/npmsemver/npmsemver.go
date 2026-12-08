// Package npmsemver is how npm and pnpm write versions and ranges.
package npmsemver

import (
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// Scheme implements model.Versions for the npm ecosystem.
type Scheme struct{}

// Satisfies implements model.Versions for npm-style ranges. Ranges it cannot
// parse (protocols such as "workspace:" or "npm:") count as satisfied.
func (Scheme) Satisfies(rng, version string) bool {
	rng = strings.TrimSpace(rng)
	if rng == "" || rng == "*" || rng == "latest" {
		return true
	}
	c, err := semver.NewConstraint(rng)
	if err != nil {
		return true
	}
	v, err := semver.NewVersion(version)
	if err != nil {
		return true
	}
	return c.Check(v)
}

// Compare orders semver versions semantically and anything else lexically
// after them.
func (Scheme) Compare(a, b string) int {
	va, errA := semver.NewVersion(a)
	vb, errB := semver.NewVersion(b)
	switch {
	case errA == nil && errB == nil:
		return va.Compare(vb)
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

var releaseRE = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z][0-9A-Za-z.-]*)?`)

// Release returns the plain semver part of an installed version string
// ("1.2.3(react@18)" or "1.2.3_peer" give "1.2.3").
func (Scheme) Release(v string) string { return releaseRE.FindString(v) }
