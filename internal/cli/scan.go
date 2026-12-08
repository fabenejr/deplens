package cli

import (
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/scanner"
)

func runScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print per-file results as JSON")
	ecoID := ecosystemFlag(fs)
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	eco, ok := selectEcosystem(dir, *ecoID, stderr)
	if !ok {
		return exitUsage
	}
	if eco.Code() == nil {
		return unavailable(stderr, eco, "scan")
	}
	results := scanFiles(eco.Code(), dir, stderr)

	if *asJSON {
		if err := writeJSON(stdout, results); err != nil {
			fmt.Fprintf(stderr, "deplens: %v\n", err)
			return exitProblems
		}
		return exitOK
	}
	printScanSummary(stdout, results)
	return exitOK
}

// printScanSummary prints one line per package: files using it and symbols used.
func printScanSummary(w io.Writer, results []scanner.FileResult) {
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
