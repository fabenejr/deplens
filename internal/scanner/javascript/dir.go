package javascript

import (
	"fmt"

	"github.com/fabenejr/deplens/internal/scanner"
)

// FileResult holds the imports found in one file.
type FileResult = scanner.FileResult

// Options configures ScanDir.
type Options = scanner.Options

// ErrNotDir is returned when the scan root is not a directory.
var ErrNotDir = scanner.ErrNotDir

// language is what scanner.Walk needs to read a JavaScript or TypeScript tree.
var language = scanner.Language{
	Accepts: func(name string) bool {
		_, err := LangFor(name)
		return err == nil
	},
	SkipDirs:  []string{"node_modules", "dist", "build", "coverage", ".next", ".turbo", ".cache", "out"},
	NewParser: func() scanner.Parser { return New() },
}

// ScanDir scans every JavaScript and TypeScript file under dir (scanner.Walk).
func ScanDir(dir string, opts Options) ([]FileResult, error) {
	return scanner.Walk(dir, language, opts)
}

// Parse implements scanner.Parser.
func (s *Scanner) Parse(path string, src []byte) ([]Import, error) {
	lang, err := LangFor(path)
	if err != nil {
		return nil, nil
	}
	imports, err := s.Scan(lang, src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return imports, nil
}
