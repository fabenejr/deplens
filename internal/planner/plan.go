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
	"errors"
	"fmt"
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
	install Install
	hash    string            // fingerprint of the inputs the plan was made from
	inputs  []string          // the files hash covers
	dirs    []string          // folders where a new file makes the plan stale
	writes  map[string][]byte // path -> new content, lockfile included
	lockRel string
}

// Options configure Build.
type Options struct {
	// Backend is the ecosystem of the repository; required.
	Backend Backend
	// Runner resolves the change; nil means the Backend's.
	Runner Runner
	// Files are the scanned sources; nil skips the code impact.
	Files []scanner.FileResult
	// Latest looks up the newest version of a package when an update or a
	// replace has no range; nil means the Backend's.
	Latest func(ctx context.Context, manager, pkg string) (string, error)
}

// Build plans op against the repository at root, whose current graph is g.
func Build(ctx context.Context, root string, g *model.Graph, op Op, opts Options) (*Plan, error) {
	b := opts.Backend
	if b == nil {
		return nil, errors.New("planning changes is not supported for this repository")
	}
	if opts.Runner == nil {
		opts.Runner = b.Runner()
	}
	if opts.Latest == nil {
		opts.Latest = b.Latest
	}
	s, err := b.Snapshot(root, g)
	if err != nil {
		return nil, err
	}
	if (op.Kind == OpUpdate || op.Kind == OpReplace) && (op.Spec == "" || op.Spec == "latest") {
		target := op.Package
		if op.Kind == OpReplace {
			target = op.With
		}
		if !b.ValidName(target) {
			return nil, fmt.Errorf("%w: %q is not a valid package name", ErrInvalidOp, target)
		}
		v, err := opts.Latest(ctx, s.Manager, target)
		if err != nil {
			return nil, err
		}
		op.Spec = b.Range(v)
	}
	changes, op, err := Edit(b, s, g, op)
	if err != nil {
		return nil, err
	}
	sim, err := simulate(ctx, b, s, changes, opts.Runner)
	if err != nil {
		return nil, err
	}

	id, err := newID()
	if err != nil {
		return nil, err
	}
	p := &Plan{
		ID: id, Op: op, Title: op.Title(), Manager: s.Manager, Created: time.Now(),
		root: s.Root, install: b.Install(s.Manager), hash: s.Hash(), inputs: sortedKeys(s.Files), dirs: s.dirs,
		writes: map[string][]byte{}, lockRel: s.Lockfile, CodeScanned: opts.Files != nil,
	}
	for _, path := range sortedKeys(changes) {
		d := lineDiff(string(s.Files[path]), string(changes[path]))
		add, rem := countChanges(d)
		p.Files = append(p.Files, FileChange{Path: path, Added: add, Removed: rem, Diff: d})
		p.writes[path] = changes[path]
	}
	if !bytes.Equal(sim.lockfile, s.Files[s.Lockfile]) {
		add, rem := countChanges(lineDiff(string(s.Files[s.Lockfile]), string(sim.lockfile)))
		p.Files = append(p.Files, FileChange{Path: s.Lockfile, Lockfile: true, Added: add, Removed: rem})
		p.writes[s.Lockfile] = sim.lockfile
	}

	p.Versions = versionChanges(g, sim.graph)
	p.Direct = directChanges(g, sim.graph)

	var before, after *refs.Index
	if opts.Files != nil {
		before = b.Index(g, s.Root, opts.Files)
		after = b.Index(sim.graph, s.Root, opts.Files)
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
