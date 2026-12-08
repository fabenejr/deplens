// Package ecosystem is what deplens needs to know about one packaging
// ecosystem: how to read its lockfile, scan its code, plan changes and
// explain them. The graph, the health checks and the server work on any of
// them. A run handles one ecosystem (ADR-0022).
package ecosystem

import (
	"errors"
	"fmt"
	"strings"

	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// Info names an ecosystem and the things in it, for messages.
type Info struct {
	ID   string // value of -ecosystem
	Name string // "Node.js"
	// Description lists what is read: "Node.js (pnpm, npm)".
	Description string
	// Package is what one dependency is called: "npm package".
	Package string
	// Registry is where its packages are published: "npm registry".
	Registry string
	// Manifest is the file a project declares dependencies in.
	Manifest string
	// Installed is where the package manager puts dependencies.
	Installed string
	// PlainImport is the model.ImportKind not worth mentioning in a list of
	// references, because it is the usual one.
	PlainImport model.ImportKind
	// DuplicateNote says what several versions of a package mean, when it is
	// not that all of them are installed side by side.
	DuplicateNote string
}

// Capabilities say which features an ecosystem has, so the CLI and the web
// UI leave out the others.
type Capabilities struct {
	Peers bool // peer dependencies
	// BuildDeps says dependencies can be build-only.
	BuildDeps bool
	// Deprecations says the lockfile records deprecated versions.
	Deprecations bool
	Code         bool // imports in the source code
	Plan         bool // simulating and applying changes
	Explain      bool // changelog and AI summary of an upgrade
	APIDiff      bool // comparing the public API of two versions
	// Operations are the changes a plan can make.
	Operations []planner.OpKind
}

// Code reads the imports of a repository's sources.
type Code interface {
	// Scan parses every source file under dir. The error is about files
	// that could not be read; the results of the others are still good.
	Scan(dir string) ([]scanner.FileResult, error)
	// Index resolves the imports against g, the graph of the repository at
	// root.
	Index(g *model.Graph, root string, files []scanner.FileResult) *refs.Index
}

// Ecosystem is one supported packaging ecosystem.
type Ecosystem interface {
	Info() Info
	// Capabilities of a project handled by manager (model.Graph.Manager).
	Capabilities(manager string) Capabilities
	// Detect reports whether root holds a lockfile of the ecosystem.
	Detect(root string) bool
	// Lockfiles are the names Detect looks for in root.
	Lockfiles() []string
	// Load reads that lockfile. The graph must carry its version scheme.
	Load(root string) (*model.Graph, error)
	// ValidName reports whether name is a package name. It must refuse
	// anything a command line could read as a flag.
	ValidName(name string) bool
	// Code is nil without Capabilities.Code.
	Code() Code
	// Planner is nil without Capabilities.Plan.
	Planner() planner.Backend
	// Sources is nil without Capabilities.Explain. root is the repository,
	// for its registry settings.
	Sources(root string, c *cache.Dir, githubToken string) *explain.Sources
}

// ErrUnknown is returned for an id no ecosystem has.
var ErrUnknown = errors.New("unknown ecosystem")

// Select picks the ecosystem of a run: the one named id, or else the first of
// all that finds its lockfile in root, or else the first of all, whose Load
// then says what is missing. detected lists every one that found a lockfile
// when id is empty.
func Select(root, id string, all ...Ecosystem) (e Ecosystem, detected []Ecosystem, err error) {
	if id != "" {
		var ids []string
		for _, e := range all {
			if e.Info().ID == id {
				return e, nil, nil
			}
			ids = append(ids, e.Info().ID)
		}
		return nil, nil, fmt.Errorf("%w %q (supported: %s)", ErrUnknown, id, strings.Join(ids, ", "))
	}
	for _, e := range all {
		if e.Detect(root) {
			detected = append(detected, e)
		}
	}
	if len(detected) > 0 {
		return detected[0], detected, nil
	}
	return all[0], nil, nil
}
