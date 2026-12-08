// Package model is the deplens domain: a dependency graph normalized from any
// lockfile format. It has no dependencies on other deplens packages.
// See docs/adr/0004-lockfile-adapters-normalized-model.md.
package model

import (
	"slices"
	"sort"
	"strings"
)

// NodeKind distinguishes workspaces (your packages) from installed packages.
type NodeKind string

// Node kinds.
const (
	KindWorkspace NodeKind = "workspace"
	KindPackage   NodeKind = "package"
)

// DepKind is the type of a dependency edge.
type DepKind string

// Dependency kinds.
const (
	DepProd     DepKind = "prod"     // dependencies
	DepDev      DepKind = "dev"      // devDependencies (workspaces only)
	DepOptional DepKind = "optional" // optionalDependencies
	DepPeer     DepKind = "peer"     // a resolved peerDependency
	DepBuild    DepKind = "build"    // needed to build, not at runtime (Cargo)
)

// Node is a workspace or one installed instance of a package.
//
// For package managers that install the same name@version several times with
// different peer resolutions (pnpm), each instance is its own node: ID carries
// the instance identity while Name and Version are shared.
type Node struct {
	ID      string   `json:"id"`
	Kind    NodeKind `json:"kind"`
	Name    string   `json:"name"`
	Version string   `json:"version,omitempty"`
	// Path is the workspace directory relative to the repository root
	// ("." for the root). Empty for packages.
	Path string `json:"path,omitempty"`
	// Peers are the declared peerDependencies (name -> range).
	Peers map[string]string `json:"peers,omitempty"`
	// OptionalPeers marks peers declared optional in peerDependenciesMeta.
	OptionalPeers map[string]bool `json:"optionalPeers,omitempty"`
	// Deprecated holds the registry deprecation message, if any.
	Deprecated string `json:"deprecated,omitempty"`
}

// Label is a short human-readable name: "name@version" for packages and the
// workspace name (or path) for workspaces.
func (n *Node) Label() string {
	if n.Kind == KindWorkspace {
		if n.Name != "" {
			return n.Name
		}
		return n.Path
	}
	return n.Name + "@" + n.Version
}

// WorkspaceID is the node ID of the workspace at path (relative to the
// repository root, "." for the root). Every lockfile adapter uses it so
// workspace IDs are stable across package managers.
func WorkspaceID(path string) string { return "ws:" + path }

// Edge is a dependency from one node to another.
type Edge struct {
	From string  `json:"from"`
	To   string  `json:"to"`
	Kind DepKind `json:"kind"`
	// Alias is the name the dependent uses when it differs from the target's
	// real name (npm aliases: "string-width-cjs": "npm:string-width@4").
	Alias string `json:"alias,omitempty"`
	// Specifier is the requested range as written in the manifest. Only known
	// for workspace edges.
	Specifier string `json:"specifier,omitempty"`
	// Extra names the extras of From (comma-separated) this dependency
	// belongs to: it exists only for dependents that ask for one of them.
	// Empty for a dependency that is always there.
	Extra string `json:"extra,omitempty"`
	// Requests names the extras of To (comma-separated) this edge asks for.
	Requests string `json:"requests,omitempty"`
}

// EnabledBy reports whether e exists for a dependent that asks for requests
// (Edge.Requests) from e.From.
func (e Edge) EnabledBy(requests string) bool {
	if e.Extra == "" {
		return true
	}
	asked := strings.Split(requests, ",")
	return slices.ContainsFunc(strings.Split(e.Extra, ","), func(x string) bool { return slices.Contains(asked, x) })
}

// Graph is a normalized dependency graph. Build it with AddNode/AddEdge.
type Graph struct {
	// Manager is the package manager that produced the lockfile ("pnpm").
	Manager string `json:"manager"`
	// LockfileVersion is the format version as written in the lockfile.
	LockfileVersion string `json:"lockfileVersion"`
	// Versions orders and matches this ecosystem's versions; set by the adapter.
	Versions Versions `json:"-"`
	// Names normalizes a package name as typed into the form nodes carry;
	// nil when names are compared as written.
	Names func(string) string `json:"-"`
	// Forks says that the lockfile resolves for several environments at
	// once, so two versions in one workspace are alternatives.
	Forks bool `json:"-"`

	nodes map[string]*Node
	edges []Edge
	out   map[string][]int
	in    map[string][]int
}

// CanonicalName is name in the form nodes carry.
func (g *Graph) CanonicalName(name string) string {
	if g.Names == nil {
		return name
	}
	return g.Names(name)
}

// NewGraph returns an empty graph.
func NewGraph(manager, lockfileVersion string) *Graph {
	return &Graph{
		Manager:         manager,
		LockfileVersion: lockfileVersion,
		nodes:           map[string]*Node{},
		out:             map[string][]int{},
		in:              map[string][]int{},
	}
}

// AddNode adds n, or returns the existing node with the same ID.
func (g *Graph) AddNode(n *Node) *Node {
	if existing, ok := g.nodes[n.ID]; ok {
		return existing
	}
	g.nodes[n.ID] = n
	return n
}

// AddEdge adds e. Both endpoints must already exist.
func (g *Graph) AddEdge(e Edge) {
	i := len(g.edges)
	g.edges = append(g.edges, e)
	g.out[e.From] = append(g.out[e.From], i)
	g.in[e.To] = append(g.in[e.To], i)
}

// Node returns the node with the given ID, or nil.
func (g *Graph) Node(id string) *Node { return g.nodes[id] }

// Nodes returns all nodes sorted by ID.
func (g *Graph) Nodes() []*Node {
	out := make([]*Node, 0, len(g.nodes))
	for _, n := range g.nodes {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Workspaces returns workspace nodes sorted by path.
func (g *Graph) Workspaces() []*Node {
	var ws []*Node
	for _, n := range g.nodes {
		if n.Kind == KindWorkspace {
			ws = append(ws, n)
		}
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].Path < ws[j].Path })
	return ws
}

// Edges returns every edge in insertion order.
func (g *Graph) Edges() []Edge { return g.edges }

// Out returns the dependencies of node id.
func (g *Graph) Out(id string) []Edge { return g.pick(g.out[id]) }

// In returns the dependents of node id.
func (g *Graph) In(id string) []Edge { return g.pick(g.in[id]) }

func (g *Graph) pick(idx []int) []Edge {
	es := make([]Edge, len(idx))
	for i, j := range idx {
		es[i] = g.edges[j]
	}
	return es
}
