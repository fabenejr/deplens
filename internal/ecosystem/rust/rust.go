// Package rust is the Rust ecosystem: Cargo.lock and Cargo.toml. So far it
// only reads: code references, planning and explaining come later (ADR-0024).
package rust

import (
	"regexp"

	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/lockfile"
	"github.com/fabenejr/deplens/internal/lockfile/cargo"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
)

// Ecosystem implements ecosystem.Ecosystem for Rust.
type Ecosystem struct{}

var _ ecosystem.Ecosystem = Ecosystem{}

// Info implements ecosystem.Ecosystem.
func (Ecosystem) Info() ecosystem.Info {
	return ecosystem.Info{
		ID:          "rust",
		Name:        "Rust",
		Description: "Rust (Cargo)",
		Package:     "external crate",
		Registry:    "crates.io registry",
		Manifest:    cargo.ManifestName,
		Installed:   "target",
	}
}

// Capabilities implements ecosystem.Ecosystem.
func (Ecosystem) Capabilities(string) ecosystem.Capabilities {
	return ecosystem.Capabilities{BuildDeps: true}
}

// Detect implements ecosystem.Ecosystem.
func (Ecosystem) Detect(root string) bool { return cargo.Adapter{}.Detect(root) }

// Lockfiles implements ecosystem.Ecosystem.
func (Ecosystem) Lockfiles() []string { return []string{cargo.FileName} }

// Load implements ecosystem.Ecosystem.
func (Ecosystem) Load(root string) (*model.Graph, error) {
	return lockfile.Load(root, cargo.Adapter{})
}

// crateName is what crates.io and Cargo accept; it cannot start with "-".
var crateName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)

// ValidName implements ecosystem.Ecosystem.
func (Ecosystem) ValidName(name string) bool { return crateName.MatchString(name) }

// Code implements ecosystem.Ecosystem.
func (Ecosystem) Code() ecosystem.Code { return nil }

// Planner implements ecosystem.Ecosystem.
func (Ecosystem) Planner() planner.Backend { return nil }

// Sources implements ecosystem.Ecosystem.
func (Ecosystem) Sources(string, *cache.Dir, string) *explain.Sources { return nil }
