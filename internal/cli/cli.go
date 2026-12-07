// Package cli wires deplens subcommands. It holds no business logic: each
// command parses flags, calls an internal package and renders the result.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/scanner"
)

// Version is set at build time via -ldflags "-X .../internal/cli.Version=...".
var Version = "dev"

const usage = `deplens — see, explain and manage your Node.js dependencies

Usage:
  deplens <command> [flags]

Commands:
  scan [dir]   (experimental, M0) list packages imported by source files
  version      print the version

Run 'deplens <command> -h' for command flags.
`

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, Version)
		return 0
	case "scan":
		return runScan(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "deplens: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func runScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print per-file results as JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	s := scanner.New()
	defer s.Close()
	results, err := s.ScanDir(dir)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: some files could not be scanned:\n%v\n", err)
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(results); err != nil {
			fmt.Fprintf(stderr, "deplens: %v\n", err)
			return 1
		}
		return 0
	}
	printSummary(stdout, results)
	return 0
}

// printSummary prints one line per npm package: files using it and symbols used.
func printSummary(w io.Writer, results []scanner.FileResult) {
	type usage struct {
		files   map[string]bool
		symbols map[string]bool
	}
	pkgs := map[string]*usage{}
	for _, f := range results {
		for _, imp := range f.Imports {
			if imp.Package == "" {
				continue
			}
			u := pkgs[imp.Package]
			if u == nil {
				u = &usage{files: map[string]bool{}, symbols: map[string]bool{}}
				pkgs[imp.Package] = u
			}
			u.files[f.Path] = true
			for _, s := range imp.Symbols {
				u.symbols[s] = true
			}
		}
	}
	names := make([]string, 0, len(pkgs))
	for n := range pkgs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		u := pkgs[n]
		fmt.Fprintf(w, "%s\t%d file(s)\t%s\n", n, len(u.files), strings.Join(sortedKeys(u.symbols), ", "))
	}
	fmt.Fprintf(w, "\n%d package(s) referenced in %d file(s)\n", len(names), len(results))
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
