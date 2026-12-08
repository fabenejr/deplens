package planner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fabenejr/deplens/internal/model"
)

// Tail returns the last n lines of s, to quote a command's output.
func Tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// simulation is the outcome of resolving the changed manifests.
type simulation struct {
	graph    *model.Graph
	lockfile []byte
}

// simulate writes the snapshot with changes into a temporary directory, lets
// the package manager update the lockfile there and loads the result.
func simulate(ctx context.Context, b Backend, s *Snapshot, changes map[string][]byte, r Runner) (*simulation, error) {
	dir, err := os.MkdirTemp("", "deplens-plan-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := s.writeTo(dir, changes); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, SimulateTimeout)
	defer cancel()
	if err := r.Run(ctx, dir, s.Manager); err != nil {
		return nil, err
	}
	lock, err := os.ReadFile(filepath.Join(dir, s.Lockfile))
	if err != nil {
		return nil, fmt.Errorf("%s did not write %s: %w", s.Manager, s.Lockfile, err)
	}
	g, err := b.Load(dir)
	if err != nil {
		return nil, fmt.Errorf("reading the simulated lockfile: %w", err)
	}
	return &simulation{graph: g, lockfile: lock}, nil
}
