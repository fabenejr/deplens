package planner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxFileSize  = 32 << 20 // a lockfile of a very large monorepo
	maxTotalSize = 128 << 20
)

// Snapshot is the set of repository files that decide what the package
// manager resolves: manifests, lockfile, workspace and registry config, and
// patches. Paths are slash-separated and relative to the root.
type Snapshot struct {
	Root     string // absolute
	Manager  string
	Lockfile string
	// Workspaces are the workspace paths, "." for the root.
	Workspaces []string
	Files      map[string][]byte

	// dirs were read whole, so a file added to one makes a plan stale.
	dirs  []string
	total int
}

// NewSnapshot returns an empty snapshot of the repository at root.
func NewSnapshot(root, manager, lockfile string) (*Snapshot, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Snapshot{Root: abs, Manager: manager, Lockfile: lockfile, Files: map[string][]byte{}}, nil
}

// Read adds the file at rel. A missing file is an error only when required.
func (s *Snapshot) Read(rel string, required bool) error {
	b, err := s.readFile(rel)
	if errors.Is(err, fs.ErrNotExist) && !required {
		return nil
	}
	if err != nil {
		return err
	}
	s.total += len(b)
	if s.total > maxTotalSize {
		return fmt.Errorf("repository inputs exceed %d MiB", maxTotalSize>>20)
	}
	s.Files[rel] = b
	return nil
}

// ReadDir adds every file under dir.
func (s *Snapshot) ReadDir(dir string) error {
	files, err := s.listDir(dir)
	if err != nil {
		return err
	}
	s.dirs = append(s.dirs, dir)
	for _, rel := range files {
		if err := s.Read(rel, true); err != nil {
			return err
		}
	}
	return nil
}

// SetWorkspaces records the workspace paths, sorted and with the root first.
// Paths that leave the repository are refused.
func (s *Snapshot) SetWorkspaces(paths []string) error {
	for _, p := range paths {
		if p == "" {
			p = "."
		}
		if !safeRel(p) {
			return fmt.Errorf("workspace %q: %w", p, ErrUnsafePath)
		}
		s.Workspaces = append(s.Workspaces, p)
	}
	sort.Strings(s.Workspaces)
	if len(s.Workspaces) == 0 || s.Workspaces[0] != "." {
		s.Workspaces = append([]string{"."}, s.Workspaces...)
	}
	return nil
}

// ErrUnsafePath is returned for workspace paths that leave the repository.
var ErrUnsafePath = errors.New("path outside the repository")

// safeRel reports whether p is a clean relative slash path inside the root.
func safeRel(p string) bool {
	if p == "." {
		return true
	}
	if p == "" || strings.Contains(p, `\`) || path.IsAbs(p) || filepath.IsAbs(p) || path.Clean(p) != p {
		return false
	}
	return p != ".." && !strings.HasPrefix(p, "../")
}

// readFile reads a regular file (never a symlink) under the root.
func (s *Snapshot) readFile(rel string) ([]byte, error) {
	if !safeRel(rel) {
		return nil, fmt.Errorf("%q: %w", rel, ErrUnsafePath)
	}
	full := filepath.Join(s.Root, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", rel)
	}
	if info.Size() > maxFileSize {
		return nil, fmt.Errorf("%s is larger than %d MiB", rel, maxFileSize>>20)
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only
	return io.ReadAll(io.LimitReader(f, maxFileSize+1))
}

// listDir lists the regular files under dir (relative), recursively, without
// following symlinks. A missing directory is empty.
func (s *Snapshot) listDir(dir string) ([]string, error) {
	var out []string
	base := filepath.Join(s.Root, dir)
	info, err := os.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(s.Root, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out, err
}

// targetWorkspaces resolves a workspace filter; empty means all of them.
func (s *Snapshot) targetWorkspaces(filter []string) ([]string, error) {
	if len(filter) == 0 {
		return s.Workspaces, nil
	}
	known := map[string]bool{}
	for _, w := range s.Workspaces {
		known[w] = true
	}
	var out []string
	for _, w := range filter {
		w = strings.TrimSuffix(w, "/")
		if !known[w] {
			return nil, fmt.Errorf("%w: unknown workspace %q", ErrInvalidOp, w)
		}
		out = append(out, w)
	}
	return out, nil
}

// Hash fingerprints the inputs, so apply can refuse a plan made against
// files that have changed since.
func (s *Snapshot) Hash() string {
	h := sha256.New()
	for _, k := range sortedKeys(s.Files) {
		fmt.Fprintf(h, "%s\x00%d\x00", k, len(s.Files[k]))
		h.Write(s.Files[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// writeTo materializes the snapshot, with changes applied, under dir.
func (s *Snapshot) writeTo(dir string, changes map[string][]byte) error {
	for rel, b := range s.Files {
		if c, ok := changes[rel]; ok {
			b = c
		}
		if err := writeFileUnder(dir, rel, b); err != nil {
			return err
		}
	}
	return nil
}

func writeFileUnder(dir, rel string, b []byte) error {
	if !safeRel(rel) {
		return fmt.Errorf("%q: %w", rel, ErrUnsafePath)
	}
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, b, 0o644)
}
