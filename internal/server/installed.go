package server

import (
	"slices"
	"sort"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
)

// installedPackages lists every name@version with who installs it and which
// of idx's findings involve it. Peer variants of one version are merged.
func installedPackages(g *model.Graph, idx *index) []InstalledPackage {
	byLabel := map[string]*InstalledPackage{}
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage || byLabel[n.Label()] != nil {
			continue
		}
		byLabel[n.Label()] = &InstalledPackage{Name: n.Name, Version: n.Version, Problems: []string{}, Workspaces: []int{}}
	}
	for i, ws := range g.Workspaces() {
		for _, e := range g.Out(ws.ID) {
			if t := g.Node(e.To); t != nil && t.Kind == model.KindPackage {
				byLabel[t.Label()].Direct = true
			}
		}
		seen := map[string]bool{ws.ID: true}
		queue := []string{ws.ID}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			for _, e := range g.Out(id) {
				t := g.Node(e.To)
				if t == nil || seen[e.To] {
					continue
				}
				seen[e.To] = true
				queue = append(queue, e.To)
				if t.Kind != model.KindPackage {
					continue
				}
				p := byLabel[t.Label()]
				if !slices.Contains(p.Workspaces, i) {
					p.Workspaces = append(p.Workspaces, i)
				}
			}
		}
	}
	for label, p := range byLabel {
		p.Problems = problemsOf(idx, label, p)
	}
	out := make([]InstalledPackage, 0, len(byLabel))
	for _, p := range byLabel {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return graph.CompareVersions(out[i].Version, out[j].Version) < 0
	})
	return out
}

func problemsOf(idx *index, label string, p *InstalledPackage) []string {
	found := []string{}
	if p.Direct && slices.ContainsFunc(idx.drift, func(d DriftItem) bool { return d.Name == p.Name }) {
		found = append(found, "drift")
	}
	if slices.ContainsFunc(idx.dupes, func(d DuplicateItem) bool { return d.Name == p.Name }) {
		found = append(found, "duplicate")
	}
	if slices.ContainsFunc(idx.peers, func(i PeerIssue) bool { return i.Package == label }) {
		found = append(found, "peer")
	}
	if slices.ContainsFunc(idx.deprecated, func(d DeprecatedItem) bool { return d.Name == p.Name && d.Version == p.Version }) {
		found = append(found, "deprecated")
	}
	if slices.ContainsFunc(idx.undeclared, func(u UndeclaredItem) bool { return u.Package == p.Name }) {
		found = append(found, "undeclared")
	}
	return found
}
