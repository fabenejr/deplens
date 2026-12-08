// Package uv reads uv.lock (lock format version 1).
//
// The lockfile is universal: it holds what every platform and Python version
// installs, so one package may appear at several versions. Workspace members
// are the packages named under [manifest], or else the project at the root.
// Only the lockfile is read: no package is installed, built or run.
package uv

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/pypi"
)

// FileName is the lockfile uv writes at the workspace root.
const FileName = "uv.lock"

// ErrUnsupportedVersion is returned for a lock format other than 1.
var ErrUnsupportedVersion = errors.New("unsupported uv.lock version (deplens reads version 1)")

// maxLockfileSize protects against pathological inputs.
const maxLockfileSize = 256 << 20 // 256 MiB

// noVersion stands for the version of a local package that computes it when
// built, which the lockfile therefore does not record.
const noVersion = "local"

// Adapter implements lockfile.Adapter for uv.
type Adapter struct{}

// Name implements lockfile.Adapter.
func (Adapter) Name() string { return "uv" }

// Detect implements lockfile.Adapter.
func (Adapter) Detect(root string) bool {
	info, err := os.Stat(filepath.Join(root, FileName))
	return err == nil && info.Mode().IsRegular()
}

// Load implements lockfile.Adapter.
func (Adapter) Load(root string) (*model.Graph, error) {
	f, err := os.Open(filepath.Join(root, FileName))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error cannot lose data
	lf, err := Parse(io.LimitReader(f, maxLockfileSize))
	if err != nil {
		return nil, err
	}
	return Build(lf), nil
}

// File is the subset of uv.lock deplens uses.
type File struct {
	Version  int       `toml:"version"`
	Manifest Manifest  `toml:"manifest"`
	Packages []Package `toml:"package"`
}

// Manifest lists the members, and what a workspace root without a project of
// its own asks for.
type Manifest struct {
	Members          []string                 `toml:"members"`
	Requirements     []Requirement            `toml:"requirements"`
	DependencyGroups map[string][]Requirement `toml:"dependency-groups"`
}

// Package is one [[package]] entry.
type Package struct {
	Name                 string                  `toml:"name"`
	Version              string                  `toml:"version"`
	Source               map[string]string       `toml:"source"`
	Dependencies         []Dependency            `toml:"dependencies"`
	OptionalDependencies map[string][]Dependency `toml:"optional-dependencies"`
	DevDependencies      map[string][]Dependency `toml:"dev-dependencies"`
	Metadata             struct {
		RequiresDist []Requirement            `toml:"requires-dist"`
		RequiresDev  map[string][]Requirement `toml:"requires-dev"`
	} `toml:"metadata"`
}

// Dependency points at another entry. Version and Source are written only
// when the name alone does not identify it.
type Dependency struct {
	Name    string            `toml:"name"`
	Version string            `toml:"version"`
	Source  map[string]string `toml:"source"`
	Extra   []string          `toml:"extra"`
}

// Requirement is a dependency as a project declares it.
type Requirement struct {
	Name      string   `toml:"name"`
	Specifier string   `toml:"specifier"`
	Marker    string   `toml:"marker"`
	Extras    []string `toml:"extras"`
}

// Parse decodes a uv.lock.
func Parse(r io.Reader) (*File, error) {
	var lf File
	if err := toml.NewDecoder(r).Decode(&lf); err != nil {
		return nil, fmt.Errorf("parse %s: %w", FileName, err)
	}
	if lf.Version != 1 {
		return nil, fmt.Errorf("%w: found %d", ErrUnsupportedVersion, lf.Version)
	}
	return &lf, nil
}

// Build converts a parsed lockfile into a graph.
//
// Edges of an extra are marked with it (model.Edge.Extra), and the edges that
// ask for extras say which (model.Edge.Requests).
func Build(lf *File) *model.Graph {
	g := model.NewGraph("uv", fmt.Sprint(lf.Version))
	g.Versions = pypi.Scheme{}
	g.Names = pypi.Normalize
	g.Forks = true
	b := builder{g: g, byName: map[string][]entry{}, edges: map[edgeKey]*edge{}}

	members := map[string]bool{}
	for _, name := range lf.Manifest.Members {
		members[pypi.Normalize(name)] = true
	}
	ids := make([]string, len(lf.Packages))
	for i, p := range lf.Packages {
		name := pypi.Normalize(p.Name)
		dir, local := localDir(p.Source)
		if local && (members[name] || (len(members) == 0 && dir == ".")) {
			n := g.AddNode(&model.Node{ID: model.WorkspaceID(dir), Kind: model.KindWorkspace, Name: name, Path: dir})
			ids[i] = n.ID
		} else {
			ids[i] = b.packageNode(name, p).ID
		}
		b.byName[name] = append(b.byName[name], entry{id: ids[i], version: p.Version, source: p.Source})
	}

	for i, p := range lf.Packages {
		b.packageDeps(ids[i], p)
	}
	b.manifestDeps(lf.Manifest)

	for _, k := range b.order {
		e := b.edges[k]
		g.AddEdge(model.Edge{
			From: k.from, To: k.to, Kind: k.kind, Specifier: e.specifier,
			Extra: join(e.extra), Requests: join(e.requests),
		})
	}
	return g
}

type entry struct {
	id      string
	version string
	source  map[string]string
}

// edgeKey is what makes two lockfile lines one edge.
type edgeKey struct {
	from, to string
	kind     model.DepKind
}

type edge struct {
	specifier string
	extra     map[string]bool
	requests  map[string]bool
}

type builder struct {
	g      *model.Graph
	byName map[string][]entry
	edges  map[edgeKey]*edge
	order  []edgeKey
}

func (b *builder) packageNode(name string, p Package) *model.Node {
	version := p.Version
	if version == "" {
		version = noVersion
	}
	id := name + "@" + version
	// The same version may come from two indexes, or two git commits.
	if b.g.Node(id) != nil {
		id += " (" + sourceText(p.Source) + ")"
	}
	return b.g.AddNode(&model.Node{ID: id, Kind: model.KindPackage, Name: name, Version: version})
}

func (b *builder) packageDeps(from string, p Package) {
	workspace := b.g.Node(from).Kind == model.KindWorkspace
	var declared []Requirement
	if workspace {
		declared = p.Metadata.RequiresDist
	}
	for _, d := range p.Dependencies {
		b.add(from, d, model.DepProd, "", plain(declared))
	}
	for _, extra := range sortedKeys(p.OptionalDependencies) {
		for _, d := range p.OptionalDependencies[extra] {
			b.add(from, d, model.DepOptional, pypi.Normalize(extra), ofExtra(declared, extra))
		}
	}
	if !workspace {
		return
	}
	for _, group := range sortedKeys(p.DevDependencies) {
		for _, d := range p.DevDependencies[group] {
			b.add(from, d, model.DepDev, "", p.Metadata.RequiresDev[group])
		}
	}
}

// add links from to what d points at. declared are the requirements d may
// come from, for the range the project wrote.
func (b *builder) add(from string, d Dependency, kind model.DepKind, extra string, declared []Requirement) {
	name := pypi.Normalize(d.Name)
	for _, c := range b.byName[name] {
		if (d.Version != "" && d.Version != c.version) || (d.Source != nil && !maps.Equal(d.Source, c.source)) {
			continue
		}
		b.link(from, c, kind, extra, d.Extra, specifier(declared, name, c.version))
	}
}

// manifestDeps links the dependencies of a root that is not a project: the
// lockfile has no package entry for it.
func (b *builder) manifestDeps(m Manifest) {
	if len(m.Requirements) == 0 && len(m.DependencyGroups) == 0 {
		return
	}
	root := b.g.AddNode(&model.Node{ID: model.WorkspaceID("."), Kind: model.KindWorkspace, Path: "."}).ID
	link := func(reqs []Requirement, kind model.DepKind) {
		for _, r := range reqs {
			for _, c := range b.byName[pypi.Normalize(r.Name)] {
				if b.g.Satisfies(r.Specifier, c.version) {
					b.link(root, c, kind, "", r.Extras, r.Specifier)
				}
			}
		}
	}
	link(m.Requirements, model.DepProd)
	for _, group := range sortedKeys(m.DependencyGroups) {
		link(m.DependencyGroups[group], model.DepDev)
	}
}

func (b *builder) link(from string, to entry, kind model.DepKind, extra string, requests []string, spec string) {
	// A project that asks for its own extras adds no dependency: uv lists
	// what they bring under the extra or group that asks.
	if to.id == from {
		return
	}
	k := edgeKey{from, to.id, kind}
	e := b.edges[k]
	if e == nil {
		e = &edge{extra: map[string]bool{}, requests: map[string]bool{}}
		b.edges[k] = e
		b.order = append(b.order, k)
	}
	if e.specifier == "" {
		e.specifier = spec
	}
	if extra != "" {
		e.extra[extra] = true
	}
	for _, r := range requests {
		e.requests[pypi.Normalize(r)] = true
	}
}

// plain are the requirements that need no extra.
func plain(reqs []Requirement) []Requirement {
	var out []Requirement
	for _, r := range reqs {
		if !strings.Contains(r.Marker, "extra == ") {
			out = append(out, r)
		}
	}
	return out
}

func ofExtra(reqs []Requirement, extra string) []Requirement {
	var out []Requirement
	for _, r := range reqs {
		if strings.Contains(r.Marker, "extra == '"+extra+"'") {
			out = append(out, r)
		}
	}
	return out
}

// specifier is the range declared for name. A project may declare one per
// environment: the one version is inside wins.
func specifier(reqs []Requirement, name, version string) string {
	first := ""
	for _, r := range reqs {
		if pypi.Normalize(r.Name) != name || r.Specifier == "" {
			continue
		}
		if (pypi.Scheme{}).Satisfies(r.Specifier, version) {
			return r.Specifier
		}
		if first == "" {
			first = r.Specifier
		}
	}
	return first
}

// localDir is the directory, relative to the root, of a package whose source
// is in the repository.
func localDir(source map[string]string) (string, bool) {
	for _, kind := range []string{"editable", "virtual", "directory"} {
		if dir, ok := source[kind]; ok {
			return path.Clean(filepath.ToSlash(dir)), true
		}
	}
	return "", false
}

func sourceText(source map[string]string) string {
	parts := make([]string, 0, len(source))
	for _, k := range sortedKeys(source) {
		parts = append(parts, k+" "+source[k])
	}
	return strings.Join(parts, ", ")
}

func join(set map[string]bool) string { return strings.Join(sortedKeys(set), ",") }

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
