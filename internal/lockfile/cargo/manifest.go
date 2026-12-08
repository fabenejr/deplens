package cargo

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// ManifestName is the manifest of a package or workspace.
const ManifestName = "Cargo.toml"

// maxFileSize protects against pathological inputs.
const maxFileSize = 64 << 20 // 64 MiB

// manifest is the subset of Cargo.toml deplens uses.
type manifest struct {
	Package   *manifestPackage   `toml:"package"`
	Workspace *manifestWorkspace `toml:"workspace"`
	depTables
	Target map[string]depTables `toml:"target"`
}

type manifestPackage struct {
	Name string `toml:"name"`
	// Version is a string, or {workspace = true}.
	Version any `toml:"version"`
}

type manifestWorkspace struct {
	Members      []string       `toml:"members"`
	Exclude      []string       `toml:"exclude"`
	Dependencies map[string]any `toml:"dependencies"`
	Package      struct {
		Version string `toml:"version"`
	} `toml:"package"`
}

// depTables are the three dependency tables, which also appear under
// [target.<cfg>]. The underscore spellings are Cargo's old ones.
type depTables struct {
	Dependencies         map[string]any `toml:"dependencies"`
	DevDependencies      map[string]any `toml:"dev-dependencies"`
	OldDevDependencies   map[string]any `toml:"dev_dependencies"`
	BuildDependencies    map[string]any `toml:"build-dependencies"`
	OldBuildDependencies map[string]any `toml:"build_dependencies"`
}

type table int

const (
	tableNormal table = iota
	tableBuild
	tableDev
)

// declaration is one dependency written in a manifest, with what it inherits
// from the workspace already filled in.
type declaration struct {
	key      string // the name the code uses
	pkg      string // the package's real name
	req      string // version requirement, if written
	path     string // directory relative to the repository root, for path dependencies
	git      string // repository URL, for git dependencies
	optional bool
	table    table
}

// member is one workspace member.
type member struct {
	dir     string // relative to the repository root, "." for the root
	name    string
	version string
	deps    []declaration
}

// members lists the workspace of the manifest at the root of the repository:
// the root package, the "members" patterns, and every path dependency inside
// the repository, as Cargo does. Only directories inside the repository are
// read.
func members(root *os.Root) ([]member, error) {
	top, err := readManifest(root, ".")
	if err != nil {
		return nil, err
	}
	ws := top.Workspace
	if ws == nil {
		ws = &manifestWorkspace{}
	}

	var queue []string
	listed := map[string]bool{}
	if top.Package != nil {
		queue = append(queue, ".")
	}
	for _, pattern := range ws.Members {
		dir, ok := inside(".", pattern)
		if !ok {
			continue
		}
		matches, err := fs.Glob(root.FS(), dir)
		if err != nil {
			return nil, fmt.Errorf("%s: workspace member %q: %w", ManifestName, pattern, err)
		}
		for _, m := range matches {
			listed[m] = true
			queue = append(queue, m)
		}
	}
	excluded := func(dir string) bool {
		if listed[dir] {
			return false
		}
		return slices.ContainsFunc(ws.Exclude, func(e string) bool {
			e = path.Clean(e)
			return dir == e || strings.HasPrefix(dir, e+"/")
		})
	}

	var out []member
	seen := map[string]bool{}
	for i := 0; i < len(queue); i++ {
		dir := queue[i]
		if seen[dir] || excluded(dir) {
			continue
		}
		seen[dir] = true
		m := top
		if dir != "." {
			m, err = readManifest(root, dir)
			// A pattern such as "crates/*" can match a directory that is
			// not a package.
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		if m.Package == nil {
			continue
		}
		mem := member{dir: dir, name: m.Package.Name, version: packageVersion(m.Package, ws), deps: declarations(m, dir, ws)}
		out = append(out, mem)
		// Without [workspace], a package is the only member.
		if top.Workspace == nil {
			break
		}
		for _, d := range mem.deps {
			if d.path != "" {
				queue = append(queue, d.path)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].dir < out[j].dir })
	return out, nil
}

func packageVersion(p *manifestPackage, ws *manifestWorkspace) string {
	switch v := p.Version.(type) {
	case string:
		return v
	case map[string]any:
		return ws.Package.Version
	default:
		return "0.0.0" // Cargo's default when the field is left out
	}
}

// declarations lists every dependency of m, whose directory is dir.
func declarations(m *manifest, dir string, ws *manifestWorkspace) []declaration {
	var out []declaration
	add := func(t depTables) {
		for _, set := range []struct {
			deps  map[string]any
			table table
		}{
			{t.Dependencies, tableNormal},
			{t.BuildDependencies, tableBuild},
			{t.OldBuildDependencies, tableBuild},
			{t.DevDependencies, tableDev},
			{t.OldDevDependencies, tableDev},
		} {
			for _, key := range sortedKeys(set.deps) {
				d := declare(key, set.deps[key], dir)
				if inherits(set.deps[key]) {
					d = declare(key, ws.Dependencies[key], ".")
					d.optional = flag(set.deps[key], "optional")
				}
				d.table = set.table
				out = append(out, d)
			}
		}
	}
	add(m.depTables)
	for _, target := range sortedKeys(m.Target) {
		add(m.Target[target])
	}
	return out
}

// declare reads one dependency, written as a requirement or as a table, in
// the manifest of directory dir.
func declare(key string, value any, dir string) declaration {
	d := declaration{key: key, pkg: key}
	switch v := value.(type) {
	case string:
		d.req = v
	case map[string]any:
		if s := text(v, "package"); s != "" {
			d.pkg = s
		}
		d.req = text(v, "version")
		d.git = text(v, "git")
		d.optional = flag(v, "optional")
		if p := text(v, "path"); p != "" {
			// A path leading out of the repository stays empty: it is not
			// a member, and is found in the lockfile by name.
			d.path, _ = inside(dir, p)
		}
	}
	return d
}

// inside joins rel to dir and reports whether the result stays in the
// repository.
func inside(dir, rel string) (string, bool) {
	rel = strings.ReplaceAll(rel, `\`, "/")
	if path.IsAbs(rel) || strings.Contains(rel, ":") {
		return "", false
	}
	p := path.Join(dir, rel)
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

func inherits(value any) bool { return flag(value, "workspace") }

func flag(value any, key string) bool {
	m, _ := value.(map[string]any)
	b, _ := m[key].(bool)
	return b
}

func text(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func readManifest(root *os.Root, dir string) (*manifest, error) {
	name := path.Join(dir, ManifestName)
	var m manifest
	if err := decode(root, name, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// decode reads the TOML file at name, which os.Root keeps inside the
// repository even through symbolic links.
func decode(root *os.Root, name string, v any) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // read-only: a close error cannot lose data
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize))
	if err != nil {
		return err
	}
	if err := toml.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parse %s: %w", name, err)
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
