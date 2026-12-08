package planner

import (
	"context"
	"errors"
	"time"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// Backend is what one ecosystem knows about changing its dependencies: which
// files decide resolution, how to edit them and how to let its package
// manager resolve the result (ADR-0022).
type Backend interface {
	// ValidName reports whether name is a package name of the ecosystem. It
	// must refuse anything a command line could read as a flag.
	ValidName(name string) bool
	// Snapshot reads the files of the repository at root that decide what
	// the package manager of g resolves.
	Snapshot(root string, g *model.Graph) (*Snapshot, error)
	// Edit applies op to the declarations of the workspaces in targets and
	// returns the changed files (path -> new content). The op is already
	// validated and has its defaults filled in.
	Edit(s *Snapshot, op Op, targets []string) (map[string][]byte, error)
	// Latest looks up the newest published version of pkg.
	Latest(ctx context.Context, manager, pkg string) (string, error)
	// Range is the range asked for when the user names no version.
	Range(version string) string
	// Runner resolves a copy of the repository with the real package manager.
	Runner() Runner
	// Load reads the lockfile the Runner wrote.
	Load(dir string) (*model.Graph, error)
	// Index resolves the scanned sources against a graph.
	Index(g *model.Graph, root string, files []scanner.FileResult) *refs.Index
	// Install says what the user runs after applying.
	Install(manager string) Install
}

// Install is the step deplens leaves to the user after applying a plan.
type Install struct {
	// Command installs the new lockfile ("pnpm install").
	Command string
	// Updates names what is out of date until then ("node_modules").
	Updates string
}

// Runner resolves the dependencies of the repository copy in dir, updating
// only its lockfile (ADR-0016). Tests use a fake.
type Runner interface {
	Run(ctx context.Context, dir, manager string) error
}

// SimulateTimeout bounds one lockfile-only resolution.
const SimulateTimeout = 3 * time.Minute

// ErrManagerMissing is returned when the package manager is not on PATH.
var ErrManagerMissing = errors.New("package manager not found on PATH")
