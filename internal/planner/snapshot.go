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

	"github.com/fabenejr/deplens/internal/model"
)

// Files a simulation needs besides the workspace manifests.
const (
	pnpmLockFile      = "pnpm-lock.yaml"
	npmLockFile       = "package-lock.json"
	pnpmWorkspaceFile = "pnpm-workspace.yaml"
	npmrcFile         = ".npmrc"
	pnpmfileFile      = ".pnpmfile.cjs"
	patchesDir        = "patches"
)

const (
	maxFileSize  = 32 << 20 // a lockfile of a very large monorepo
	maxTotalSize = 128 << 20
)

// snapshot is the set of repository files that decide what the package
// manager resolves: manifests, lockfile, workspace and registry config, and
// patches. Paths are slash-separated and relative to the root.
type snapshot struct {
	root       string
	manager    string // "pnpm" or "npm"
	lockfile   string
	workspaces []string // workspace paths, "." for the root
	files      map[string][]byte
}

// ErrUnsafePath is returned for workspace paths that leave the repository.
var ErrUnsafePath = errors.New("path outside the repository")

func takeSnapshot(root string, g *model.Graph) (*snapshot, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	s := &snapshot{root: abs, manager: g.Manager, files: map[string][]byte{}}
	switch g.Manager {
	case "pnpm":
		s.lockfile = pnpmLockFile
	case "npm":
		s.lockfile = npmLockFile
	default:
		return nil, fmt.Errorf("planning changes is not supported for %q", g.Manager)
	}

	total := 0
	read := func(rel string, required bool) error {
		b, err := s.readFile(rel)
		if errors.Is(err, fs.ErrNotExist) && !required {
			return nil
		}
		if err != nil {
			return err
		}
		total += len(b)
		if total > maxTotalSize {
			return fmt.Errorf("repository inputs exceed %d MiB", maxTotalSize>>20)
		}
		s.files[rel] = b
		return nil
	}

	for _, rel := range []string{"package.json", s.lockfile} {
		if err := read(rel, true); err != nil {
			return nil, err
		}
	}
	for _, rel := range []string{pnpmWorkspaceFile, npmrcFile, pnpmfileFile} {
		if err := read(rel, false); err != nil {
			return nil, err
		}
	}
	for _, ws := range g.Workspaces() {
		p := ws.Path
		if p == "" {
			p = "."
		}
		if !safeRel(p) {
			return nil, fmt.Errorf("workspace %q: %w", p, ErrUnsafePath)
		}
		s.workspaces = append(s.workspaces, p)
		if p == "." {
			continue
		}
		if err := read(p+"/package.json", true); err != nil {
			return nil, err
		}
		if err := read(p+"/"+npmrcFile, false); err != nil {
			return nil, err
		}
	}
	sort.Strings(s.workspaces)
	if len(s.workspaces) == 0 || s.workspaces[0] != "." {
		s.workspaces = append([]string{"."}, s.workspaces...)
	}

	patches, err := s.listDir(patchesDir)
	if err != nil {
		return nil, err
	}
	for _, rel := range patches {
		if err := read(rel, true); err != nil {
			return nil, err
		}
	}
	return s, nil
}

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
func (s *snapshot) readFile(rel string) ([]byte, error) {
	if !safeRel(rel) {
		return nil, fmt.Errorf("%q: %w", rel, ErrUnsafePath)
	}
	full := filepath.Join(s.root, filepath.FromSlash(rel))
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
func (s *snapshot) listDir(dir string) ([]string, error) {
	var out []string
	base := filepath.Join(s.root, dir)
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
		rel, err := filepath.Rel(s.root, p)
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
func (s *snapshot) targetWorkspaces(filter []string) ([]string, error) {
	if len(filter) == 0 {
		return s.workspaces, nil
	}
	known := map[string]bool{}
	for _, w := range s.workspaces {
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

// hash fingerprints the inputs, so apply can refuse a plan made against
// files that have changed since.
func (s *snapshot) hash() string {
	h := sha256.New()
	for _, k := range sortedKeys(s.files) {
		fmt.Fprintf(h, "%s\x00%d\x00", k, len(s.files[k]))
		h.Write(s.files[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// writeTo materializes the snapshot, with changes applied, under dir.
func (s *snapshot) writeTo(dir string, changes map[string][]byte) error {
	for rel, b := range s.files {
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
