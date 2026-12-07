package planner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/fabenejr/deplens/internal/lockfile"
	"github.com/fabenejr/deplens/internal/lockfile/npm"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
)

// SimulateTimeout bounds one lockfile-only resolution.
const SimulateTimeout = 3 * time.Minute

// Runner resolves the dependencies of the repository copy in dir, updating
// only its lockfile (ADR-0016). Tests use a fake.
type Runner interface {
	Run(ctx context.Context, dir, manager string) error
}

// ExecRunner runs the real package manager. No package name ever reaches the
// command line: the changes are already in the copied package.json files.
type ExecRunner struct{}

// commands are fixed argument lists; scripts never run.
var commands = map[string][]string{
	"pnpm": {"pnpm", "install", "--lockfile-only", "--ignore-scripts", "--no-frozen-lockfile", "--reporter=append-only"},
	"npm":  {"npm", "install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", "--no-update-notifier"},
}

// ErrManagerMissing is returned when the package manager is not on PATH.
var ErrManagerMissing = errors.New("package manager not found on PATH")

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, dir, manager string) error {
	args, ok := commands[manager]
	if !ok {
		return fmt.Errorf("unsupported package manager %q", manager)
	}
	bin, err := exec.LookPath(args[0])
	if err != nil {
		return fmt.Errorf("%s: %w", args[0], ErrManagerMissing)
	}
	cmd := exec.CommandContext(ctx, bin, args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CI=true", "npm_config_ignore_scripts=true")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s took longer than %s: %w", args[0], SimulateTimeout, ctx.Err())
		}
		return fmt.Errorf("%s could not resolve the change: %w\n%s", args[0], err, tail(out.String(), 40))
	}
	return nil
}

// tail returns the last n lines of s.
func tail(s string, n int) string {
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
func simulate(ctx context.Context, s *snapshot, changes map[string][]byte, r Runner) (*simulation, error) {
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
	if err := r.Run(ctx, dir, s.manager); err != nil {
		return nil, err
	}
	lock, err := os.ReadFile(filepath.Join(dir, s.lockfile))
	if err != nil {
		return nil, fmt.Errorf("%s did not write %s: %w", s.manager, s.lockfile, err)
	}
	g, err := lockfile.Load(dir, pnpm.Adapter{}, npm.Adapter{})
	if err != nil {
		return nil, fmt.Errorf("reading the simulated lockfile: %w", err)
	}
	return &simulation{graph: g, lockfile: lock}, nil
}
