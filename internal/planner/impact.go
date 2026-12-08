package planner

import (
	"fmt"
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
)

// VersionChange is a package whose installed versions differ after the plan.
type VersionChange struct {
	Name   string   `json:"name"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// DirectChange is a workspace's direct dependency that changes.
type DirectChange struct {
	Workspace string `json:"workspace"` // label
	Package   string `json:"package"`
	Kind      string `json:"kind"`
	// BeforeSpec/BeforeVersion are empty when the dependency is added;
	// After* are empty when it is removed.
	BeforeSpec    string `json:"beforeSpec,omitempty"`
	BeforeVersion string `json:"beforeVersion,omitempty"`
	AfterSpec     string `json:"afterSpec,omitempty"`
	AfterVersion  string `json:"afterVersion,omitempty"`
}

// Problem kinds, matching the dashboard sections.
const (
	ProblemDrift      = "drift"
	ProblemDuplicate  = "duplicate"
	ProblemPeer       = "peer"
	ProblemDeprecated = "deprecated"
	ProblemUndeclared = "undeclared"
)

// Problem is a health finding that the plan introduces or fixes.
type Problem struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Detail  string `json:"detail"`
}

// CodeImpact is the code of one workspace that imports a package whose
// version changes or that goes away.
type CodeImpact struct {
	Package   string            `json:"package"`
	Workspace string            `json:"workspace"` // label
	Files     int               `json:"files"`
	Symbols   []refs.SymbolUse  `json:"symbols"`
	Refs      []model.Reference `json:"references"`
	Truncated bool              `json:"truncated,omitempty"`
	// Breaks is true when the import will no longer resolve to a declared
	// dependency after the plan.
	Breaks bool `json:"breaks,omitempty"`
}

const maxImpactRefs = 100

// versionChanges compares the installed versions of every package.
func versionChanges(before, after *model.Graph) []VersionChange {
	b, a := versionsByName(before), versionsByName(after)
	names := map[string]bool{}
	for n := range b {
		names[n] = true
	}
	for n := range a {
		names[n] = true
	}
	var out []VersionChange
	for _, n := range sortedKeys(names) {
		bv, av := sortedVersions(before, b[n]), sortedVersions(after, a[n])
		if strings.Join(bv, "\x00") != strings.Join(av, "\x00") {
			out = append(out, VersionChange{Name: n, Before: bv, After: av})
		}
	}
	return out
}

func versionsByName(g *model.Graph) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage {
			continue
		}
		if out[n.Name] == nil {
			out[n.Name] = map[string]bool{}
		}
		out[n.Name][n.Version] = true
	}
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

type directDep struct {
	name, kind, spec, version string
}

// directDeps maps workspace label -> "name\x00kind" -> declaration. A
// workspace can declare a package twice (devDependencies and peers).
func directDeps(g *model.Graph) map[string]map[string]directDep {
	out := map[string]map[string]directDep{}
	for _, ws := range g.Workspaces() {
		m := map[string]directDep{}
		for _, e := range g.Out(ws.ID) {
			to := g.Node(e.To)
			name := e.Alias
			if name == "" {
				name = to.Name
			}
			m[name+"\x00"+string(e.Kind)] = directDep{name: name, kind: string(e.Kind), spec: e.Specifier, version: to.Version}
		}
		out[ws.Label()] = m
	}
	return out
}

func directChanges(before, after *model.Graph) []DirectChange {
	b, a := directDeps(before), directDeps(after)
	var out []DirectChange
	for _, ws := range sortedKeys(b) {
		bd, ad := b[ws], a[ws]
		names := map[string]bool{}
		for n := range bd {
			names[n] = true
		}
		for n := range ad {
			names[n] = true
		}
		for _, n := range sortedKeys(names) {
			x, inB := bd[n]
			y, inA := ad[n]
			if inB && inA && x == y {
				continue
			}
			c := DirectChange{Workspace: ws, Package: y.name, Kind: y.kind}
			if inB {
				c.BeforeSpec, c.BeforeVersion = x.spec, x.version
				if !inA {
					c.Package, c.Kind = x.name, x.kind
				}
			}
			if inA {
				c.AfterSpec, c.AfterVersion = y.spec, y.version
			}
			out = append(out, c)
		}
	}
	return out
}

// problems lists health findings keyed so before/after can be compared.
func problems(g *model.Graph, code *refs.Index) map[string]Problem {
	out := map[string]Problem{}
	for _, d := range graph.Drift(g) {
		out[ProblemDrift+"\x00"+d.Name] = Problem{ProblemDrift, d.Name, "workspaces use " + strings.Join(d.Versions, ", ")}
	}
	for _, d := range graph.Duplicates(g) {
		vs := make([]string, len(d.Versions))
		for i, v := range d.Versions {
			vs[i] = v.Version
		}
		out[ProblemDuplicate+"\x00"+d.Name] = Problem{ProblemDuplicate, d.Name, "installed as " + strings.Join(vs, ", ")}
	}
	for _, p := range graph.Peers(g) {
		if p.Optional && p.Kind == graph.PeerMissing {
			continue
		}
		detail := fmt.Sprintf("needs %s %s", p.Peer, p.Range)
		if p.Found != "" {
			detail += ", found " + p.Found
		}
		out[ProblemPeer+"\x00"+p.Package+"\x00"+p.Peer+"\x00"+p.Kind] = Problem{ProblemPeer, p.Package, detail}
	}
	for _, n := range g.Nodes() {
		if n.Kind == model.KindPackage && n.Deprecated != "" {
			out[ProblemDeprecated+"\x00"+n.Label()] = Problem{ProblemDeprecated, n.Label(), n.Deprecated}
		}
	}
	if code != nil {
		for _, u := range code.Undeclared {
			ws := u.Workspace
			if n := g.Node(u.Workspace); n != nil {
				ws = n.Label()
			}
			out[ProblemUndeclared+"\x00"+u.Workspace+"\x00"+u.Package] = Problem{
				ProblemUndeclared, u.Package, fmt.Sprintf("imported by %s (%s:%d) without being declared", ws, u.First.File, u.First.Line),
			}
		}
	}
	return out
}

// problemDelta returns the problems only in after (introduced) and only in
// before (fixed).
func problemDelta(before, after map[string]Problem) (introduced, fixed []Problem) {
	for _, k := range sortedKeys(after) {
		if _, ok := before[k]; !ok {
			introduced = append(introduced, after[k])
		}
	}
	for _, k := range sortedKeys(before) {
		if _, ok := after[k]; !ok {
			fixed = append(fixed, before[k])
		}
	}
	return introduced, fixed
}

// codeImpact finds the code that imports a package whose versions change or
// that the op removes. breaking holds "workspaceID\x00package" for imports
// that become undeclared.
func codeImpact(g *model.Graph, code *refs.Index, names map[string]bool, breaking map[string]bool) []CodeImpact {
	type key struct{ pkg, ws string }
	groups := map[key][]model.Reference{}
	for _, r := range code.Refs {
		name := r.Package
		if t := g.Node(r.Target); t != nil {
			name = t.Name
		}
		if !names[name] && !breaking[r.Workspace+"\x00"+r.Package] {
			continue
		}
		k := key{name, r.Workspace}
		groups[k] = append(groups[k], r)
	}
	var out []CodeImpact
	for k, rs := range groups {
		files := map[string]bool{}
		brk := false
		for _, r := range rs {
			files[r.File] = true
			brk = brk || breaking[r.Workspace+"\x00"+r.Package]
		}
		ws := k.ws
		if n := g.Node(k.ws); n != nil {
			ws = n.Label()
		}
		c := CodeImpact{Package: k.pkg, Workspace: ws, Files: len(files), Symbols: refs.Symbols(rs), Breaks: brk}
		if len(rs) > maxImpactRefs {
			rs, c.Truncated = rs[:maxImpactRefs], true
		}
		c.Refs = rs
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Breaks != out[j].Breaks {
			return out[i].Breaks
		}
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Workspace < out[j].Workspace
	})
	return out
}

// newlyUndeclared returns "workspaceID\x00package" for imports undeclared
// after the plan but not before.
func newlyUndeclared(before, after *refs.Index) map[string]bool {
	was := map[string]bool{}
	for _, u := range before.Undeclared {
		was[u.Workspace+"\x00"+u.Package] = true
	}
	out := map[string]bool{}
	for _, u := range after.Undeclared {
		if k := u.Workspace + "\x00" + u.Package; !was[k] {
			out[k] = true
		}
	}
	return out
}
