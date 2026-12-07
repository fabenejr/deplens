// Package lockfile turns package-manager lockfiles into a model.Graph.
// Each format lives in its own subpackage behind the Adapter interface.
// See docs/adr/0004-lockfile-adapters-normalized-model.md.
package lockfile

import (
	"errors"
	"fmt"

	"github.com/fabenejr/deplens/internal/model"
)

// Adapter reads one lockfile format.
type Adapter interface {
	// Name identifies the package manager ("pnpm").
	Name() string
	// Detect reports whether root contains a lockfile this adapter reads.
	Detect(root string) bool
	// Load parses the lockfile under root into a normalized graph.
	Load(root string) (*model.Graph, error)
}

// ErrNotFound is returned when no supported lockfile exists in the directory.
var ErrNotFound = errors.New("no supported lockfile found")

// Load uses the first adapter that detects a lockfile in root.
func Load(root string, adapters ...Adapter) (*model.Graph, error) {
	for _, a := range adapters {
		if a.Detect(root) {
			g, err := a.Load(root)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", a.Name(), err)
			}
			return g, nil
		}
	}
	return nil, fmt.Errorf("%s: %w", root, ErrNotFound)
}
