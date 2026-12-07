// Package planner turns a requested dependency change into a plan: the exact
// manifest edits, the lockfile the package manager would write for them, and
// what that changes (versions, health findings, code). Plans are made in a
// temporary copy; the repository is only written by Apply, on a new branch.
// See docs/adr/0016-planning-and-applying-changes.md.
package planner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// FileChange is one file the plan writes.
type FileChange struct {
	Path     string `json:"path"`
	Lockfile bool   `json:"lockfile,omitempty"`
	Added    int    `json:"added"`
	Removed  int    `json:"removed"`
	// Diff is omitted for the lockfile, which is generated.
	Diff []DiffLine `json:"diff,omitempty"`
}

// Plan is a simulated change and its impact.
type Plan struct {
	ID          string          `json:"id"`
	Op          Op              `json:"op"`
	Title       string          `json:"title"`
	Manager     string          `json:"manager"`
	Created     time.Time       `json:"created"`
	Files       []FileChange    `json:"files"`
	Versions    []VersionChange `json:"versions"`
	Direct      []DirectChange  `json:"direct"`
	Introduced  []Problem       `json:"introduced"`
	Fixed       []Problem       `json:"fixed"`
	Code        []CodeImpact    `json:"code"`
	CodeScanned bool            `json:"codeScanned"`

	root    string
	hash    string            // fingerprint of the inputs the plan was made from
	inputs  []string          // the files hash covers
	writes  map[string][]byte // path -> new content, lockfile included
	lockRel string
}

// Options configure Build.
type Options struct {
	// Runner resolves the change; nil means ExecRunner.
	Runner Runner
	// Files are the scanned sources; nil skips the code impact.
	Files []scanner.FileResult
	// Latest looks up the newest version of a package when an update or a
	// replace has no range; nil means LatestVersion.
	Latest func(ctx context.Context, manager, pkg string) (string, error)
}

// Build plans op against the repository at root, whose current graph is g.
func Build(ctx context.Context, root string, g *model.Graph, op Op, opts Options) (*Plan, error) {
	if opts.Runner == nil {
		opts.Runner = ExecRunner{}
	}
	if opts.Latest == nil {
		opts.Latest = LatestVersion
	}
	s, err := takeSnapshot(root, g)
	if err != nil {
		return nil, err
	}
	if (op.Kind == OpUpdate || op.Kind == OpReplace) && (op.Spec == "" || op.Spec == "latest") {
		target := op.Package
		if op.Kind == OpReplace {
			target = op.With
		}
		if !validPackageName(target) {
			return nil, fmt.Errorf("%w: %q is not a valid package name", ErrInvalidOp, target)
		}
		v, err := opts.Latest(ctx, s.manager, target)
		if err != nil {
			return nil, err
		}
		op.Spec = "^" + v
	}
	changes, op, err := edit(s, g, op)
	if err != nil {
		return nil, err
	}
	sim, err := simulate(ctx, s, changes, opts.Runner)
	if err != nil {
		return nil, err
	}

	id, err := newID()
	if err != nil {
		return nil, err
	}
	p := &Plan{
		ID: id, Op: op, Title: op.Title(), Manager: s.manager, Created: time.Now(),
		root: s.root, hash: s.hash(), inputs: sortedKeys(s.files), writes: map[string][]byte{}, lockRel: s.lockfile,
		CodeScanned: opts.Files != nil,
	}
	for _, path := range sortedKeys(changes) {
		d := lineDiff(string(s.files[path]), string(changes[path]))
		add, rem := countChanges(d)
		p.Files = append(p.Files, FileChange{Path: path, Added: add, Removed: rem, Diff: d})
		p.writes[path] = changes[path]
	}
	if !bytes.Equal(sim.lockfile, s.files[s.lockfile]) {
		add, rem := countChanges(lineDiff(string(s.files[s.lockfile]), string(sim.lockfile)))
		p.Files = append(p.Files, FileChange{Path: s.lockfile, Lockfile: true, Added: add, Removed: rem})
		p.writes[s.lockfile] = sim.lockfile
	}

	p.Versions = versionChanges(g, sim.graph)
	p.Direct = directChanges(g, sim.graph)

	var before, after *refs.Index
	if opts.Files != nil {
		before = refs.Build(g, s.root, opts.Files)
		after = refs.Build(sim.graph, s.root, opts.Files)
	}
	p.Introduced, p.Fixed = problemDelta(problems(g, before), problems(sim.graph, after))

	if before != nil {
		names := map[string]bool{}
		for _, v := range p.Versions {
			names[v.Name] = true
		}
		for _, d := range p.Direct {
			if d.AfterVersion == "" {
				names[d.Package] = true
			}
		}
		p.Code = codeImpact(g, before, names, newlyUndeclared(before, after))
	}
	return p, nil
}

func newID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// LatestVersion asks the package manager for the newest published version
// of pkg (the "latest" dist-tag). pkg must be a valid package name, so it can
// never be read as a flag.
func LatestVersion(ctx context.Context, manager, pkg string) (string, error) {
	if !validPackageName(pkg) {
		return "", fmt.Errorf("%w: %q is not a valid package name", ErrInvalidOp, pkg)
	}
	if manager != "pnpm" && manager != "npm" {
		return "", fmt.Errorf("unsupported package manager %q", manager)
	}
	bin, err := exec.LookPath(manager)
	if err != nil {
		return "", fmt.Errorf("%s: %w", manager, ErrManagerMissing)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "view", pkg+"@latest", "version")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("looking up the latest %s: %w\n%s", pkg, err, tail(errOut.String(), 10))
	}
	v := strings.TrimSpace(out.String())
	if v == "" || !validSpec(v) || strings.ContainsAny(v, " \n") {
		return "", fmt.Errorf("unexpected version %q for %s", v, pkg)
	}
	return v, nil
}
