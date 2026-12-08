// Package scanner walks a repository and reads the imports of its source
// files with the parser of one language, such as scanner/javascript.
package scanner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"

	"github.com/fabenejr/deplens/internal/model"
)

// Import is one reference from a source file to a module.
type Import = model.Import

// FileResult holds the imports found in one file.
type FileResult struct {
	// Path is relative to the scanned root, using forward slashes.
	Path    string   `json:"path"`
	Imports []Import `json:"imports"`
}

// Parser reads the imports of one file at a time. It is used by a single
// goroutine.
type Parser interface {
	// Parse reads the imports of the file at path (relative to the root).
	Parse(path string, src []byte) ([]Import, error)
	Close()
}

// Language is what Walk needs to know about one language.
type Language struct {
	// Accepts reports whether a file with this name is a source file.
	Accepts func(name string) bool
	// SkipDirs are folder names never descended into, besides ".git".
	SkipDirs []string
	// NewParser returns a parser; Walk closes it.
	NewParser func() Parser
}

// maxFileSize guards against generated bundles; larger files are skipped.
const maxFileSize = 2 << 20 // 2 MiB

// Options configures Walk.
type Options struct {
	// Workers is the number of parallel parsers; 0 means one per CPU.
	Workers int
}

// Walk walks root and scans every source file of lang in parallel, one
// parser per worker. It skips dependency and build folders, nested git
// checkouts and anything matched by .gitignore files. Files that fail to read
// or parse are reported in the returned error (joined) but do not stop the
// scan. Results are sorted by path and omit files without imports. Symlinks
// are not followed.
func Walk(dir string, lang Language, opts Options) ([]FileResult, error) {
	root, err := checkRoot(dir)
	if err != nil {
		return nil, err
	}
	files, errs := listSources(root, lang)

	workers := opts.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	workers = min(workers, max(len(files), 1))

	jobs := make(chan string)
	var (
		mu      sync.Mutex
		results []FileResult
		wg      sync.WaitGroup
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := lang.NewParser()
			defer p.Close()
			for rel := range jobs {
				imports, err := scanFile(p, root, rel)
				mu.Lock()
				if err != nil {
					errs = append(errs, err)
				} else if len(imports) > 0 {
					results = append(results, FileResult{Path: rel, Imports: imports})
				}
				mu.Unlock()
			}
		}()
	}
	for _, f := range files {
		jobs <- f
	}
	close(jobs)
	wg.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].Path < results[j].Path })
	return results, errors.Join(errs...)
}

func scanFile(p Parser, root, rel string) ([]Import, error) {
	src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	return p.Parse(rel, src)
}

// ErrNotDir is returned when the scan root is not a directory.
var ErrNotDir = errors.New("scanner: not a directory")

// checkRoot returns dir as a clean absolute path, after checking it is a
// directory. Everything the scan reads is found by listing below it.
func checkRoot(dir string) (string, error) {
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %s", ErrNotDir, abs)
	}
	return abs, nil
}

// listSources returns the supported source files under root (relative,
// forward slashes, sorted) that the scan should read.
func listSources(root string, lang Language) ([]string, []error) {
	var (
		files []string
		errs  []error
	)
	skip := map[string]bool{".git": true}
	for _, name := range lang.SkipDirs {
		skip[name] = true
	}
	var walk func(abs, rel string, stack ignoreStack)
	walk = func(abs, rel string, stack ignoreStack) {
		if r := loadIgnore(abs, rel, rel == ""); r != nil {
			stack = append(stack[:len(stack):len(stack)], r)
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			errs = append(errs, err)
			return
		}
		for _, e := range entries {
			name := e.Name()
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			childAbs := filepath.Join(abs, name)
			switch {
			case e.IsDir():
				if skip[name] || isNestedCheckout(childAbs) || stack.ignored(childRel, true) {
					continue
				}
				walk(childAbs, childRel, stack)
			case e.Type().IsRegular():
				if !lang.Accepts(name) || stack.ignored(childRel, false) {
					continue
				}
				if info, err := e.Info(); err != nil {
					errs = append(errs, err)
				} else if info.Size() <= maxFileSize {
					files = append(files, childRel)
				}
			}
		}
	}
	walk(root, "", nil)
	return files, errs
}

// isNestedCheckout reports whether dir is a separate git checkout (a nested
// repository, submodule or git worktree), detected by its own ".git" entry.
// Scanning it would count another copy of the code as this repository's.
func isNestedCheckout(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}
