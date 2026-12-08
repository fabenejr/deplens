// Package cargo reads Cargo.lock, and the Cargo.toml of each workspace member
// for what the lockfile leaves out: which packages are the workspace, and the
// kind, requirement and rename of each direct dependency. Cargo is never run
// (ADR-0024).
package cargo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fabenejr/deplens/internal/cargosemver"
	"github.com/fabenejr/deplens/internal/model"
)

// FileName is the lockfile Cargo writes at the workspace root.
const FileName = "Cargo.lock"

// maxVersion is the newest lockfile format deplens knows.
const maxVersion = 4

// Errors Load can return, wrapped with detail.
var (
	ErrUnsupportedVersion = errors.New("unsupported Cargo.lock version (deplens reads versions 1 to 4)")
	ErrStale              = errors.New("the lockfile does not match Cargo.toml; run 'cargo update --workspace'")
)

// Adapter implements lockfile.Adapter for Cargo.
type Adapter struct{}

// Name implements lockfile.Adapter.
func (Adapter) Name() string { return "cargo" }

// Detect implements lockfile.Adapter.
func (Adapter) Detect(root string) bool {
	info, err := os.Stat(filepath.Join(root, FileName))
	return err == nil && info.Mode().IsRegular()
}

type lockFile struct {
	Version int           `toml:"version"`
	Package []lockPackage `toml:"package"`
}

type lockPackage struct {
	Name    string `toml:"name"`
	Version string `toml:"version"`
	// Source is empty for workspace members and path dependencies.
	Source string `toml:"source"`
	// Dependencies are "name", "name version" or "name version (source)",
	// as short as it can be while naming one package.
	Dependencies []string `toml:"dependencies"`
}

// Load implements lockfile.Adapter.
func (Adapter) Load(dir string) (*model.Graph, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }() // read-only: a close error cannot lose data
	var lf lockFile
	if err := decode(root, FileName, &lf); err != nil {
		return nil, err
	}
	// Versions 1 and 2 are not written in the file.
	if lf.Version == 0 {
		lf.Version = 1
	}
	if lf.Version > maxVersion {
		return nil, fmt.Errorf("%w: found %d", ErrUnsupportedVersion, lf.Version)
	}
	ws, err := members(root)
	if err != nil {
		return nil, err
	}
	return build(&lf, ws)
}

type builder struct {
	g      *model.Graph
	byName map[string][]*lockPackage
	nodes  map[*lockPackage]*model.Node
}

func build(lf *lockFile, ws []member) (*model.Graph, error) {
	g := model.NewGraph("cargo", fmt.Sprint(lf.Version))
	g.Versions = cargosemver.Scheme{}
	b := builder{g: g, byName: map[string][]*lockPackage{}, nodes: map[*lockPackage]*model.Node{}}
	count := map[string]int{}
	for i := range lf.Package {
		p := &lf.Package[i]
		b.byName[p.Name] = append(b.byName[p.Name], p)
		count[p.Name+"@"+p.Version]++
	}

	locked := make([]*lockPackage, len(ws))
	for i, m := range ws {
		p := b.memberEntry(m)
		if p == nil {
			return nil, fmt.Errorf("%w: %s is not in it", ErrStale, m.name)
		}
		locked[i] = p
		b.nodes[p] = g.AddNode(&model.Node{ID: model.WorkspaceID(m.dir), Kind: model.KindWorkspace, Name: m.name, Path: m.dir})
	}
	for i := range lf.Package {
		p := &lf.Package[i]
		if b.nodes[p] != nil {
			continue
		}
		id := p.Name + "@" + p.Version
		if count[id] > 1 { // the same version from several sources
			id += " (" + p.Source + ")"
		}
		b.nodes[p] = g.AddNode(&model.Node{ID: id, Kind: model.KindPackage, Name: p.Name, Version: p.Version})
	}

	done := map[*lockPackage]bool{}
	for i, m := range ws {
		done[locked[i]] = true
		b.memberEdges(locked[i], m)
	}
	// The lockfile does not say whether a dependency of a dependency is a
	// normal or a build one. Their dev-dependencies are not in it.
	for i := range lf.Package {
		p := &lf.Package[i]
		if done[p] {
			continue
		}
		for _, dep := range b.dependencies(p) {
			b.edge(p, dep, model.Edge{Kind: model.DepProd})
		}
	}
	return g, nil
}

// memberEntry finds the lockfile entry of a workspace member.
func (b *builder) memberEntry(m member) *lockPackage {
	var local []*lockPackage
	for _, p := range b.byName[m.name] {
		if p.Source != "" {
			continue
		}
		if p.Version == m.version {
			return p
		}
		local = append(local, p)
	}
	if len(local) == 1 { // the version changed since the last lock
		return local[0]
	}
	return nil
}

// dependencies resolves the "dependencies" list of a lockfile entry.
func (b *builder) dependencies(p *lockPackage) []*lockPackage {
	var out []*lockPackage
	for _, ref := range p.Dependencies {
		name, rest, _ := strings.Cut(ref, " ")
		version, source, _ := strings.Cut(rest, " ")
		source = strings.Trim(source, "()")
		var found []*lockPackage
		for _, c := range b.byName[name] {
			if (version == "" || c.Version == version) && (source == "" || trimRevision(c.Source) == trimRevision(source)) {
				found = append(found, c)
			}
		}
		// A reference without a source means the local package when a
		// registry one has the same name and version.
		if len(found) > 1 {
			if i := slices.IndexFunc(found, func(c *lockPackage) bool { return c.Source == "" }); i >= 0 {
				found = found[i : i+1]
			}
		}
		if len(found) > 0 {
			out = append(out, found[0])
		}
	}
	return out
}

// trimRevision drops the commit of a git source, which old lockfiles leave
// out of dependency references.
func trimRevision(source string) string {
	s, _, _ := strings.Cut(source, "#")
	return s
}

func (b *builder) edge(from, to *lockPackage, e model.Edge) {
	if from == to { // a member can dev-depend on itself to turn features on
		return
	}
	e.From, e.To = b.nodes[from].ID, b.nodes[to].ID
	b.g.AddEdge(e)
}

// memberEdges adds the dependencies of a workspace member: the lockfile says
// what each resolves to, its manifest says how it is declared.
func (b *builder) memberEdges(p *lockPackage, m member) {
	deps := b.dependencies(p)
	declared := map[*lockPackage]bool{}
	type link struct {
		to    *lockPackage
		alias string
		kind  model.DepKind
	}
	var order []link
	specifiers := map[link]string{}
	for _, d := range m.deps {
		to := b.target(deps, d)
		if to == nil { // optional and not resolved, or the lockfile is stale
			continue
		}
		declared[to] = true
		l := link{to: to, kind: kindOf(d)}
		if d.key != d.pkg {
			l.alias = d.key
		}
		if _, ok := specifiers[l]; !ok {
			order = append(order, l)
			specifiers[l] = d.req
		}
	}
	has := func(l link, kind model.DepKind) bool {
		l.kind = kind
		_, ok := specifiers[l]
		return ok
	}
	for _, l := range order {
		// A normal dependency already covers the same one declared as
		// optional (on another target) or as a dev-dependency.
		if (l.kind == model.DepOptional || l.kind == model.DepDev) && has(l, model.DepProd) {
			continue
		}
		b.edge(p, l.to, model.Edge{Kind: l.kind, Alias: l.alias, Specifier: specifiers[l]})
	}
	// Whatever the manifest does not explain is still a dependency.
	for _, dep := range deps {
		if !declared[dep] {
			b.edge(p, dep, model.Edge{Kind: model.DepProd})
		}
	}
}

// kindOf is the edge kind of a declaration. An optional dependency is one a
// feature turns on.
func kindOf(d declaration) model.DepKind {
	switch {
	case d.table == tableDev:
		return model.DepDev
	case d.table == tableBuild:
		return model.DepBuild
	case d.optional:
		return model.DepOptional
	default:
		return model.DepProd
	}
}

// target picks, among the resolved dependencies of a member, the one a
// declaration means. Several share a name when two versions are renamed.
func (b *builder) target(deps []*lockPackage, d declaration) *lockPackage {
	var named []*lockPackage
	for _, p := range deps {
		if p.Name == d.pkg {
			named = append(named, p)
		}
	}
	if len(named) < 2 {
		if len(named) == 1 {
			return named[0]
		}
		return nil
	}
	var best *lockPackage
	bestScore := -1
	for _, p := range named {
		score := 0
		if fromSource(p, d) {
			score += 2
		}
		if b.g.Satisfies(d.req, p.Version) {
			score++
		}
		if score > bestScore || score == bestScore && b.g.CompareVersions(p.Version, best.Version) > 0 {
			best, bestScore = p, score
		}
	}
	return best
}

// fromSource reports whether p comes from the kind of place d asks for.
func fromSource(p *lockPackage, d declaration) bool {
	switch {
	case d.git != "":
		url, _, _ := strings.Cut(trimRevision(strings.TrimPrefix(p.Source, "git+")), "?")
		return strings.HasPrefix(p.Source, "git+") && url == d.git
	case d.path != "":
		return p.Source == ""
	default:
		return strings.HasPrefix(p.Source, "registry+") || strings.HasPrefix(p.Source, "sparse+")
	}
}
