package graph

import (
	"slices"
	"sort"

	"github.com/fabenejr/deplens/internal/model"
)

// Usage is one workspace's direct dependency on a package.
type Usage struct {
	Workspace string        `json:"workspace"`
	Version   string        `json:"version"`
	Specifier string        `json:"specifier,omitempty"`
	Kind      model.DepKind `json:"kind"`
	Alias     string        `json:"alias,omitempty"`
}

// DriftItem is a package that workspaces depend on directly at different
// resolved versions.
type DriftItem struct {
	Name     string   `json:"name"`
	Versions []string `json:"versions"`
	Usages   []Usage  `json:"usages"`
}

// Drift finds packages used directly by several workspaces at different
// versions — the main thing to align in a monorepo.
func Drift(g *model.Graph) []DriftItem {
	byName := map[string][]Usage{}
	// sets holds the versions each workspace resolves a package to.
	sets := map[string]map[string][]string{}
	for _, ws := range g.Workspaces() {
		for _, e := range g.Out(ws.ID) {
			t := g.Node(e.To)
			if t == nil || t.Kind != model.KindPackage {
				continue
			}
			if sets[t.Name] == nil {
				sets[t.Name] = map[string][]string{}
			}
			sets[t.Name][ws.ID] = append(sets[t.Name][ws.ID], t.Version)
			byName[t.Name] = append(byName[t.Name], Usage{
				Workspace: ws.Label(), Version: t.Version, Specifier: e.Specifier, Kind: e.Kind, Alias: e.Alias,
			})
		}
	}
	var items []DriftItem
	for name, usages := range byName {
		versions := distinct(g, usages, func(u Usage) string { return u.Version })
		// With forks, every workspace resolving the same set of versions is
		// not drift: they differ between environments, not between them.
		if len(versions) > 1 && (!g.Forks || differ(sets[name])) {
			items = append(items, DriftItem{Name: name, Versions: versions, Usages: usages})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// differ reports whether two workspaces resolve different sets of versions.
func differ(byWorkspace map[string][]string) bool {
	var first []string
	for _, versions := range byWorkspace {
		slices.Sort(versions)
		versions = slices.Compact(versions)
		if first == nil {
			first = versions
		} else if !slices.Equal(first, versions) {
			return true
		}
	}
	return false
}

// VersionCount is one version of a package and how many instances of it
// are installed (more than one means peer-dependency variants).
type VersionCount struct {
	Version   string `json:"version"`
	Instances int    `json:"instances"`
}

// DuplicateItem is a package installed more than once.
type DuplicateItem struct {
	Name     string         `json:"name"`
	Versions []VersionCount `json:"versions"`
}

// Duplicates lists packages installed at several versions, or as several
// peer-dependency instances of one version. Most versions first.
func Duplicates(g *model.Graph) []DuplicateItem {
	counts := map[string]map[string]int{}
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage {
			continue
		}
		if counts[n.Name] == nil {
			counts[n.Name] = map[string]int{}
		}
		counts[n.Name][n.Version]++
	}
	var items []DuplicateItem
	for name, versions := range counts {
		dup := len(versions) > 1
		var vc []VersionCount
		for v, c := range versions {
			vc = append(vc, VersionCount{Version: v, Instances: c})
			dup = dup || c > 1
		}
		if !dup {
			continue
		}
		sort.Slice(vc, func(i, j int) bool { return g.CompareVersions(vc[i].Version, vc[j].Version) < 0 })
		items = append(items, DuplicateItem{Name: name, Versions: vc})
	}
	sort.Slice(items, func(i, j int) bool {
		if len(items[i].Versions) != len(items[j].Versions) {
			return len(items[i].Versions) > len(items[j].Versions)
		}
		return items[i].Name < items[j].Name
	})
	return items
}

// PeerProblem kinds.
const (
	PeerMissing = "missing" // required peer not resolved
	PeerInvalid = "invalid" // resolved peer outside the declared range
)

// PeerIssue is a peer dependency that is missing or out of range.
type PeerIssue struct {
	Kind     string `json:"kind"`
	Package  string `json:"package"` // name@version declaring the peer
	Peer     string `json:"peer"`
	Range    string `json:"range"`
	Found    string `json:"found,omitempty"`
	Optional bool   `json:"optional,omitempty"`
	// Dependents are the direct dependents of the package (labels).
	Dependents []string `json:"dependents"`
}

// Peers checks every declared peer dependency against what was resolved.
// Issues are reported once per name@version, even with several instances.
func Peers(g *model.Graph) []PeerIssue {
	seen := map[string]int{} // package+peer -> index in issues
	var issues []PeerIssue
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage || len(n.Peers) == 0 {
			continue
		}
		resolved := map[string]string{}
		for _, e := range g.Out(n.ID) {
			if e.Kind != model.DepPeer {
				continue
			}
			name := e.Alias
			if name == "" {
				name = g.Node(e.To).Name
			}
			resolved[name] = g.Node(e.To).Version
		}
		for peer, rng := range n.Peers {
			found, ok := resolved[peer]
			optional := n.OptionalPeers[peer]
			var kind string
			switch {
			case !ok && !optional:
				kind = PeerMissing
			case ok && !g.Satisfies(rng, found):
				kind = PeerInvalid
			default:
				continue
			}
			key := n.Label() + "\x00" + peer
			if i, dup := seen[key]; dup {
				issues[i].Dependents = mergeSorted(issues[i].Dependents, dependents(g, n.ID))
				continue
			}
			seen[key] = len(issues)
			issues = append(issues, PeerIssue{
				Kind: kind, Package: n.Label(), Peer: peer, Range: rng, Found: found,
				Optional: optional, Dependents: dependents(g, n.ID),
			})
		}
	}
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Package != issues[j].Package {
			return issues[i].Package < issues[j].Package
		}
		return issues[i].Peer < issues[j].Peer
	})
	return issues
}

func dependents(g *model.Graph, id string) []string {
	var labels []string
	for _, e := range g.In(id) {
		if n := g.Node(e.From); n != nil {
			labels = append(labels, n.Label())
		}
	}
	return mergeSorted(nil, labels)
}

func mergeSorted(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range append(append([]string{}, a...), b...) {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func distinct[T any](g *model.Graph, items []T, key func(T) string) []string {
	set := map[string]bool{}
	for _, it := range items {
		set[key(it)] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return g.CompareVersions(out[i], out[j]) < 0 })
	return out
}
