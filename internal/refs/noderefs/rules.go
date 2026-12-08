// Package noderefs resolves imports the way Node.js projects do: types from
// DefinitelyTyped, modules a framework provides and tsconfig path aliases.
// See docs/adr/0015-resolving-code-references.md.
package noderefs

import (
	"path/filepath"
	"strings"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// Build resolves scanned files against g. root is the repository root, used
// to read the workspaces' tsconfig files.
func Build(g *model.Graph, root string, files []scanner.FileResult) *refs.Index {
	r := &rules{aliases: map[string]*aliases{}}
	for _, ws := range g.Workspaces() {
		r.aliases[ws.Path] = loadAliases(root, filepath.Join(root, filepath.FromSlash(ws.Path)))
	}
	return refs.Build(g, files, r)
}

type rules struct {
	aliases map[string]*aliases // by workspace path
}

// Providers implements refs.Rules.
func (*rules) Providers(imp model.Import) []string {
	var out []string
	if imp.TypeOnly {
		out = append(out, typesPackage(imp.Package))
	}
	if host, ok := frameworkModules[imp.Package]; ok {
		out = append(out, host)
	}
	return out
}

// Own implements refs.Rules.
func (r *rules) Own(wsPath string, imp model.Import) bool {
	a := r.aliases[wsPath]
	return a != nil && a.internal(imp.Specifier)
}

// frameworkModules are importable without being installed because a
// framework the workspace depends on provides them; they resolve to it.
var frameworkModules = map[string]string{
	"server-only": "next", // Next.js aliases these to its own copies
	"client-only": "next",
}

// typesPackage is the DefinitelyTyped name: "a" -> "@types/a", "@s/a" -> "@types/s__a".
func typesPackage(pkg string) string {
	if scope, name, ok := strings.Cut(strings.TrimPrefix(pkg, "@"), "/"); ok && strings.HasPrefix(pkg, "@") {
		return "@types/" + scope + "__" + name
	}
	return "@types/" + pkg
}
