package model

import "strings"

// Versions is how one ecosystem writes versions and ranges. The adapter that
// reads a lockfile sets it on the graph, so queries need no knowledge of the
// ecosystem (ADR-0022).
type Versions interface {
	// Compare orders two installed versions.
	Compare(a, b string) int
	// Satisfies reports whether version is inside rng. A range it cannot read
	// counts as satisfied: deplens only reports problems it is sure about.
	Satisfies(rng, version string) bool
	// Release is the published version inside an installed version string, or
	// "" when there is none (a local link, for instance).
	Release(version string) string
}

// CompareVersions orders two versions by the graph's scheme, and as text
// when the graph has none.
func (g *Graph) CompareVersions(a, b string) int {
	if g.Versions == nil {
		return strings.Compare(a, b)
	}
	return g.Versions.Compare(a, b)
}

// Satisfies reports whether version is inside rng; true without a scheme.
func (g *Graph) Satisfies(rng, version string) bool {
	return g.Versions == nil || g.Versions.Satisfies(rng, version)
}

// Release is the published version of an installed version string.
func (g *Graph) Release(version string) string {
	if g.Versions == nil {
		return version
	}
	return g.Versions.Release(version)
}
