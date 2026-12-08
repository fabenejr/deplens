// Package npm reads package-lock.json (lockfileVersion 2 and 3, written by
// npm 7 and later).
//
// npm records an installed tree: each key under "packages" is a folder
// ("node_modules/a/node_modules/b"). Dependencies are not resolved in the
// file, so deplens resolves them the way Node.js does: from the dependent's
// folder, look in node_modules, then in each parent folder's node_modules.
package npm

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

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/npmsemver"
)

// FileName is the lockfile npm writes at the project root.
const FileName = "package-lock.json"

// ErrUnsupportedVersion is returned for lockfile version 1 (npm 6 and older).
var ErrUnsupportedVersion = errors.New("unsupported npm lockfile version (deplens reads lockfileVersion 2 and 3, written by npm 7 and later)")

// maxLockfileSize protects against pathological inputs.
const maxLockfileSize = 256 << 20 // 256 MiB

// Adapter implements lockfile.Adapter for npm.
type Adapter struct{}

// Name implements lockfile.Adapter.
func (Adapter) Name() string { return "npm" }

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

// File is the subset of package-lock.json deplens uses.
type File struct {
	LockfileVersion int              `json:"lockfileVersion"`
	Packages        map[string]Entry `json:"packages"`
}

// Entry is one folder of the installed tree, or a workspace.
type Entry struct {
	Name                 string            `json:"name"`
	Version              string            `json:"version"`
	Resolved             string            `json:"resolved"`
	Link                 bool              `json:"link"`
	Deprecated           string            `json:"deprecated"`
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	PeerDependenciesMeta map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta"`
}

// Parse decodes a package-lock.json.
func Parse(r io.Reader) (*File, error) {
	var lf File
	if err := json.NewDecoder(r).Decode(&lf); err != nil {
		return nil, fmt.Errorf("parse %s: %w", FileName, err)
	}
	if lf.LockfileVersion < 2 || lf.Packages == nil {
		return nil, fmt.Errorf("%w: found %d", ErrUnsupportedVersion, lf.LockfileVersion)
	}
	return &lf, nil
}

// Build converts a parsed lockfile into a graph.
//
// Workspaces are the root ("") and every key outside node_modules. Each
// distinct name@version becomes one package node, even when npm installed it
// in several folders (npm has no peer-specific copies, unlike pnpm).
func Build(lf *File) *model.Graph {
	g := model.NewGraph("npm", fmt.Sprint(lf.LockfileVersion))
	g.Versions = npmsemver.Scheme{}
	b := builder{lf: lf, g: g, folder: map[string]string{}, seen: map[model.Edge]bool{}}

	keys := sortedKeys(lf.Packages)
	for _, k := range keys {
		e := lf.Packages[k]
		if isWorkspaceKey(k) {
			p := workspacePath(k)
			g.AddNode(&model.Node{ID: model.WorkspaceID(p), Kind: model.KindWorkspace, Name: e.Name, Path: p})
			b.folder[k] = model.WorkspaceID(p)
		}
	}
	for _, k := range keys {
		e := lf.Packages[k]
		if isWorkspaceKey(k) || e.Link {
			continue
		}
		b.folder[k] = b.packageNode(k, e).ID
	}
	// Links (workspace symlinks in node_modules) point at another folder.
	for _, k := range keys {
		if e := lf.Packages[k]; e.Link {
			if id, ok := b.folder[path.Clean(e.Resolved)]; ok {
				b.folder[k] = id
			} else if e.Resolved == "" || e.Resolved == "." {
				b.folder[k] = model.WorkspaceID(".")
			}
		}
	}

	for _, k := range keys {
		e := lf.Packages[k]
		if e.Link {
			continue
		}
		from := b.folder[k]
		if isWorkspaceKey(k) {
			b.deps(from, k, e.Dependencies, model.DepProd, true)
			b.deps(from, k, e.DevDependencies, model.DepDev, true)
			b.deps(from, k, e.OptionalDependencies, model.DepOptional, true)
			// npm 7+ installs a workspace's own peers too.
			b.deps(from, k, e.PeerDependencies, model.DepPeer, true)
			continue
		}
		b.deps(from, k, e.Dependencies, model.DepProd, false)
		b.deps(from, k, e.OptionalDependencies, model.DepOptional, false)
		b.deps(from, k, e.PeerDependencies, model.DepPeer, false)
	}
	return g
}

type builder struct {
	lf *File
	g  *model.Graph
	// folder maps a lockfile key to its node ID.
	folder map[string]string
	// seen dedupes edges: one name@version installed in several folders is
	// one node, wired with the union of what each copy resolves to.
	seen map[model.Edge]bool
}

func (b *builder) deps(from, key string, deps map[string]string, kind model.DepKind, workspace bool) {
	for _, name := range sortedKeys(deps) {
		target, ok := b.resolve(key, name)
		if !ok {
			continue // not installed: platform-specific optional, or a missing peer
		}
		to := b.g.Node(b.folder[target])
		if to == nil {
			continue
		}
		e := model.Edge{From: from, To: to.ID, Kind: kind}
		if to.Kind == model.KindPackage && to.Name != name {
			e.Alias = name
		}
		if workspace {
			e.Specifier = deps[name]
		}
		if !b.seen[e] {
			b.seen[e] = true
			b.g.AddEdge(e)
		}
	}
}

// resolve finds the folder Node.js would load name from, starting at the
// folder key: key/node_modules/name, then each parent's node_modules.
func (b *builder) resolve(key, name string) (string, bool) {
	dir := key
	for {
		var candidate string
		if dir == "" {
			candidate = "node_modules/" + name
		} else {
			candidate = dir + "/node_modules/" + name
		}
		if _, ok := b.folder[candidate]; ok {
			return candidate, true
		}
		if dir == "" {
			return "", false
		}
		dir = parentDir(dir)
	}
}

func parentDir(dir string) string {
	p := path.Dir(dir)
	if p == "." || p == "/" {
		return ""
	}
	return p
}

func (b *builder) packageNode(key string, e Entry) *model.Node {
	name := e.Name
	if name == "" {
		name = nameFromKey(key)
	}
	n := &model.Node{ID: name + "@" + e.Version, Kind: model.KindPackage, Name: name, Version: e.Version}
	if existing := b.g.Node(n.ID); existing != nil {
		return existing
	}
	n.Peers = e.PeerDependencies
	n.Deprecated = e.Deprecated
	for peer, m := range e.PeerDependenciesMeta {
		if m.Optional {
			if n.OptionalPeers == nil {
				n.OptionalPeers = map[string]bool{}
			}
			n.OptionalPeers[peer] = true
		}
	}
	return b.g.AddNode(n)
}

// isWorkspaceKey reports whether key is the root or a workspace folder
// rather than an installed package.
func isWorkspaceKey(key string) bool {
	return key == "" || !strings.Contains("/"+key, "/node_modules/")
}

func workspacePath(key string) string {
	if key == "" {
		return "."
	}
	return key
}

// nameFromKey returns the package folder name after the last node_modules:
// "node_modules/a/node_modules/@s/b" -> "@s/b".
func nameFromKey(key string) string {
	i := strings.LastIndex(key, "node_modules/")
	return key[i+len("node_modules/"):]
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
