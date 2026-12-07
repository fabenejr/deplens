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
	Undeclared int `json:"undeclared"`
	// SourceFiles is the number of source files that import something; 0
	// when the code was not scanned.
	SourceFiles int `json:"sourceFiles"`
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
	// CodeScanned is false when deplens ran with -no-code.
	CodeScanned bool `json:"codeScanned"`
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

// UndeclaredItem is returned in a list by GET /api/undeclared: a package a
// workspace imports without declaring it.
type UndeclaredItem struct {
	Workspace string `json:"workspace"`
	Package   string `json:"package"`
	// Installed is true when the lockfile has it for another package, so the
	// import works only if the package manager hoists it.
	Installed bool   `json:"installed"`
	Files     int    `json:"files"`
	File      string `json:"file"`
	Line      int    `json:"line"`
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

// CodeRef is one import of the focused package in the repository's code.
type CodeRef struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Workspace string `json:"workspace"`
	// Version is the installed version the import resolves to.
	Version   string   `json:"version"`
	Specifier string   `json:"specifier"`
	Kind      string   `json:"kind" tstype:"'esm' | 'reexport' | 'cjs' | 'dynamic'"`
	Symbols   []string `json:"symbols"`
	TypeOnly  bool     `json:"typeOnly,omitempty"`
	// ViaRoot is true when only the repository root declares the package.
	ViaRoot bool `json:"viaRoot,omitempty"`
}

// SymbolUse is how many files import one export of the package.
type SymbolUse struct {
	Name     string `json:"name"`
	Files    int    `json:"files"`
	TypeOnly bool   `json:"typeOnly,omitempty"`
}

// Usage is where the repository's code imports the focused package.
type Usage struct {
	Files      int         `json:"files"`
	Symbols    []SymbolUse `json:"symbols"`
	References []CodeRef   `json:"references"`
	// Truncated is true when References was cut to the first maxReferences.
	Truncated bool `json:"truncated"`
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
	// Usage is nil when the code was not scanned.
	Usage *Usage `json:"usage,omitempty"`
	// Nodes describes every node referenced above, by ID.
	Nodes map[string]NodeRef `json:"nodes"`
}

// APIError is the body of every non-2xx API response.
type APIError struct {
	Error string `json:"error"`
}

// PlanRequest is the body of POST /api/plans: one change to simulate.
type PlanRequest struct {
	Kind    string `json:"kind" tstype:"'update' | 'remove' | 'replace' | 'align' | 'catalog'"`
	Package string `json:"package"`
	// Spec is the new range. Empty means: the latest version (update,
	// replace) or the newest range in use (align, catalog).
	Spec string `json:"spec,omitempty"`
	// With is the replacement package (replace).
	With string `json:"with,omitempty"`
	// Workspaces limits the change to these workspace paths.
	Workspaces []string `json:"workspaces,omitempty"`
}

// DiffLine is one line of a file diff. Op "~" stands for skipped
// unchanged lines; Text says how many.
type DiffLine struct {
	Op   string `json:"op" tstype:"'=' | '+' | '-' | '~'"`
	Text string `json:"text"`
	Old  int    `json:"old,omitempty"`
	New  int    `json:"new,omitempty"`
}

// PlanFile is a file the plan writes.
type PlanFile struct {
	Path     string `json:"path"`
	Lockfile bool   `json:"lockfile"`
	Added    int    `json:"added"`
	Removed  int    `json:"removed"`
	// Diff is empty for the generated lockfile.
	Diff []DiffLine `json:"diff"`
}

// VersionChange is a package whose installed versions change.
type VersionChange struct {
	Name   string   `json:"name"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// DirectChange is a workspace's direct dependency that changes. Before*
// is empty for an added dependency, After* for a removed one.
type DirectChange struct {
	Workspace     string `json:"workspace"`
	Package       string `json:"package"`
	Kind          string `json:"kind" tstype:"'prod' | 'dev' | 'optional' | 'peer'"`
	BeforeSpec    string `json:"beforeSpec,omitempty"`
	BeforeVersion string `json:"beforeVersion,omitempty"`
	AfterSpec     string `json:"afterSpec,omitempty"`
	AfterVersion  string `json:"afterVersion,omitempty"`
}

// PlanProblem is a health finding the plan introduces or fixes.
type PlanProblem struct {
	Kind    string `json:"kind" tstype:"'drift' | 'duplicate' | 'peer' | 'deprecated' | 'undeclared'"`
	Subject string `json:"subject"`
	Detail  string `json:"detail"`
}

// CodeImpact is the code of one workspace that imports a changing package.
type CodeImpact struct {
	Package    string      `json:"package"`
	Workspace  string      `json:"workspace"`
	Files      int         `json:"files"`
	Symbols    []SymbolUse `json:"symbols"`
	References []CodeRef   `json:"references"`
	Truncated  bool        `json:"truncated"`
	// Breaks is true when the import no longer resolves after the plan.
	Breaks bool `json:"breaks"`
}

// Plan is returned by POST /api/plans and GET /api/plans/{id}.
type Plan struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Manager     string          `json:"manager"`
	Request     PlanRequest     `json:"request"`
	Files       []PlanFile      `json:"files"`
	Versions    []VersionChange `json:"versions"`
	Direct      []DirectChange  `json:"direct"`
	Introduced  []PlanProblem   `json:"introduced"`
	Fixed       []PlanProblem   `json:"fixed"`
	Code        []CodeImpact    `json:"code"`
	CodeScanned bool            `json:"codeScanned"`
	// Applied is set once the plan was committed.
	Applied *ApplyResult `json:"applied,omitempty"`
}

// ApplyResult is returned by POST /api/plans/{id}/apply.
type ApplyResult struct {
	Branch string   `json:"branch"`
	Base   string   `json:"base"`
	Commit string   `json:"commit"`
	Files  []string `json:"files"`
	// Next is the install command to run; deplens never runs it.
	Next string `json:"next"`
}
