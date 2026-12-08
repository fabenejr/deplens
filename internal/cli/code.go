package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// loadRefs scans the source files under dir and resolves them against g.
// Unreadable files are reported but do not fail the command.
func loadRefs(code ecosystem.Code, dir string, g *model.Graph, stderr io.Writer) *refs.Index {
	return code.Index(g, dir, scanFiles(code, dir, stderr))
}

// scanFiles scans the source files under dir, reporting unreadable ones.
func scanFiles(code ecosystem.Code, dir string, stderr io.Writer) []scanner.FileResult {
	files, err := code.Scan(dir)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: some files could not be scanned:\n%v\n", err)
	}
	return files
}

// refsResult is the JSON shape of 'deplens refs'.
type refsResult struct {
	Package    string            `json:"package"`
	Targets    []string          `json:"targets"`
	Symbols    []refs.SymbolUse  `json:"symbols"`
	References []model.Reference `json:"references"`
}

func runRefs(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("refs", stderr, false)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	if f.fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: deplens refs [flags] <package>[@version]")
		return exitUsage
	}
	eco, g, exit := f.open(stderr)
	if g == nil {
		return exit
	}
	if eco.Code() == nil {
		return unavailable(stderr, eco, "refs")
	}
	name, version := splitSpec(f.fs.Arg(0))
	var targets []string
	for _, n := range g.Nodes() {
		if n.Name == name && (version == "" || n.Version == version) {
			targets = append(targets, n.ID)
		}
	}
	if len(targets) == 0 {
		fmt.Fprintf(stderr, "deplens: %s is not installed\n", f.fs.Arg(0))
		return exitProblems
	}
	idx := loadRefs(eco.Code(), *f.dir, g, stderr)
	found := idx.To(targets...)
	res := refsResult{Package: f.fs.Arg(0), Targets: targets, Symbols: refs.Symbols(found), References: nonNilRefs(found)}
	return finish(f, stdout, stderr, res, 0, func() { printRefs(stdout, g, res, eco.Info().PlainImport) })
}

func printRefs(w io.Writer, g *model.Graph, res refsResult, plain model.ImportKind) {
	files := map[string]bool{}
	for _, r := range res.References {
		files[r.File] = true
	}
	fmt.Fprintf(w, "%s: %d import(s) in %d file(s)\n", res.Package, len(res.References), len(files))
	if len(res.References) == 0 {
		fmt.Fprintln(w, "No source file imports it. It may be used by tooling, configs or scripts, or only by other packages.")
		return
	}
	if len(res.Symbols) > 0 {
		parts := make([]string, len(res.Symbols))
		for i, s := range res.Symbols {
			parts[i] = fmt.Sprintf("%s (%d)", s.Name, s.Files)
			if s.TypeOnly {
				parts[i] += " [type]"
			}
		}
		fmt.Fprintf(w, "symbols: %s\n", strings.Join(parts, ", "))
	}
	last := ""
	for _, r := range res.References {
		if r.File != last {
			fmt.Fprintf(w, "\n%s  (%s)\n", r.File, g.Node(r.Workspace).Label())
			last = r.File
		}
		detail := strings.Join(r.Symbols, ", ")
		if detail == "" {
			detail = "(side effect)"
		}
		var notes []string
		if r.Kind != string(plain) {
			notes = append(notes, r.Kind)
		}
		if r.TypeOnly {
			notes = append(notes, "type")
		}
		if r.ViaRoot {
			notes = append(notes, "declared only at the root")
		}
		note := ""
		if len(notes) > 0 {
			note = "  [" + strings.Join(notes, ", ") + "]"
		}
		fmt.Fprintf(w, "  %4d  %s  %s%s\n", r.Line, r.Specifier, detail, note)
	}
}

func runUndeclared(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("undeclared", stderr, true)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	eco, g, exit := f.open(stderr)
	if g == nil {
		return exit
	}
	if eco.Code() == nil {
		return unavailable(stderr, eco, "undeclared")
	}
	items := loadRefs(eco.Code(), *f.dir, g, stderr).Undeclared
	if items == nil {
		items = []refs.Undeclared{}
	}
	return finish(f, stdout, stderr, items, len(items), func() {
		if len(items) == 0 {
			fmt.Fprintln(stdout, "Every imported package is declared by its workspace (or by the root).")
			return
		}
		for _, u := range items {
			state := "not installed"
			if u.Installed {
				state = "installed elsewhere, works only if hoisted"
			}
			fmt.Fprintf(stdout, "%-24s %-32s %s, %d file(s), first at %s:%d\n",
				g.Node(u.Workspace).Label(), u.Package, state, u.Files, u.First.File, u.First.Line)
		}
		fmt.Fprintf(stdout, "\n%d undeclared import(s): add them to the workspace's %s\n", len(items), eco.Info().Manifest)
	})
}

func nonNilRefs(r []model.Reference) []model.Reference {
	if r == nil {
		return []model.Reference{}
	}
	return r
}
