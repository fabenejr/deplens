package planner

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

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
// validName is the ecosystem's rule for package names.
func (o Op) Validate(validName func(string) bool) error {
	if !validName(o.Package) {
		return fmt.Errorf("%w: %q is not a valid package name", ErrInvalidOp, o.Package)
	}
	switch o.Kind {
	case OpUpdate:
		if o.Spec == "" {
			return fmt.Errorf("%w: update needs a version range", ErrInvalidOp)
		}
	case OpReplace:
		if !validName(o.With) || o.With == o.Package {
			return fmt.Errorf("%w: replace needs another valid package name", ErrInvalidOp)
		}
		if o.Spec == "" {
			return fmt.Errorf("%w: replace needs a version range for %s", ErrInvalidOp, o.With)
		}
	case OpRemove, OpAlign, OpCatalog:
	default:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidOp, o.Kind)
	}
	if o.Spec != "" && !ValidSpec(o.Spec) {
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

// ValidSpec reports whether s can be written as a range: short, with no
// surrounding space or control characters.
func ValidSpec(s string) bool {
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

// Edit validates op, fills in its defaults and has b apply it to the
// snapshot. It returns the changed files and the completed op.
func Edit(b Backend, s *Snapshot, g *model.Graph, op Op) (map[string][]byte, Op, error) {
	if err := op.Validate(b.ValidName); err != nil {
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
	changed, err := b.Edit(s, op, targets)
	if err != nil {
		return nil, op, err
	}
	if len(changed) == 0 {
		return nil, op, ErrNoChange
	}
	return changed, op, nil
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
			if bestVersion == "" || g.CompareVersions(to.Version, bestVersion) > 0 {
				best, bestVersion = spec, to.Version
			}
		}
	}
	return best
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
