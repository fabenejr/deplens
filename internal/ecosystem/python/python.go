// Package python is the Python ecosystem. It reads uv.lock; code references,
// planning and explaining do not exist yet (ADR-0023).
package python

import (
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/lockfile"
	"github.com/fabenejr/deplens/internal/lockfile/uv"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/pypi"
)

// Ecosystem implements ecosystem.Ecosystem for Python.
type Ecosystem struct{}

var _ ecosystem.Ecosystem = Ecosystem{}

// Info implements ecosystem.Ecosystem.
func (Ecosystem) Info() ecosystem.Info {
	return ecosystem.Info{
		ID:          "python",
		Name:        "Python",
		Description: "Python (uv)",
		Package:     "PyPI package",
		Registry:    "PyPI",
		Manifest:    "pyproject.toml",
		Installed:   ".venv",
		DuplicateNote: "An environment holds one version of a package: several versions in uv.lock are for different " +
			"platforms, Python versions, or extras and groups that cannot be installed together.",
	}
}

// Capabilities implements ecosystem.Ecosystem.
func (Ecosystem) Capabilities(string) ecosystem.Capabilities { return ecosystem.Capabilities{} }

// Detect implements ecosystem.Ecosystem.
func (Ecosystem) Detect(root string) bool { return uv.Adapter{}.Detect(root) }

// Lockfiles implements ecosystem.Ecosystem.
func (Ecosystem) Lockfiles() []string { return []string{uv.FileName} }

// Load implements ecosystem.Ecosystem.
func (Ecosystem) Load(root string) (*model.Graph, error) { return lockfile.Load(root, uv.Adapter{}) }

// ValidName implements ecosystem.Ecosystem.
func (Ecosystem) ValidName(name string) bool { return pypi.ValidName(name) }

// Code implements ecosystem.Ecosystem.
func (Ecosystem) Code() ecosystem.Code { return nil }

// Planner implements ecosystem.Ecosystem.
func (Ecosystem) Planner() planner.Backend { return nil }

// Sources implements ecosystem.Ecosystem.
func (Ecosystem) Sources(string, *cache.Dir, string) *explain.Sources { return nil }
