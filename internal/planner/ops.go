package planner

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
)

// OpKind is a kind of planned change.
type OpKind string

// Supported changes (ADR-0007: only manifests and the pnpm catalog are written).
const (
	OpUpdate  OpKind = "update"  // set a new range where the package is declared
	OpRemove  OpKind = "remove"  // remove the package from the workspaces
	OpReplace OpKind = "replace" // swap a package for another one
	OpAlign   OpKind = "align"   // one range for every workspace (fixes drift)
	OpCatalog OpKind = "catalog" // move the range to the pnpm catalog
)

// Op is a change requested by the user.
type Op struct {
	Kind    OpKind `json:"kind"`
	Package string `json:"package"`
	// Spec is the new range (update, replace; optional for align and catalog,
	// where it defaults to the range of the highest version in use).
	Spec string `json:"spec,omitempty"`
	// With is the replacement package (replace).
	With string `json:"with,omitempty"`
	// Workspaces limits the change to these workspace paths; empty means
	// every workspace that declares the package.
	Workspaces []string `json:"workspaces,omitempty"`
}

// Errors returned for ops that cannot be planned.
var (
	ErrInvalidOp   = errors.New("invalid change")
	ErrNotDeclared = errors.New("no workspace declares the package")
	ErrNoChange    = errors.New("nothing would change")
)

// Validate checks the op's fields; it does not look at the repository.
func (o Op) Validate() error {
	if !validPackageName(o.Package) {
		return fmt.Errorf("%w: %q is not a valid package name", ErrInvalidOp, o.Package)
	}
	switch o.Kind {
	case OpUpdate:
		if o.Spec == "" {
			return fmt.Errorf("%w: update needs a version range", ErrInvalidOp)
		}
	case OpReplace:
		if !validPackageName(o.With) || o.With == o.Package {
			return fmt.Errorf("%w: replace needs another valid package name", ErrInvalidOp)
		}
		if o.Spec == "" {
			return fmt.Errorf("%w: replace needs a version range for %s", ErrInvalidOp, o.With)
		}
	case OpRemove, OpAlign, OpCatalog:
	default:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidOp, o.Kind)
	}
	if o.Spec != "" && !validSpec(o.Spec) {
		return fmt.Errorf("%w: %q is not a valid range", ErrInvalidOp, o.Spec)
	}
	for _, w := range o.Workspaces {
		if w == "" || strings.Contains(w, "..") || strings.HasPrefix(w, "/") || strings.Contains(w, `\`) {
			return fmt.Errorf("%w: %q is not a workspace path", ErrInvalidOp, w)
		}
	}
	return nil
}

// Title describes the op in one sentence.
func (o Op) Title() string {
	where := ""
	if len(o.Workspaces) > 0 {
		where = " in " + strings.Join(o.Workspaces, ", ")
	}
	switch o.Kind {
	case OpUpdate:
		return fmt.Sprintf("Update %s to %s%s", o.Package, o.Spec, where)
	case OpRemove:
		return fmt.Sprintf("Remove %s%s", o.Package, where)
	case OpReplace:
		return fmt.Sprintf("Replace %s with %s@%s%s", o.Package, o.With, o.Spec, where)
	case OpAlign:
		if o.Spec != "" {
			return fmt.Sprintf("Align %s on %s across workspaces", o.Package, o.Spec)
		}
		return fmt.Sprintf("Align %s across workspaces", o.Package)
	case OpCatalog:
		return fmt.Sprintf("Move %s to the pnpm catalog", o.Package)
	}
	return string(o.Kind)
}

// validPackageName follows npm's rules loosely: optional scope, URL-safe
// characters, no leading dot, underscore or dash (so it can never be read as
// a command-line flag).
func validPackageName(name string) bool {
	if name == "" || len(name) > 214 || strings.TrimSpace(name) != name {
		return false
	}
	rest := name
	if strings.HasPrefix(name, "@") {
		scope, pkg, ok := strings.Cut(name[1:], "/")
		if !ok || !validNamePart(scope) {
			return false
		}
		rest = pkg
	}
	return validNamePart(rest)
}

func validNamePart(s string) bool {
	if s == "" || strings.ContainsAny(s[:1], "._-") {
		return false
	}
	for _, r := range s {
		if !nameRune(r) {
			return false
		}
	}
	return true
}

func nameRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)
}

func validSpec(s string) bool {
	if len(s) > 256 || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// edit applies op to the snapshot's manifests and catalog. It returns the
// changed files (path -> new content) and the op with defaults filled in.
func edit(s *snapshot, g *model.Graph, op Op) (map[string][]byte, Op, error) {
	if err := op.Validate(); err != nil {
		return nil, op, err
	}
	targets, err := s.targetWorkspaces(op.Workspaces)
	if err != nil {
		return nil, op, err
	}
	if (op.Kind == OpAlign || op.Kind == OpCatalog) && op.Spec == "" {
		op.Spec = defaultSpec(g, op.Package)
		if op.Spec == "" {
			return nil, op, fmt.Errorf("%w: no explicit range of %s to align on; give one", ErrInvalidOp, op.Package)
		}
	}
	for _, ws := range g.Workspaces() {
		if ws.Name != "" && (ws.Name == op.Package || ws.Name == op.With) {
			return nil, op, fmt.Errorf("%w: %s is a workspace of this repository", ErrInvalidOp, ws.Name)
		}
	}
	if op.Kind == OpCatalog && s.manager != "pnpm" {
		return nil, op, fmt.Errorf("%w: catalogs are a pnpm feature", ErrInvalidOp)
	}

	e := editor{s: s, manifests: map[string]*manifest{}}
	declared := false
	for _, ws := range targets {
		m, err := e.manifest(ws)
		if err != nil {
			return nil, op, err
		}
		sections := installSections
		if op.Kind == OpRemove || op.Kind == OpReplace {
			sections = allSections
		}
		deps, err := m.deps(op.Package, sections)
		if err != nil {
			return nil, op, fmt.Errorf("%s: %w", manifestPath(ws), err)
		}
		for _, sec := range sortedSections(deps) {
			declared = true
			cur := deps[sec]
			if strings.HasPrefix(cur, "workspace:") || strings.HasPrefix(cur, "link:") || strings.HasPrefix(cur, "file:") {
				return nil, op, fmt.Errorf("%w: %s is a local package in %s (%s)", ErrInvalidOp, op.Package, ws, cur)
			}
			if err := e.apply(m, sec, cur, op); err != nil {
				return nil, op, fmt.Errorf("%s: %w", manifestPath(ws), err)
			}
		}
	}
	if !declared {
		return nil, op, fmt.Errorf("%w: %s (it may only be a transitive dependency)", ErrNotDeclared, op.Package)
	}
	changed := e.changed()
	if len(changed) == 0 {
		return nil, op, ErrNoChange
	}
	return changed, op, nil
}

type editor struct {
	s         *snapshot
	manifests map[string]*manifest
	yaml      *workspaceYAML
}

func (e *editor) manifest(ws string) (*manifest, error) {
	p := manifestPath(ws)
	if m := e.manifests[p]; m != nil {
		return m, nil
	}
	src, ok := e.s.files[p]
	if !ok {
		return nil, fmt.Errorf("%s not found", p)
	}
	m := &manifest{src: src}
	e.manifests[p] = m
	return m, nil
}

func (e *editor) workspaceYAML() *workspaceYAML {
	if e.yaml == nil {
		e.yaml = &workspaceYAML{src: string(e.s.files[pnpmWorkspaceFile])}
	}
	return e.yaml
}

// apply changes one declaration (section sec, current spec cur) of op.Package.
func (e *editor) apply(m *manifest, sec, cur string, op Op) error {
	switch op.Kind {
	case OpRemove:
		_, err := m.remove(sec, op.Package)
		return err
	case OpReplace:
		if _, err := m.remove(sec, op.Package); err != nil {
			return err
		}
		if ok, err := m.set(sec, op.With, op.Spec); err != nil || ok {
			return err
		}
		return m.add(sec, op.With, op.Spec)
	case OpCatalog:
		e.workspaceYAML().setCatalog(op.Package, op.Spec)
		if strings.HasPrefix(cur, "catalog:") {
			return nil
		}
		_, err := m.set(sec, op.Package, "catalog:")
		return err
	default: // update, align
		if name, ok := strings.CutPrefix(cur, "catalog:"); ok {
			if name != "" && name != "default" {
				return fmt.Errorf("%w: named catalog %q is not supported yet", ErrInvalidOp, name)
			}
			e.workspaceYAML().setCatalog(op.Package, op.Spec)
			return nil
		}
		next := op.Spec
		if alias, ok := strings.CutPrefix(cur, "npm:"); ok {
			if i := strings.LastIndex(alias, "@"); i > 0 {
				next = "npm:" + alias[:i] + "@" + op.Spec // keep the alias target
			}
		}
		_, err := m.set(sec, op.Package, next)
		return err
	}
}

func (e *editor) changed() map[string][]byte {
	out := map[string][]byte{}
	for p, m := range e.manifests {
		if string(m.src) != string(e.s.files[p]) {
			out[p] = m.src
		}
	}
	if e.yaml != nil && e.yaml.src != string(e.s.files[pnpmWorkspaceFile]) {
		out[pnpmWorkspaceFile] = []byte(e.yaml.src)
	}
	return out
}

func sortedSections(m map[string]string) []string {
	var out []string
	for _, s := range allSections {
		if _, ok := m[s]; ok {
			out = append(out, s)
		}
	}
	return out
}

// defaultSpec is the range a workspace uses for the highest installed
// version of name among direct dependencies, skipping protocol ranges.
func defaultSpec(g *model.Graph, name string) string {
	best, bestVersion := "", ""
	for _, ws := range g.Workspaces() {
		for _, e := range g.Out(ws.ID) {
			to := g.Node(e.To)
			if to.Kind != model.KindPackage || to.Name != name || e.Alias != "" {
				continue
			}
			spec := e.Specifier
			if spec == "" || strings.Contains(spec, ":") {
				spec = to.Version
			}
			if bestVersion == "" || graph.CompareVersions(to.Version, bestVersion) > 0 {
				best, bestVersion = spec, to.Version
			}
		}
	}
	return best
}

func manifestPath(ws string) string {
	if ws == "." {
		return "package.json"
	}
	return ws + "/package.json"
}

// sortedKeys returns the keys of m in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
