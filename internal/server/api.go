package server

// API response types. They are the contract with the web UI: TypeScript types
// are generated from this file (see tygo.yaml), so keep them self-contained
// (no types from other packages) and stable.

// APIVersion identifies this contract. A client refuses a server whose version
// it does not know. It changes when an endpoint, field or meaning is removed or
// changed, not when something is added (ADR-0025).
const APIVersion = 1

// VersionInfo is returned by GET /api/version. Every API version keeps this
// endpoint and these fields.
type VersionInfo struct {
	APIVersion int `json:"apiVersion"`
	// Version is the deplens release.
	Version string `json:"version"`
}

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
	Kind      string `json:"kind" tstype:"'prod' | 'dev' | 'optional' | 'peer' | 'build'"`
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
	// Vulnerable counts installed versions with known vulnerabilities; -1
	// while they are being checked, or when the check is off or failed
	// (see Overview.Vulnerabilities).
	Vulnerable int `json:"vulnerable"`
	// SourceFiles is the number of source files that import something; 0
	// when the code was not scanned.
	SourceFiles int `json:"sourceFiles"`
}

// WorkspaceSummary is one workspace and its direct dependency count.
type WorkspaceSummary struct {
	NodeRef `tstype:",extends"`
	Direct  int `json:"direct"`
}

// EcosystemInfo names the ecosystem of the repository.
type EcosystemInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Manifest is the file dependencies are declared in.
	Manifest string `json:"manifest"`
	// Installed is where the package manager puts them.
	Installed string `json:"installed"`
	// DuplicateNote says what several versions of a package mean, when it is
	// not that all of them are installed side by side.
	DuplicateNote string `json:"duplicateNote,omitempty"`
}

// Capabilities say which features this run has, so the UI leaves out the
// others.
type Capabilities struct {
	Peers bool `json:"peers"`
	// BuildDeps says dependencies can be build-only.
	BuildDeps bool `json:"buildDeps"`
	// Deprecations says the lockfile records deprecated versions.
	Deprecations bool `json:"deprecations"`
	Code         bool `json:"code"`
	Plan         bool `json:"plan"`
	Explain      bool `json:"explain"`
	APIDiff      bool `json:"apiDiff"`
	// Operations are the changes a plan can make.
	Operations []string `json:"operations" tstype:"('update' | 'remove' | 'replace' | 'align' | 'catalog')[]"`
}

// Overview is returned by GET /api/overview.
type Overview struct {
	Manager         string             `json:"manager"`
	LockfileVersion string             `json:"lockfileVersion"`
	Root            string             `json:"root"`
	Workspaces      []WorkspaceSummary `json:"workspaces"`
	Counts          Counts             `json:"counts"`
	// CodeScanned is false when deplens ran with -no-code.
	CodeScanned  bool          `json:"codeScanned"`
	Ecosystem    EcosystemInfo `json:"ecosystem"`
	Capabilities Capabilities  `json:"capabilities"`
	// ReloadError says why the lockfile on disk could not be read after it
	// changed; the other fields then describe the last one that could.
	ReloadError string `json:"reloadError,omitempty"`
	// Vulnerabilities says where vulnerabilities come from and how far the
	// check got.
	Vulnerabilities VulnStatus `json:"vulnerabilities"`
}

// VulnStatus is the state of the vulnerability check (ADR-0027).
type VulnStatus struct {
	Source string `json:"source" tstype:"'osv' | 'snyk' | 'off'"`
	// Status: off, checking, ok, partial (some packages could not be
	// checked), offline (none could), error.
	Status string `json:"status" tstype:"'off' | 'checking' | 'ok' | 'partial' | 'offline' | 'error'"`
}

// VulnAdvisory is one published vulnerability of an installed version.
type VulnAdvisory struct {
	// ID is the source's identifier: GHSA-..., PYSEC-..., RUSTSEC-..., SNYK-...
	ID string `json:"id"`
	// Aliases are the CVE and GHSA ids of the same issue.
	Aliases  []string `json:"aliases"`
	Severity string   `json:"severity" tstype:"'critical' | 'high' | 'medium' | 'low' | 'unknown'"`
	Summary  string   `json:"summary"`
	// Details is the advisory text, shortened.
	Details string `json:"details,omitempty"`
	// Fixed is the first version above the installed one without this
	// vulnerability; empty when none is known.
	Fixed string `json:"fixed,omitempty"`
	URL   string `json:"url"`
}

// VulnerableItem is an installed version with known vulnerabilities,
// returned in VulnerabilityReport.Items.
type VulnerableItem struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Severity is the worst of its advisories.
	Severity   string         `json:"severity" tstype:"'critical' | 'high' | 'medium' | 'low' | 'unknown'"`
	Advisories []VulnAdvisory `json:"advisories"`
	// Fixed is the lowest known version free of every advisory that has a
	// fix; FixesAll is false when some advisory has none.
	Fixed    string `json:"fixed,omitempty"`
	FixesAll bool   `json:"fixesAll"`
	// Direct is true when some workspace declares this version.
	Direct bool `json:"direct"`
	// Workspaces are the labels of the workspaces that install it.
	Workspaces []string `json:"workspaces"`
	// Via names the direct dependencies that bring it in, when it is not
	// direct: updating one of them is how to move it.
	Via []string `json:"via"`
	// Fix is the plan that updates a direct dependency to Fixed; absent
	// when planning is off, the package is not direct or no fix is known.
	Fix *PlanRequest `json:"fix,omitempty"`
}

// VulnerabilityReport is returned by GET /api/vulnerabilities.
type VulnerabilityReport struct {
	Source string `json:"source" tstype:"'osv' | 'snyk' | 'off'"`
	Status string `json:"status" tstype:"'off' | 'checking' | 'ok' | 'partial' | 'offline' | 'error'"`
	// Error says why packages could not be checked.
	Error string `json:"error,omitempty"`
	// Checked and Unchecked count distinct published versions.
	Checked   int `json:"checked"`
	Unchecked int `json:"unchecked"`
	// Stale counts the checked versions answered from an expired cache
	// because the source could not be reached.
	Stale int              `json:"stale,omitempty"`
	Items []VulnerableItem `json:"items"`
}

// DriftUsage is one workspace's direct use of a drifting package.
type DriftUsage struct {
	Workspace string `json:"workspace"`
	Version   string `json:"version"`
	Specifier string `json:"specifier,omitempty"`
	Kind      string `json:"kind" tstype:"'prod' | 'dev' | 'optional' | 'peer' | 'build'"`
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

// InstalledPackage is returned in a list by GET /api/packages: one
// name@version of the lockfile, for the map of everything installed.
type InstalledPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Direct is true when some workspace declares this version.
	Direct bool `json:"direct"`
	// Problems names the findings that involve this package.
	Problems []string `json:"problems" tstype:"('drift' | 'duplicate' | 'peer' | 'deprecated' | 'undeclared')[]"`
	// Workspaces are the indexes, into Overview.Workspaces, of the
	// workspaces that end up installing it.
	Workspaces []int `json:"workspaces"`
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
	Version   string `json:"version"`
	Specifier string `json:"specifier"`
	// Kind is how the file imports it ("esm", "cjs"...), per ecosystem.
	Kind     string   `json:"kind"`
	Symbols  []string `json:"symbols"`
	TypeOnly bool     `json:"typeOnly,omitempty"`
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
	Kind          string `json:"kind" tstype:"'prod' | 'dev' | 'optional' | 'peer' | 'build'"`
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
	// Explainable are the packages whose installed version moves.
	Explainable []ExplainTarget `json:"explainable"`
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

// ExplainTarget is a package of a plan whose installed version moves, and
// so can be explained: From is the lowest installed version before the
// plan, To the highest after it.
type ExplainTarget struct {
	Package string `json:"package"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// ExplainRequest asks for the evidence about one package of a plan
// (POST /api/plans/{id}/explain).
type ExplainRequest struct {
	Package string `json:"package"`
}

// ExplainAIRequest asks the AI provider to read the evidence
// (POST /api/plans/{id}/explain/ai). PayloadHash must be the hash of the
// payload the user was shown, which is exactly what is sent.
type ExplainAIRequest struct {
	Package     string `json:"package"`
	PayloadHash string `json:"payloadHash"`
	// Provider and Model are the ones the user was shown.
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// Excerpt is what a package's authors wrote about one version.
type Excerpt struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Source  string `json:"source" tstype:"'package' | 'release' | 'repository'"`
	// Location is a URL, or "name@version/FILE" for a file in the tarball.
	Location  string `json:"location"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}

// APIChange is an export of the type declarations that differs.
type APIChange struct {
	ID             string   `json:"id"`
	Symbol         string   `json:"symbol"`
	Kind           string   `json:"kind"`
	Change         string   `json:"change" tstype:"'removed' | 'changed' | 'added'"`
	Before         string   `json:"before,omitempty"`
	After          string   `json:"after,omitempty"`
	RemovedMembers []string `json:"removedMembers"`
	AddedMembers   []string `json:"addedMembers"`
	ChangedMembers []string `json:"changedMembers"`
	// Via is the imported symbol whose declaration mentions this export.
	Via string `json:"via,omitempty"`
}

// APIDiff compares the type declarations of the two versions, filtered to
// what the code imports.
type APIDiff struct {
	Unsupported string      `json:"unsupported,omitempty"`
	Partial     bool        `json:"partial"`
	AllSymbols  bool        `json:"allSymbols"`
	Changes     []APIChange `json:"changes"`
	Removed     int         `json:"removed"`
	Changed     int         `json:"changed"`
	Added       int         `json:"added"`
	Omitted     int         `json:"omitted"`
}

// Evidence is what deplens knows about a version change without AI.
type Evidence struct {
	Package         string    `json:"package"`
	From            string    `json:"from"`
	To              string    `json:"to"`
	Scanned         bool      `json:"scanned"`
	Used            []string  `json:"used"`
	Excerpts        []Excerpt `json:"excerpts"`
	OmittedVersions int       `json:"omittedVersions"`
	API             APIDiff   `json:"api"`
	Notes           []string  `json:"notes"`
	// Advisories are the known vulnerabilities of From, and whether To
	// fixes them (ADR-0027).
	Advisories []EvidenceAdvisory `json:"advisories"`
}

// EvidenceAdvisory is a vulnerability of the version being upgraded.
type EvidenceAdvisory struct {
	// Ref is the id the AI cites: V1, V2...
	Ref      string   `json:"ref"`
	ID       string   `json:"id"`
	Aliases  []string `json:"aliases"`
	Severity string   `json:"severity" tstype:"'critical' | 'high' | 'medium' | 'low' | 'unknown'"`
	Summary  string   `json:"summary"`
	Fixed    string   `json:"fixed,omitempty"`
	// FixedByUpgrade says whether the target version is free of it; only
	// meaningful when Known.
	FixedByUpgrade bool `json:"fixedByUpgrade"`
	Known          bool `json:"known"`
}

// AIPayload is exactly what the AI provider would receive.
type AIPayload struct {
	System string `json:"system"`
	Prompt string `json:"prompt"`
	Hash   string `json:"hash"`
}

// AIProvider names the configured model.
type AIProvider struct {
	Name  string `json:"name"`
	Model string `json:"model"`
}

// AIItem is one claim of an AI report.
type AIItem struct {
	Claim     string   `json:"claim"`
	Severity  string   `json:"severity" tstype:"'breaking' | 'behavior' | 'deprecation' | 'info'"`
	Symbols   []string `json:"symbols"`
	Citations []string `json:"citations"`
	// Guess is true when the claim cites no evidence.
	Guess bool `json:"guess"`
}

// AIReport is the provider's reading of the evidence, checked against it.
type AIReport struct {
	Summary  string   `json:"summary"`
	Items    []AIItem `json:"items"`
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	Cached   bool     `json:"cached"`
}

// Explanation is returned by POST /api/plans/{id}/explain.
type Explanation struct {
	Evidence Evidence  `json:"evidence"`
	Payload  AIPayload `json:"payload"`
	// Provider is nil when no AI key is configured.
	Provider *AIProvider `json:"provider"`
	// Report is a summary already made for this very payload, if any.
	Report *AIReport `json:"report"`
}

// AIProviderInfo is one provider the user can choose, and what is saved for
// it. Keys are never part of any response.
type AIProviderInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// DefaultModel is empty when the user must name one.
	DefaultModel string `json:"defaultModel,omitempty"`
	// DefaultBaseURL is used when CustomURL is true and no URL is given.
	DefaultBaseURL string `json:"defaultBaseUrl,omitempty"`
	KeyURL         string `json:"keyUrl,omitempty"`
	KeyOptional    bool   `json:"keyOptional"`
	// TakesKey is false for providers that only sign in through the browser.
	TakesKey  bool `json:"takesKey"`
	CustomURL bool `json:"customUrl"`
	// BrowserLogin is true when POST /api/ai/login works for it.
	BrowserLogin bool `json:"browserLogin"`
	// Saved is true when the user set it up.
	Saved   bool   `json:"saved"`
	Model   string `json:"model,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
	// KeyStore says where the saved key or sign-in is.
	KeyStore string `json:"keyStore,omitempty" tstype:"'keychain' | 'file'"`
	// EnvKey names the environment variable whose key wins over a saved one.
	EnvKey string `json:"envKey,omitempty"`
}

// AIOverride is a flag or environment variable that wins over what is saved.
type AIOverride struct {
	Source  string `json:"source"`
	Setting string `json:"setting" tstype:"'provider' | 'model' | 'baseUrl'"`
	Value   string `json:"value"`
}

// AISettings is returned by GET /api/ai and by the requests that change it.
type AISettings struct {
	Providers []AIProviderInfo `json:"providers"`
	// Default is the saved choice; empty when there is none.
	Default string `json:"default,omitempty"`
	// Selected is the provider that overrides and the default resolve to.
	Selected string `json:"selected,omitempty"`
	// Active receives the summaries; absent when they are off.
	Active *AIProvider `json:"active,omitempty"`
	// Problem says why the selected provider cannot be used.
	Problem   string       `json:"problem,omitempty"`
	Overrides []AIOverride `json:"overrides"`
	ConfigDir string       `json:"configDir"`
	// Warning is about the request that was just made.
	Warning string  `json:"warning,omitempty"`
	Login   AILogin `json:"login"`
}

// AISaveRequest saves a provider and makes it the default. An empty key
// keeps the saved one, only while the server URL stays the same.
type AISaveRequest struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"baseUrl"`
	Key      string `json:"key"`
}

// AIProviderRequest names the provider to use, test or sign out of.
type AIProviderRequest struct {
	Provider string `json:"provider"`
}

// AITestResult says that a provider answered one tiny request.
type AITestResult struct {
	Name  string `json:"name"`
	Model string `json:"model"`
}

// AILoginRequest starts a sign-in through the browser.
type AILoginRequest struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// NewAccount registers again with ChatGPT, to use another account.
	NewAccount bool `json:"newAccount"`
}

// AILogin is the browser sign-in in progress, or how the last one ended.
type AILogin struct {
	Status   string `json:"status" tstype:"'none' | 'waiting' | 'done' | 'error'"`
	Provider string `json:"provider,omitempty"`
	// URL is the sign-in page, while it is waited for.
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}
