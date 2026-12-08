// Package node is the Node.js ecosystem: pnpm and npm lockfiles, JavaScript
// and TypeScript sources, and the npm registry.
package node

import (
	"github.com/fabenejr/deplens/internal/apidiff"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/changelog"
	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/lockfile"
	"github.com/fabenejr/deplens/internal/lockfile/npm"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/npmsemver"
	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/planner/nodeplan"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/refs/noderefs"
	"github.com/fabenejr/deplens/internal/registry"
	"github.com/fabenejr/deplens/internal/scanner"
	"github.com/fabenejr/deplens/internal/scanner/javascript"
)

// Ecosystem implements ecosystem.Ecosystem for Node.js.
type Ecosystem struct{}

var _ ecosystem.Ecosystem = Ecosystem{}

// adapters lists the lockfile formats, in detection order.
var adapters = []lockfile.Adapter{pnpm.Adapter{}, npm.Adapter{}}

// Info implements ecosystem.Ecosystem.
func (Ecosystem) Info() ecosystem.Info {
	return ecosystem.Info{
		ID:          "node",
		Name:        "Node.js",
		Description: "Node.js (pnpm, npm)",
		Package:     "npm package",
		Registry:    "npm registry",
		Manifest:    "package.json",
		Installed:   "node_modules",
		PlainImport: javascript.KindESM,
	}
}

// Capabilities implements ecosystem.Ecosystem.
func (Ecosystem) Capabilities(manager string) ecosystem.Capabilities {
	ops := []planner.OpKind{planner.OpUpdate, planner.OpRemove, planner.OpReplace, planner.OpAlign}
	if manager == "pnpm" {
		ops = append(ops, planner.OpCatalog)
	}
	return ecosystem.Capabilities{Peers: true, Deprecations: true, Code: true, Plan: true, Explain: true, APIDiff: true, Operations: ops}
}

// Detect implements ecosystem.Ecosystem.
func (Ecosystem) Detect(root string) bool {
	for _, a := range adapters {
		if a.Detect(root) {
			return true
		}
	}
	return false
}

// Lockfiles implements ecosystem.Ecosystem.
func (Ecosystem) Lockfiles() []string { return []string{pnpm.FileName, npm.FileName} }

// Load implements ecosystem.Ecosystem.
func (Ecosystem) Load(root string) (*model.Graph, error) { return lockfile.Load(root, adapters...) }

// ValidName implements ecosystem.Ecosystem.
func (Ecosystem) ValidName(name string) bool { return registry.ValidName(name) }

// Code implements ecosystem.Ecosystem.
func (Ecosystem) Code() ecosystem.Code { return code{} }

// Planner implements ecosystem.Ecosystem.
func (Ecosystem) Planner() planner.Backend { return nodeplan.Backend{} }

// Sources implements ecosystem.Ecosystem.
func (Ecosystem) Sources(root string, c *cache.Dir, githubToken string) *explain.Sources {
	return &explain.Sources{
		Registry:  registry.FromNpmrc(root, c),
		Changelog: changelog.NewFetcher(githubToken, c),
		Cache:     c,
		API:       apidiff.Extract,
		Words:     explain.Words{Dependency: "npm dependency", Declarations: "TypeScript declarations"},
		Versions:  npmsemver.Scheme{},
	}
}

type code struct{}

// Scan implements ecosystem.Code.
func (code) Scan(dir string) ([]scanner.FileResult, error) {
	return javascript.ScanDir(dir, javascript.Options{})
}

// Index implements ecosystem.Code.
func (code) Index(g *model.Graph, root string, files []scanner.FileResult) *refs.Index {
	return noderefs.Build(g, root, files)
}
