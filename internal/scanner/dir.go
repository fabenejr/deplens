package scanner

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// FileResult holds the imports found in one file.
type FileResult struct {
	// Path is relative to the scanned root, using forward slashes.
	Path    string   `json:"path"`
	Imports []Import `json:"imports"`
}

// skipDirs are never descended into.
var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "dist": true, "build": true,
	"coverage": true, ".next": true, ".turbo": true, ".cache": true, "out": true,
}

// maxFileSize guards against generated bundles; larger files are skipped.
const maxFileSize = 2 << 20 // 2 MiB

// ScanDir walks root and scans every supported source file. Files that fail to
// read are reported in the returned error (joined) but do not stop the walk.
// Symlinks are not followed.
func (s *Scanner) ScanDir(root string) ([]FileResult, error) {
	var results []FileResult
	var errs []error
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || isNestedCheckout(path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		lang, err := LangFor(path)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		if info.Size() > maxFileSize {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		imports, err := s.Scan(lang, src)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			return nil
		}
		if len(imports) == 0 {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		results = append(results, FileResult{Path: filepath.ToSlash(rel), Imports: imports})
		return nil
	})
	if walkErr != nil {
		errs = append(errs, walkErr)
	}
	return results, errors.Join(errs...)
}

// isNestedCheckout reports whether dir is a separate git checkout (a nested
// repository, submodule or git worktree), detected by its own ".git" entry.
// Scanning it would count another copy of the code as this repository's.
func isNestedCheckout(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}
