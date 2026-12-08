// Package pnpm reads pnpm-lock.yaml (lockfile format 9.x, used by pnpm 9+).
package pnpm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/npmsemver"
)

// FileName is the lockfile pnpm writes at the workspace root.
const FileName = "pnpm-lock.yaml"

// ErrUnsupportedVersion is returned for lockfile formats older than 9.0.
var ErrUnsupportedVersion = errors.New("unsupported pnpm lockfile version (deplens reads 9.x, written by pnpm 9 and later)")

// maxLockfileSize protects against pathological inputs.
const maxLockfileSize = 256 << 20 // 256 MiB

// Adapter implements lockfile.Adapter for pnpm.
type Adapter struct{}

// Name implements lockfile.Adapter.
func (Adapter) Name() string { return "pnpm" }

// Detect implements lockfile.Adapter.
func (Adapter) Detect(root string) bool {
	info, err := os.Stat(filepath.Join(root, FileName))
	return err == nil && info.Mode().IsRegular()
}

// Load implements lockfile.Adapter. It reads pnpm-lock.yaml and, to name the
// workspaces, each importer's package.json (best effort).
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
	return Build(lf, func(importer string) string { return workspaceName(root, importer) })
}

// File is the subset of pnpm-lock.yaml deplens uses.
type File struct {
	LockfileVersion string                     `yaml:"lockfileVersion"`
	Importers       map[string]Importer        `yaml:"importers"`
	Packages        map[string]PackageMeta     `yaml:"packages"`
	Snapshots       map[string]Snapshot        `yaml:"snapshots"`
	Catalogs        map[string]map[string]Spec `yaml:"catalogs"`
}

// Importer is a workspace entry under `importers`.
type Importer struct {
	Dependencies         map[string]Spec `yaml:"dependencies"`
	DevDependencies      map[string]Spec `yaml:"devDependencies"`
	OptionalDependencies map[string]Spec `yaml:"optionalDependencies"`
}

// Spec is a requested range and what it resolved to.
type Spec struct {
	Specifier string `yaml:"specifier"`
	Version   string `yaml:"version"`
}

// PackageMeta is an entry under `packages` (one per name@version).
type PackageMeta struct {
	PeerDependencies     map[string]string `yaml:"peerDependencies"`
	PeerDependenciesMeta map[string]struct {
		Optional bool `yaml:"optional"`
	} `yaml:"peerDependenciesMeta"`
	Deprecated string `yaml:"deprecated"`
}

// Snapshot is an entry under `snapshots` (one per installed instance).
type Snapshot struct {
	Dependencies         map[string]string `yaml:"dependencies"`
	OptionalDependencies map[string]string `yaml:"optionalDependencies"`
}

// Parse decodes a pnpm lockfile. pnpm may prepend extra YAML documents (e.g.
// for its own version management); the document with `lockfileVersion` and
// `importers` is used.
func Parse(r io.Reader) (*File, error) {
	dec := yaml.NewDecoder(r)
	for {
		var lf File
		err := dec.Decode(&lf)
		if errors.Is(err, io.EOF) {
			return nil, errors.New("no lockfile document with importers found")
		}
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", FileName, err)
		}
		if lf.Importers == nil {
			continue
		}
		if !strings.HasPrefix(lf.LockfileVersion, "9.") {
			return nil, fmt.Errorf("%w: found %q", ErrUnsupportedVersion, lf.LockfileVersion)
		}
		return &lf, nil
	}
}

// Build converts a parsed lockfile into a graph. nameOf returns the package
// name of an importer path, or "" if unknown.
func Build(lf *File, nameOf func(importer string) string) (*model.Graph, error) {
	g := model.NewGraph("pnpm", lf.LockfileVersion)
	g.Versions = npmsemver.Scheme{}
	b := builder{lf: lf, g: g}

	importers := sortedKeys(lf.Importers)
	for _, p := range importers {
		name := ""
		if nameOf != nil {
			name = nameOf(p)
		}
		g.AddNode(&model.Node{ID: WorkspaceID(p), Kind: model.KindWorkspace, Name: name, Path: p})
	}
	for _, p := range importers {
		imp := lf.Importers[p]
		from := WorkspaceID(p)
		b.importerDeps(from, p, imp.Dependencies, model.DepProd)
		b.importerDeps(from, p, imp.DevDependencies, model.DepDev)
		b.importerDeps(from, p, imp.OptionalDependencies, model.DepOptional)
	}
	for _, key := range sortedKeys(lf.Snapshots) {
		snap := lf.Snapshots[key]
		src := b.packageNode(key)
		b.snapshotDeps(src, snap.Dependencies, model.DepProd)
		b.snapshotDeps(src, snap.OptionalDependencies, model.DepOptional)
	}
	return g, nil
}

// WorkspaceID is the node ID of a workspace (importer path).
func WorkspaceID(importer string) string { return model.WorkspaceID(importer) }

type builder struct {
	lf *File
	g  *model.Graph
}

func (b *builder) importerDeps(from, importer string, deps map[string]Spec, kind model.DepKind) {
	for _, name := range sortedKeys(deps) {
		spec := deps[name]
		to, alias := b.resolve(importer, name, spec.Version)
		if to == nil {
			continue
		}
		b.g.AddEdge(model.Edge{From: from, To: to.ID, Kind: kind, Alias: alias, Specifier: spec.Specifier})
	}
}

func (b *builder) snapshotDeps(src *model.Node, deps map[string]string, kind model.DepKind) {
	for _, name := range sortedKeys(deps) {
		to, alias := b.resolve("", name, deps[name])
		if to == nil {
			continue
		}
		k := kind
		if _, isPeer := src.Peers[name]; isPeer {
			k = model.DepPeer
		}
		b.g.AddEdge(model.Edge{From: src.ID, To: to.ID, Kind: k, Alias: alias})
	}
}

// resolve maps a dependency reference to its target node.
//
//	"19.1.0"                      -> react@19.1.0
//	"15.3.0(react@19.1.0)"        -> next@15.3.0(react@19.1.0)
//	"string-width@4.2.3"          -> string-width@4.2.3 (alias)
//	"link:../../packages/ui"      -> the workspace at that path
func (b *builder) resolve(importer, name, ref string) (node *model.Node, alias string) {
	if rel, ok := strings.CutPrefix(ref, "link:"); ok {
		if importer == "" {
			return nil, ""
		}
		target := path.Clean(path.Join(importer, rel))
		return b.g.Node(WorkspaceID(target)), ""
	}
	key := name + "@" + ref
	if isAliasRef(ref) {
		key = ref
	}
	n := b.packageNode(key)
	if n.Name != name {
		alias = name
	}
	return n, alias
}

// isAliasRef reports whether ref names its own package ("pkg@1.0.0") rather
// than being a bare version.
func isAliasRef(ref string) bool {
	base, _, _ := strings.Cut(ref, "(")
	return strings.LastIndex(base, "@") > 0
}

// packageNode returns (creating if needed) the node for a snapshot key.
func (b *builder) packageNode(key string) *model.Node {
	if n := b.g.Node(key); n != nil {
		return n
	}
	name, version := SplitKey(key)
	n := &model.Node{ID: key, Kind: model.KindPackage, Name: name, Version: version}
	if meta, ok := b.lf.Packages[name+"@"+version]; ok {
		n.Peers = meta.PeerDependencies
		n.Deprecated = meta.Deprecated
		for peer, m := range meta.PeerDependenciesMeta {
			if m.Optional {
				if n.OptionalPeers == nil {
					n.OptionalPeers = map[string]bool{}
				}
				n.OptionalPeers[peer] = true
			}
		}
	}
	return b.g.AddNode(n)
}

// SplitKey splits a snapshot key into package name and version, dropping the
// peer suffix: "@scope/a@1.0.0(react@19.1.0)" -> "@scope/a", "1.0.0".
func SplitKey(key string) (name, version string) {
	base, _, _ := strings.Cut(key, "(")
	i := strings.LastIndex(base, "@")
	if i <= 0 {
		return base, ""
	}
	return base[:i], base[i+1:]
}

// workspaceName reads the "name" field of an importer's package.json.
func workspaceName(root, importer string) string {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(importer), "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return ""
	}
	return pkg.Name
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
