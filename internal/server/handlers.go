package server

import (
	"net/http"
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
)

const (
	maxSearchHits = 50
	maxChains     = 50
	maxQueryLen   = 214 // longest package name accepted
	maxReferences = 500
)

// index holds everything computed once per graph (the graph is immutable).
type index struct {
	drift      []DriftItem
	dupes      []DuplicateItem
	peers      []PeerIssue
	deprecated []DeprecatedItem
	undeclared []UndeclaredItem
	// byName maps a package name to its instances.
	byName map[string][]*model.Node
	names  []string
	direct map[string]bool
	// installed is every name@version, ordered by name then version.
	installed []InstalledPackage
}

func buildIndex(g *model.Graph, code *refs.Index) *index {
	idx := &index{byName: map[string][]*model.Node{}, direct: map[string]bool{}}
	for _, n := range g.Nodes() {
		if n.Kind == model.KindPackage {
			idx.byName[n.Name] = append(idx.byName[n.Name], n)
		}
	}
	for name := range idx.byName {
		idx.names = append(idx.names, name)
	}
	sort.Strings(idx.names)
	for _, ws := range g.Workspaces() {
		for _, e := range g.Out(ws.ID) {
			if t := g.Node(e.To); t != nil && t.Kind == model.KindPackage {
				idx.direct[t.Name] = true
			}
		}
	}

	for _, d := range graph.Drift(g) {
		item := DriftItem{Name: d.Name, Versions: d.Versions}
		for _, u := range d.Usages {
			item.Usages = append(item.Usages, DriftUsage{Workspace: u.Workspace, Version: u.Version, Specifier: u.Specifier, Kind: string(u.Kind)})
		}
		idx.drift = append(idx.drift, item)
	}
	for _, d := range graph.Duplicates(g) {
		item := DuplicateItem{Name: d.Name}
		for _, v := range d.Versions {
			item.Versions = append(item.Versions, VersionCount{Version: v.Version, Instances: v.Instances})
		}
		idx.dupes = append(idx.dupes, item)
	}
	for _, p := range graph.Peers(g) {
		name, _ := splitLabel(p.Package)
		idx.peers = append(idx.peers, PeerIssue{
			Kind: p.Kind, Package: p.Package, Name: name, Peer: p.Peer, Range: p.Range,
			Found: p.Found, Optional: p.Optional, Dependents: p.Dependents,
		})
	}
	seen := map[string]bool{}
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage || n.Deprecated == "" || seen[n.Label()] {
			continue
		}
		seen[n.Label()] = true
		idx.deprecated = append(idx.deprecated, DeprecatedItem{
			Name: n.Name, Version: n.Version, Message: n.Deprecated, Dependents: dependentLabels(g, idx.byName[n.Name], n.Version),
		})
	}
	sort.Slice(idx.deprecated, func(i, j int) bool { return idx.deprecated[i].Name < idx.deprecated[j].Name })
	if code != nil {
		for _, u := range code.Undeclared {
			idx.undeclared = append(idx.undeclared, UndeclaredItem{
				Workspace: g.Node(u.Workspace).Label(), Package: u.Package, Installed: u.Installed,
				Files: u.Files, File: u.First.File, Line: u.First.Line,
			})
		}
	}
	idx.installed = installedPackages(g, idx)
	return idx
}

func (s *Server) packages(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	writeJSON(w, nonNil(st.idx.installed))
}

func (s *Server) overview(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	g := st.graph
	ov := Overview{Manager: g.Manager, LockfileVersion: g.LockfileVersion, Root: s.root, ReloadError: st.reloadError}
	info := s.eco.Info()
	ov.Ecosystem = EcosystemInfo{ID: info.ID, Name: info.Name, Manifest: info.Manifest, Installed: info.Installed, DuplicateNote: info.DuplicateNote}
	ov.Capabilities = s.capabilities(g.Manager)
	packages := map[string]bool{}
	for _, n := range g.Nodes() {
		if n.Kind == model.KindPackage {
			ov.Counts.Instances++
			packages[n.Label()] = true
		}
	}
	for _, ws := range g.Workspaces() {
		ov.Workspaces = append(ov.Workspaces, WorkspaceSummary{NodeRef: nodeRef(ws), Direct: len(g.Out(ws.ID))})
	}
	ov.Counts.Workspaces = len(ov.Workspaces)
	ov.Counts.Packages = len(packages)
	ov.Counts.Edges = len(g.Edges())
	ov.Counts.Drift = len(st.idx.drift)
	ov.Counts.Duplicates = len(st.idx.dupes)
	ov.Counts.Peers = len(st.idx.peers)
	ov.Counts.Deprecated = len(st.idx.deprecated)
	ov.Counts.Undeclared = len(st.idx.undeclared)
	ov.Counts.Vulnerable, ov.Vulnerabilities.Status = s.vulnCount()
	ov.Vulnerabilities.Source = "off"
	if s.vulnCfg != nil {
		ov.Vulnerabilities.Source = s.vulnCfg.Source.Name()
	}
	if st.refs != nil {
		ov.CodeScanned = true
		ov.Counts.SourceFiles = st.refs.Files
	}
	writeJSON(w, ov)
}

// capabilities are what the ecosystem has and this run turned on.
func (s *Server) capabilities(manager string) Capabilities {
	c := s.eco.Capabilities(manager)
	out := Capabilities{Peers: c.Peers, BuildDeps: c.BuildDeps, Deprecations: c.Deprecations, Code: c.Code, APIDiff: c.APIDiff, Operations: []string{}}
	out.Plan = c.Plan && s.plans != nil
	out.Explain = c.Explain && out.Plan && s.plans.cfg.Explain != nil
	if out.Plan {
		for _, op := range c.Operations {
			out.Operations = append(out.Operations, string(op))
		}
	}
	return out
}

func (s *Server) drift(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	writeJSON(w, nonNil(st.idx.drift))
}

func (s *Server) duplicates(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	writeJSON(w, nonNil(st.idx.dupes))
}

func (s *Server) peers(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	writeJSON(w, nonNil(st.idx.peers))
}

func (s *Server) deprecated(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	writeJSON(w, nonNil(st.idx.deprecated))
}

func (s *Server) undeclared(w http.ResponseWriter, _ *http.Request) {
	st := s.cur()
	writeJSON(w, nonNil(st.idx.undeclared))
}

// search matches package names by substring, ranked: exact name, prefix,
// prefix of a scoped name's second part, then anywhere.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	st := s.cur()
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(q) > maxQueryLen {
		writeError(w, http.StatusBadRequest, "query too long")
		return
	}
	if q != "" {
		q = st.graph.CanonicalName(q)
	}
	type scored struct {
		name  string
		score int
	}
	var matches []scored
	for _, name := range st.idx.names {
		lower := strings.ToLower(name)
		_, bare, scoped := strings.Cut(lower, "/")
		switch {
		case lower == q:
			matches = append(matches, scored{name, 0})
		case strings.HasPrefix(lower, q):
			matches = append(matches, scored{name, 1})
		case scoped && strings.HasPrefix(bare, q):
			matches = append(matches, scored{name, 2})
		case strings.Contains(lower, q):
			matches = append(matches, scored{name, 3})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score < matches[j].score })
	if len(matches) > maxSearchHits {
		matches = matches[:maxSearchHits]
	}
	hits := make([]SearchHit, len(matches))
	for i, m := range matches {
		hits[i] = st.hit(m.name)
	}
	writeJSON(w, hits)
}

func (st *state) hit(name string) SearchHit {
	set := map[string]bool{}
	for _, n := range st.idx.byName[name] {
		set[n.Version] = true
	}
	return SearchHit{Name: name, Versions: sortedVersions(st.graph, set), Instances: len(st.idx.byName[name]), Direct: st.idx.direct[name]}
}

// pkg returns everything the focus mode needs about one package.
func (s *Server) pkg(w http.ResponseWriter, r *http.Request) {
	st := s.cur()
	name := st.graph.CanonicalName(r.URL.Query().Get("name"))
	version := r.URL.Query().Get("version")
	if name == "" || len(name) > maxQueryLen {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	all := st.idx.byName[name]
	if len(all) == 0 {
		writeError(w, http.StatusNotFound, name+" is not installed")
		return
	}
	g := st.graph
	d := PackageDetail{Name: name, Version: version, Nodes: map[string]NodeRef{}}
	versions := map[string]bool{}
	var instances []*model.Node
	for _, n := range all {
		versions[n.Version] = true
		if version == "" || n.Version == version {
			instances = append(instances, n)
		}
	}
	d.Versions = sortedVersions(g, versions)
	if len(instances) == 0 {
		writeError(w, http.StatusNotFound, name+"@"+version+" is not installed")
		return
	}
	first := instances[0]
	d.Peers = first.Peers
	d.Deprecated = first.Deprecated
	for p, opt := range first.OptionalPeers {
		if opt {
			d.OptionalPeers = append(d.OptionalPeers, p)
		}
	}
	sort.Strings(d.OptionalPeers)

	ref := func(id string) {
		if _, ok := d.Nodes[id]; !ok {
			if n := g.Node(id); n != nil {
				d.Nodes[id] = nodeRef(n)
			}
		}
	}
	for _, n := range instances {
		d.Instances = append(d.Instances, n.ID)
		ref(n.ID)
		for _, e := range g.In(n.ID) {
			d.Dependents = append(d.Dependents, edgeRef(e))
			ref(e.From)
		}
		for _, e := range g.Out(n.ID) {
			d.Dependencies = append(d.Dependencies, edgeRef(e))
			ref(e.To)
		}
	}
	why := graph.Why(g, name, graph.WhyOptions{MaxPaths: maxChains, Version: version})
	d.Truncated = why.Truncated
	for _, p := range why.Paths {
		c := Chain{Workspace: p.Workspace}
		ref(p.Workspace)
		for _, h := range p.Hops {
			c.Hops = append(c.Hops, edgeRef(h))
			ref(h.From)
			ref(h.To)
		}
		d.Chains = append(d.Chains, c)
	}
	if st.refs != nil {
		d.Usage = st.usage(d.Instances)
	}
	d.Dependents = nonNil(d.Dependents)
	d.Dependencies = nonNil(d.Dependencies)
	d.Chains = nonNil(d.Chains)
	writeJSON(w, d)
}

// usage lists the code references to the given instances.
func (st *state) usage(instances []string) *Usage {
	found := st.refs.To(instances...)
	u := &Usage{Symbols: []SymbolUse{}, References: []CodeRef{}}
	files := map[string]bool{}
	for _, r := range found {
		files[r.File] = true
	}
	u.Files = len(files)
	for _, sym := range refs.Symbols(found) {
		u.Symbols = append(u.Symbols, SymbolUse{Name: sym.Name, Files: sym.Files, TypeOnly: sym.TypeOnly})
	}
	if len(found) > maxReferences {
		found, u.Truncated = found[:maxReferences], true
	}
	for _, r := range found {
		u.References = append(u.References, codeRef(st.graph, r))
	}
	return u
}

// codeRef maps a reference; Version is empty when the import is undeclared.
func codeRef(g *model.Graph, r model.Reference) CodeRef {
	c := CodeRef{
		File: r.File, Line: r.Line, Workspace: r.Workspace, Specifier: r.Specifier, Kind: r.Kind,
		Symbols: nonNil(r.Symbols), TypeOnly: r.TypeOnly, ViaRoot: r.ViaRoot,
	}
	if n := g.Node(r.Workspace); n != nil {
		c.Workspace = n.Label()
	}
	if n := g.Node(r.Target); n != nil {
		c.Version = n.Version
	}
	return c
}

func nodeRef(n *model.Node) NodeRef {
	return NodeRef{ID: n.ID, Kind: string(n.Kind), Name: n.Name, Version: n.Version, Path: n.Path, Label: n.Label()}
}

func edgeRef(e model.Edge) EdgeRef {
	return EdgeRef{From: e.From, To: e.To, Kind: string(e.Kind), Alias: e.Alias, Specifier: e.Specifier}
}

func dependentLabels(g *model.Graph, instances []*model.Node, version string) []string {
	set := map[string]bool{}
	for _, n := range instances {
		if n.Version != version {
			continue
		}
		for _, e := range g.In(n.ID) {
			set[g.Node(e.From).Label()] = true
		}
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

func sortedVersions(g *model.Graph, set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return g.CompareVersions(out[i], out[j]) < 0 })
	return out
}

// splitLabel splits "name@version" (name may be scoped).
func splitLabel(label string) (name, version string) {
	i := strings.LastIndex(label, "@")
	if i <= 0 {
		return label, ""
	}
	return label[:i], label[i+1:]
}

// nonNil makes empty lists encode as [] instead of null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
