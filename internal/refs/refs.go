// Package refs connects the scanner's imports to the dependency graph: which
// file of which workspace imports which installed package, and which imports
// rely on a package the workspace never declared.
// See docs/adr/0005-symbol-level-code-references.md. What is particular to an
// ecosystem comes in as Rules (ADR-0022).
package refs

import (
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/scanner"
)

// Index holds every resolved reference of a repository.
type Index struct {
	Refs []model.Reference
	// Files is the number of scanned files that import anything.
	Files int
	// Undeclared lists packages imported by a workspace that declares
	// neither them nor, through the root, inherits them.
	Undeclared []Undeclared

	byTarget map[string][]int
}

// Undeclared is a package a workspace imports without declaring it.
type Undeclared struct {
	Workspace string `json:"workspace"` // node ID
	Package   string `json:"package"`
	// Installed is true when some version is in the lockfile, so the import
	// works only because the package manager happened to hoist it.
	Installed bool `json:"installed"`
	Files     int  `json:"files"`
	// First is the first reference, for "file:line" display.
	First model.Reference `json:"first"`
}

// Rules are what an ecosystem knows about resolving imports beyond what a
// workspace declares.
type Rules interface {
	// Providers names other declared dependencies that can satisfy imp,
	// tried in order after its own package name.
	Providers(imp model.Import) []string
	// Own reports whether imp is the code of the workspace at wsPath (a path
	// alias, for instance) rather than a package.
	Own(wsPath string, imp model.Import) bool
}

// Build resolves scanned files against g; nil rules add nothing to what the
// workspaces declare.
func Build(g *model.Graph, files []scanner.FileResult, rules Rules) *Index {
	r := newResolver(g, rules)
	idx := &Index{Files: len(files), byTarget: map[string][]int{}}
	type key struct{ ws, pkg string }
	undeclared := map[key]*Undeclared{}
	undeclaredFiles := map[key]map[string]bool{}

	for _, f := range files {
		ws := r.workspaceOf(f.Path)
		if ws == nil {
			continue
		}
		for _, imp := range f.Imports {
			if imp.Package == "" {
				continue
			}
			ref := model.Reference{
				File: f.Path, Line: imp.Line, Workspace: ws.node.ID, Package: imp.Package,
				Specifier: imp.Specifier, Kind: string(imp.Kind), Symbols: imp.Symbols, TypeOnly: imp.TypeOnly,
			}
			switch target, viaRoot, outcome := r.resolve(ws, imp); outcome {
			case resolved:
				ref.Target, ref.ViaRoot = target, viaRoot
				idx.byTarget[target] = append(idx.byTarget[target], len(idx.Refs))
				idx.Refs = append(idx.Refs, ref)
			case missing:
				k := key{ws.node.ID, imp.Package}
				u := undeclared[k]
				if u == nil {
					u = &Undeclared{Workspace: ws.node.ID, Package: imp.Package, Installed: r.installed[imp.Package], First: ref}
					undeclared[k] = u
					undeclaredFiles[k] = map[string]bool{}
				}
				undeclaredFiles[k][f.Path] = true
				idx.Refs = append(idx.Refs, ref)
			}
		}
	}
	for k, u := range undeclared {
		u.Files = len(undeclaredFiles[k])
		idx.Undeclared = append(idx.Undeclared, *u)
	}
	sort.Slice(idx.Undeclared, func(i, j int) bool {
		a, b := idx.Undeclared[i], idx.Undeclared[j]
		if a.Workspace != b.Workspace {
			return a.Workspace < b.Workspace
		}
		return a.Package < b.Package
	})
	return idx
}

// To returns the references that resolve to any of the given node IDs, in
// file order.
func (idx *Index) To(ids ...string) []model.Reference {
	var pos []int
	for _, id := range ids {
		pos = append(pos, idx.byTarget[id]...)
	}
	sort.Ints(pos)
	out := make([]model.Reference, len(pos))
	for i, p := range pos {
		out[i] = idx.Refs[p]
	}
	return out
}

type outcome int

const (
	internal outcome = iota // the workspace's own code or a sibling via an alias
	resolved
	missing
)

type workspace struct {
	node *model.Node
	// deps maps the name the workspace imports by to the node it resolves to.
	deps map[string]string
}

type resolver struct {
	workspaces []*workspace // deepest path first
	root       *workspace
	installed  map[string]bool
	rules      Rules
}

func newResolver(g *model.Graph, rules Rules) *resolver {
	r := &resolver{installed: map[string]bool{}, rules: rules}
	for _, n := range g.Nodes() {
		if n.Kind == model.KindPackage {
			r.installed[n.Name] = true
		}
	}
	for _, n := range g.Workspaces() {
		ws := &workspace{node: n, deps: map[string]string{}}
		for _, e := range g.Out(n.ID) {
			name := e.Alias
			if name == "" {
				name = g.Node(e.To).Name
			}
			if _, dup := ws.deps[name]; !dup || e.Kind != model.DepPeer {
				ws.deps[name] = e.To
			}
		}
		r.workspaces = append(r.workspaces, ws)
		if n.Path == "." {
			r.root = ws
		}
	}
	sort.SliceStable(r.workspaces, func(i, j int) bool {
		return depth(r.workspaces[i].node.Path) > depth(r.workspaces[j].node.Path)
	})
	return r
}

func depth(p string) int {
	if p == "." {
		return 0
	}
	return strings.Count(p, "/") + 1
}

// workspaceOf returns the deepest workspace containing file.
func (r *resolver) workspaceOf(file string) *workspace {
	for _, ws := range r.workspaces {
		p := ws.node.Path
		if p == "." || strings.HasPrefix(file, p+"/") {
			return ws
		}
	}
	return nil
}

// resolve follows the order a reader expects: what the workspace declares,
// then its own aliases, then what the repository root declares.
func (r *resolver) resolve(ws *workspace, imp model.Import) (target string, viaRoot bool, o outcome) {
	pkg := imp.Package
	if pkg == ws.node.Name {
		return "", false, internal // self-reference through the package name
	}
	if id, ok := ws.deps[pkg]; ok {
		return id, false, resolved
	}
	if r.rules != nil {
		for _, name := range r.rules.Providers(imp) {
			if id, ok := ws.deps[name]; ok {
				return id, false, resolved
			}
		}
		if r.rules.Own(ws.node.Path, imp) {
			return "", false, internal
		}
	}
	if r.root != nil && r.root != ws {
		if id, ok := r.root.deps[pkg]; ok {
			return id, true, resolved
		}
		if r.rules != nil && r.rules.Own(r.root.node.Path, imp) {
			return "", false, internal
		}
	}
	return "", false, missing
}

// SymbolUse is how many files import one export of a package.
type SymbolUse struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
	// TypeOnly is true when every import of the symbol is erased at runtime.
	TypeOnly bool `json:"typeOnly,omitempty"`
}

// Symbols summarizes which exports refs use, most used first. Side-effect
// imports count as no symbol.
func Symbols(refs []model.Reference) []SymbolUse {
	files := map[string]map[string]bool{}
	runtime := map[string]bool{}
	for _, r := range refs {
		for _, s := range r.Symbols {
			if files[s] == nil {
				files[s] = map[string]bool{}
			}
			files[s][r.File] = true
			if !r.TypeOnly {
				runtime[s] = true
			}
		}
	}
	out := make([]SymbolUse, 0, len(files))
	for s, f := range files {
		out = append(out, SymbolUse{Name: s, Files: len(f), TypeOnly: !runtime[s]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Files != out[j].Files {
			return out[i].Files > out[j].Files
		}
		return out[i].Name < out[j].Name
	})
	return out
}
