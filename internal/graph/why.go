// Package graph answers questions about a model.Graph: why a package is
// installed, version drift across workspaces, duplicates and peer problems.
// Every query is deterministic and side-effect free.
package graph

import (
	"sort"

	"github.com/fabenejr/deplens/internal/model"
)

// Path is one chain of dependencies from a workspace down to a target.
type Path struct {
	Workspace string       `json:"workspace"`
	Hops      []model.Edge `json:"hops"`
}

// WhyResult explains why a package is installed.
type WhyResult struct {
	// Targets are the installed instances that matched the query.
	Targets []*model.Node `json:"targets"`
	// Dependents are every edge pointing at a target, including those that
	// only close a cycle and therefore appear in no path.
	Dependents []model.Edge `json:"dependents"`
	// Paths are shortest-first chains from workspaces to the targets.
	Paths []Path `json:"paths"`
	// Truncated is true when the path limit was hit.
	Truncated bool `json:"truncated"`
}

// WhyOptions bounds the path search.
type WhyOptions struct {
	// MaxPaths caps the number of returned paths (default 20).
	MaxPaths int
	// Version restricts targets to one version; empty matches all.
	Version string
}

// maxExpansions bounds the search on very large graphs.
const maxExpansions = 200_000

// Why returns the dependency chains that pull package name into the graph,
// shortest first. A chain never visits the same node twice.
func Why(g *model.Graph, name string, opts WhyOptions) WhyResult {
	if opts.MaxPaths <= 0 {
		opts.MaxPaths = 20
	}
	name = g.CanonicalName(name)
	var res WhyResult
	for _, n := range g.Nodes() {
		if n.Kind == model.KindPackage && n.Name == name && (opts.Version == "" || n.Version == opts.Version) {
			res.Targets = append(res.Targets, n)
		}
	}

	for _, t := range res.Targets {
		res.Dependents = append(res.Dependents, g.In(t.ID)...)
	}
	sort.SliceStable(res.Dependents, func(i, j int) bool { return res.Dependents[i].From < res.Dependents[j].From })

	// Breadth-first search upwards over partial paths; each partial path is
	// stored target-first and reversed when complete.
	type partial struct {
		at   string
		hops []model.Edge // from the current node down to the target
		seen map[string]bool
	}
	queue := make([]partial, 0, len(res.Targets))
	for _, t := range res.Targets {
		queue = append(queue, partial{at: t.ID, seen: map[string]bool{t.ID: true}})
	}
	expansions := 0
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if n := g.Node(p.at); n != nil && n.Kind == model.KindWorkspace {
			if len(res.Paths) == opts.MaxPaths {
				res.Truncated = true
				break
			}
			res.Paths = append(res.Paths, Path{Workspace: n.ID, Hops: p.hops})
			// A workspace's devDependencies are not installed for workspaces
			// that depend on it, so the chain stops here. Otherwise keep
			// climbing: other workspaces may reach this one via workspace: links.
			if len(p.hops) > 0 && p.hops[0].Kind == model.DepDev {
				continue
			}
		}
		for _, e := range g.In(p.at) {
			// A dependency of an extra is only there for those who ask.
			if p.seen[e.From] || (len(p.hops) > 0 && !p.hops[0].EnabledBy(e.Requests)) {
				continue
			}
			expansions++
			if expansions > maxExpansions {
				res.Truncated = true
				queue = nil
				break
			}
			seen := make(map[string]bool, len(p.seen)+1)
			for k := range p.seen {
				seen[k] = true
			}
			seen[e.From] = true
			hops := make([]model.Edge, 0, len(p.hops)+1)
			hops = append(hops, e)
			hops = append(hops, p.hops...)
			queue = append(queue, partial{at: e.From, hops: hops, seen: seen})
		}
	}
	sort.SliceStable(res.Paths, func(i, j int) bool { return len(res.Paths[i].Hops) < len(res.Paths[j].Hops) })
	return res
}
