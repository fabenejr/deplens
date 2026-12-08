package nodeplan

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/fabenejr/deplens/internal/planner"
)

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
	return r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-._~", r))
}

// Edit implements planner.Backend: it changes the package.json of each
// target workspace and, for catalogs, pnpm-workspace.yaml.
func (Backend) Edit(s *planner.Snapshot, op planner.Op, targets []string) (map[string][]byte, error) {
	if op.Kind == planner.OpCatalog && s.Manager != "pnpm" {
		return nil, fmt.Errorf("%w: catalogs are a pnpm feature", planner.ErrInvalidOp)
	}
	e := editor{s: s, manifests: map[string]*manifest{}}
	declared := false
	for _, ws := range targets {
		m, err := e.manifest(ws)
		if err != nil {
			return nil, err
		}
		sections := installSections
		if op.Kind == planner.OpRemove || op.Kind == planner.OpReplace {
			sections = allSections
		}
		deps, err := m.deps(op.Package, sections)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", manifestPath(ws), err)
		}
		for _, sec := range sortedSections(deps) {
			declared = true
			cur := deps[sec]
			if strings.HasPrefix(cur, "workspace:") || strings.HasPrefix(cur, "link:") || strings.HasPrefix(cur, "file:") {
				return nil, fmt.Errorf("%w: %s is a local package in %s (%s)", planner.ErrInvalidOp, op.Package, ws, cur)
			}
			if err := e.apply(m, sec, cur, op); err != nil {
				return nil, fmt.Errorf("%s: %w", manifestPath(ws), err)
			}
		}
	}
	if !declared {
		return nil, fmt.Errorf("%w: %s (it may only be a transitive dependency)", planner.ErrNotDeclared, op.Package)
	}
	return e.changed(), nil
}

type editor struct {
	s         *planner.Snapshot
	manifests map[string]*manifest
	yaml      *workspaceYAML
}

func (e *editor) manifest(ws string) (*manifest, error) {
	p := manifestPath(ws)
	if m := e.manifests[p]; m != nil {
		return m, nil
	}
	src, ok := e.s.Files[p]
	if !ok {
		return nil, fmt.Errorf("%s not found", p)
	}
	m := &manifest{src: src}
	e.manifests[p] = m
	return m, nil
}

func (e *editor) workspaceYAML() *workspaceYAML {
	if e.yaml == nil {
		e.yaml = &workspaceYAML{src: string(e.s.Files[pnpmWorkspaceFile])}
	}
	return e.yaml
}

// apply changes one declaration (section sec, current spec cur) of op.Package.
func (e *editor) apply(m *manifest, sec, cur string, op planner.Op) error {
	switch op.Kind {
	case planner.OpRemove:
		_, err := m.remove(sec, op.Package)
		return err
	case planner.OpReplace:
		if _, err := m.remove(sec, op.Package); err != nil {
			return err
		}
		if ok, err := m.set(sec, op.With, op.Spec); err != nil || ok {
			return err
		}
		return m.add(sec, op.With, op.Spec)
	case planner.OpCatalog:
		e.workspaceYAML().setCatalog(op.Package, op.Spec)
		if strings.HasPrefix(cur, "catalog:") {
			return nil
		}
		_, err := m.set(sec, op.Package, "catalog:")
		return err
	default: // update, align
		if name, ok := strings.CutPrefix(cur, "catalog:"); ok {
			if name != "" && name != "default" {
				return fmt.Errorf("%w: named catalog %q is not supported yet", planner.ErrInvalidOp, name)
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
		if string(m.src) != string(e.s.Files[p]) {
			out[p] = m.src
		}
	}
	if e.yaml != nil && e.yaml.src != string(e.s.Files[pnpmWorkspaceFile]) {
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

func manifestPath(ws string) string {
	if ws == "." {
		return "package.json"
	}
	return ws + "/package.json"
}
