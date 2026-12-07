package server

// API response types. They are the contract with the web UI: TypeScript types
// are generated from this file (see tygo.yaml), so keep them self-contained
// (no types from other packages) and stable.

// NodeRef describes a graph node referenced by a response.
type NodeRef struct {
	ID      string `json:"id"`
	Kind    string `json:"kind" tstype:"'workspace' | 'package'"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	Label   string `json:"label"`
}

// EdgeRef is a dependency between two nodes.
type EdgeRef struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Kind      string `json:"kind" tstype:"'prod' | 'dev' | 'optional' | 'peer'"`
	Alias     string `json:"alias,omitempty"`
	Specifier string `json:"specifier,omitempty"`
}

// Counts summarizes the graph and its problems.
type Counts struct {
	Workspaces int `json:"workspaces"`
	Packages   int `json:"packages"`  // distinct name@version
	Instances  int `json:"instances"` // installed instances (peer variants)
	Edges      int `json:"edges"`
	Drift      int `json:"drift"`
	Duplicates int `json:"duplicates"`
	Peers      int `json:"peers"`
	Deprecated int `json:"deprecated"`
}

// WorkspaceSummary is one workspace and its direct dependency count.
type WorkspaceSummary struct {
	NodeRef `tstype:",extends"`
	Direct  int `json:"direct"`
}

// Overview is returned by GET /api/overview.
type Overview struct {
	Manager         string             `json:"manager"`
	LockfileVersion string             `json:"lockfileVersion"`
	Root            string             `json:"root"`
	Workspaces      []WorkspaceSummary `json:"workspaces"`
	Counts          Counts             `json:"counts"`
}

// DriftUsage is one workspace's direct use of a drifting package.
type DriftUsage struct {
	Workspace string `json:"workspace"`
	Version   string `json:"version"`
	Specifier string `json:"specifier,omitempty"`
	Kind      string `json:"kind" tstype:"'prod' | 'dev' | 'optional' | 'peer'"`
}

// DriftItem is returned in a list by GET /api/drift.
type DriftItem struct {
	Name     string       `json:"name"`
	Versions []string     `json:"versions"`
	Usages   []DriftUsage `json:"usages"`
}

// VersionCount is a version and its number of installed instances.
type VersionCount struct {
	Version   string `json:"version"`
	Instances int    `json:"instances"`
}

// DuplicateItem is returned in a list by GET /api/duplicates.
type DuplicateItem struct {
	Name     string         `json:"name"`
	Versions []VersionCount `json:"versions"`
}

// PeerIssue is returned in a list by GET /api/peers.
type PeerIssue struct {
	Kind       string   `json:"kind" tstype:"'missing' | 'invalid'"`
	Package    string   `json:"package"`
	Name       string   `json:"name"`
	Peer       string   `json:"peer"`
	Range      string   `json:"range"`
	Found      string   `json:"found,omitempty"`
	Optional   bool     `json:"optional,omitempty"`
	Dependents []string `json:"dependents"`
}

// DeprecatedItem is returned in a list by GET /api/deprecated.
type DeprecatedItem struct {
	Name       string   `json:"name"`
	Version    string   `json:"version"`
	Message    string   `json:"message"`
	Dependents []string `json:"dependents"`
}

// SearchHit is returned in a list by GET /api/search?q=.
type SearchHit struct {
	Name      string   `json:"name"`
	Versions  []string `json:"versions"`
	Instances int      `json:"instances"`
	Direct    bool     `json:"direct"` // a direct dependency of some workspace
}

// Chain is a path from a workspace down to the focused package.
type Chain struct {
	Workspace string    `json:"workspace"`
	Hops      []EdgeRef `json:"hops"`
}

// PackageDetail is returned by GET /api/package?name=&version=.
type PackageDetail struct {
	Name      string   `json:"name"`
	Version   string   `json:"version,omitempty"`
	Instances []string `json:"instances"`
	Versions  []string `json:"versions"`
	// Peers declared by the package (name -> range), from the first instance.
	Peers         map[string]string `json:"peers,omitempty"`
	OptionalPeers []string          `json:"optionalPeers,omitempty"`
	Deprecated    string            `json:"deprecated,omitempty"`
	// Dependents are all edges into the instances (upwards).
	Dependents []EdgeRef `json:"dependents"`
	// Dependencies are all edges out of the instances (downwards).
	Dependencies []EdgeRef `json:"dependencies"`
	Chains       []Chain   `json:"chains"`
	Truncated    bool      `json:"truncated"`
	// Nodes describes every node referenced above, by ID.
	Nodes map[string]NodeRef `json:"nodes"`
}

// APIError is the body of every non-2xx API response.
type APIError struct {
	Error string `json:"error"`
}
