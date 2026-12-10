// Package nodeplan plans dependency changes in Node.js repositories: it edits
// package.json files and the pnpm catalog, and lets pnpm or npm resolve them
// (ADR-0016).
package nodeplan

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/fabenejr/deplens/internal/childenv"
	"github.com/fabenejr/deplens/internal/lockfile"
	"github.com/fabenejr/deplens/internal/lockfile/npm"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/refs/noderefs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// Files a simulation needs besides the workspace manifests.
const (
	pnpmWorkspaceFile = "pnpm-workspace.yaml"
	npmrcFile         = ".npmrc"
	pnpmfileFile      = ".pnpmfile.cjs"
	patchesDir        = "patches"
)

// Backend implements planner.Backend for pnpm and npm.
type Backend struct{}

var _ planner.Backend = Backend{}

// ValidName implements planner.Backend.
func (Backend) ValidName(name string) bool { return validPackageName(name) }

// Snapshot implements planner.Backend.
func (Backend) Snapshot(root string, g *model.Graph) (*planner.Snapshot, error) {
	var lock string
	switch g.Manager {
	case "pnpm":
		lock = pnpm.FileName
	case "npm":
		lock = npm.FileName
	default:
		return nil, fmt.Errorf("planning changes is not supported for %q", g.Manager)
	}
	s, err := planner.NewSnapshot(root, g.Manager, lock)
	if err != nil {
		return nil, err
	}
	for _, rel := range []string{"package.json", lock} {
		if err := s.Read(rel, true); err != nil {
			return nil, err
		}
	}
	for _, rel := range []string{pnpmWorkspaceFile, npmrcFile, pnpmfileFile} {
		if err := s.Read(rel, false); err != nil {
			return nil, err
		}
	}
	var paths []string
	for _, ws := range g.Workspaces() {
		paths = append(paths, ws.Path)
	}
	if err := s.SetWorkspaces(paths); err != nil {
		return nil, err
	}
	for _, p := range s.Workspaces {
		if p == "." {
			continue
		}
		if err := s.Read(p+"/package.json", true); err != nil {
			return nil, err
		}
		if err := s.Read(p+"/"+npmrcFile, false); err != nil {
			return nil, err
		}
	}
	if err := s.ReadDir(patchesDir); err != nil {
		return nil, err
	}
	return s, nil
}

// Range implements planner.Backend.
func (Backend) Range(version string) string { return "^" + version }

// Runner implements planner.Backend.
func (Backend) Runner() planner.Runner { return ExecRunner{} }

// Load implements planner.Backend.
func (Backend) Load(dir string) (*model.Graph, error) {
	return lockfile.Load(dir, pnpm.Adapter{}, npm.Adapter{})
}

// Index implements planner.Backend.
func (Backend) Index(g *model.Graph, root string, files []scanner.FileResult) *refs.Index {
	return noderefs.Build(g, root, files)
}

// Install implements planner.Backend.
func (Backend) Install(manager string) planner.Install {
	return planner.Install{Command: manager + " install", Updates: "node_modules"}
}

// ExecRunner runs the real package manager. No package name ever reaches the
// command line: the changes are already in the copied package.json files.
type ExecRunner struct{}

// commands are fixed argument lists; scripts never run.
var commands = map[string][]string{
	"pnpm": {"pnpm", "install", "--lockfile-only", "--ignore-scripts", "--no-frozen-lockfile", "--reporter=append-only"},
	"npm":  {"npm", "install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", "--no-update-notifier"},
}

// Run implements planner.Runner.
func (ExecRunner) Run(ctx context.Context, dir, manager string) error {
	args, ok := commands[manager]
	if !ok {
		return fmt.Errorf("unsupported package manager %q", manager)
	}
	bin, err := exec.LookPath(args[0])
	if err != nil {
		return fmt.Errorf("%s: %w", args[0], planner.ErrManagerMissing)
	}
	cmd := exec.CommandContext(ctx, bin, args[1:]...)
	cmd.Dir = dir
	cmd.Env = childenv.Environ(childenv.NoCurrentDirSearch, "CI=true", "npm_config_ignore_scripts=true")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s took longer than %s: %w", args[0], planner.SimulateTimeout, ctx.Err())
		}
		return fmt.Errorf("%s could not resolve the change: %w\n%s", args[0], err, planner.Tail(out.String(), 40))
	}
	return nil
}

// Latest asks the package manager for the newest published version of pkg
// (the "latest" dist-tag). pkg must be a valid package name, so it can never
// be read as a flag.
func (Backend) Latest(ctx context.Context, manager, pkg string) (string, error) {
	if !validPackageName(pkg) {
		return "", fmt.Errorf("%w: %q is not a valid package name", planner.ErrInvalidOp, pkg)
	}
	if manager != "pnpm" && manager != "npm" {
		return "", fmt.Errorf("unsupported package manager %q", manager)
	}
	bin, err := exec.LookPath(manager)
	if err != nil {
		return "", fmt.Errorf("%s: %w", manager, planner.ErrManagerMissing)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "view", pkg+"@latest", "version")
	cmd.Env = childenv.Environ(childenv.NoCurrentDirSearch)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("looking up the latest %s: %w\n%s", pkg, err, planner.Tail(errOut.String(), 10))
	}
	v := strings.TrimSpace(out.String())
	if v == "" || !planner.ValidSpec(v) || strings.ContainsAny(v, " \n") {
		return "", fmt.Errorf("unexpected version %q for %s", v, pkg)
	}
	return v, nil
}
