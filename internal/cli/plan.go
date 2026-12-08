package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/scanner"
)

const planUsage = `usage:
  deplens plan update <pkg> [range]          set a new range (default: ^latest)
  deplens plan remove <pkg>                  remove it from every workspace
  deplens plan replace <old> <new> [range]   swap a package for another (default: ^latest)
  deplens plan align <pkg> [range]           one range everywhere (default: the newest in use)
  deplens plan catalog <pkg> [range]         move it to the pnpm catalog

flags:
  -dir string        repository root (default ".")
  -ecosystem id      read this ecosystem instead of the detected one
  -workspace list    only these workspace paths, comma-separated (e.g. apps/web)
  -apply             write the plan on a new git branch and commit it
  -no-code           skip the code impact (no source scan)
  -json              machine-readable output
`

// stringList is a repeatable, comma-separated flag.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			*s = append(*s, p)
		}
	}
	return nil
}

// planResult is the JSON shape of 'deplens plan'.
type planResult struct {
	Plan    *planner.Plan    `json:"plan"`
	Applied *planner.Applied `json:"applied,omitempty"`
}

func runPlan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, planUsage) }
	dir := fs.String("dir", ".", "repository root")
	ecoID := ecosystemFlag(fs)
	var workspaces stringList
	fs.Var(&workspaces, "workspace", "only these workspace paths")
	apply := fs.Bool("apply", false, "write the plan on a new git branch")
	noCode := fs.Bool("no-code", false, "skip the code impact")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	op, ok := parseOp(fs.Args())
	if !ok {
		fmt.Fprint(stderr, planUsage)
		return exitUsage
	}
	op.Workspaces = workspaces
	eco, ok := selectEcosystem(*dir, *ecoID, stderr)
	if !ok {
		return exitUsage
	}
	backend := eco.Planner()
	if backend == nil {
		return unavailable(stderr, eco, "plan")
	}
	if err := validateOpShape(op, backend.ValidName); err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitUsage
	}

	g, ok := loadGraph(eco, *dir, stderr)
	if !ok {
		return exitProblems
	}
	var files []scanner.FileResult
	if !*noCode && eco.Code() != nil {
		files = scanFiles(eco.Code(), *dir, stderr)
		if files == nil {
			files = []scanner.FileResult{}
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if !*asJSON {
		fmt.Fprintf(stdout, "Resolving with %s in a temporary copy...\n", g.Manager)
	}
	p, err := planner.Build(ctx, *dir, g, op, planner.Options{Backend: backend, Files: files})
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	res := planResult{Plan: p}
	if *apply {
		res.Applied, err = p.Apply(ctx)
		if err != nil {
			if *asJSON {
				_ = writeJSON(stdout, res)
			} else {
				printPlan(stdout, p)
			}
			fmt.Fprintf(stderr, "deplens: not applied: %v\n", err)
			return exitProblems
		}
	}
	if *asJSON {
		if err := writeJSON(stdout, res); err != nil {
			fmt.Fprintf(stderr, "deplens: %v\n", err)
			return exitProblems
		}
		return exitOK
	}
	printPlan(stdout, p)
	if a := res.Applied; a != nil {
		fmt.Fprintf(stdout, "\nCommitted %s on branch %s (from %s).\nRun `%s` to update %s, then test.\n", a.Commit, a.Branch, a.Base, a.Next, backend.Install(g.Manager).Updates)
	} else {
		fmt.Fprintln(stdout, "\nNothing was written. Run again with -apply to commit this on a new branch.")
	}
	return exitOK
}

// parseOp maps positional arguments to an op.
func parseOp(args []string) (planner.Op, bool) {
	if len(args) < 2 {
		return planner.Op{}, false
	}
	kind, rest := planner.OpKind(args[0]), args[1:]
	op := planner.Op{Kind: kind, Package: rest[0]}
	switch kind {
	case planner.OpUpdate, planner.OpAlign, planner.OpCatalog:
		if len(rest) > 2 {
			return op, false
		}
		if len(rest) == 2 {
			op.Spec = rest[1]
		}
	case planner.OpRemove:
		if len(rest) != 1 {
			return op, false
		}
	case planner.OpReplace:
		if len(rest) < 2 || len(rest) > 3 {
			return op, false
		}
		op.With = rest[1]
		if len(rest) == 3 {
			op.Spec = rest[2]
		}
	default:
		return op, false
	}
	return op, true
}

// validateOpShape checks the op before any work; a missing range for update
// or replace is filled in later from the registry.
func validateOpShape(op planner.Op, validName func(string) bool) error {
	probe := op
	if probe.Spec == "" && (op.Kind == planner.OpUpdate || op.Kind == planner.OpReplace) {
		probe.Spec = "latest"
	}
	return probe.Validate(validName)
}

func printPlan(w io.Writer, p *planner.Plan) {
	fmt.Fprintf(w, "\n%s\n", p.Title)

	fmt.Fprintln(w, "\nFiles")
	for _, f := range p.Files {
		note := ""
		if f.Lockfile {
			note = "  (generated by " + p.Manager + ")"
		}
		fmt.Fprintf(w, "  %s  +%d -%d%s\n", f.Path, f.Added, f.Removed, note)
		for _, l := range f.Diff {
			switch l.Op {
			case "+", "-":
				fmt.Fprintf(w, "    %s %s\n", l.Op, l.Text)
			case "~":
				fmt.Fprintf(w, "    ... %s\n", l.Text)
			default:
				fmt.Fprintf(w, "      %s\n", l.Text)
			}
		}
	}

	if len(p.Direct) > 0 {
		fmt.Fprintln(w, "\nDirect dependencies")
		for _, d := range p.Direct {
			fmt.Fprintf(w, "  %-24s %-34s %s -> %s\n", d.Workspace, d.Package+" ["+d.Kind+"]", declared(d.BeforeSpec, d.BeforeVersion), declared(d.AfterSpec, d.AfterVersion))
		}
	}
	fmt.Fprintln(w, "\nInstalled versions")
	if len(p.Versions) == 0 {
		fmt.Fprintln(w, "  no change")
	}
	for _, v := range p.Versions {
		fmt.Fprintf(w, "  %-32s %s -> %s\n", v.Name, joinOr(v.Before, "none"), joinOr(v.After, "none"))
	}

	printProblems(w, "Problems introduced", p.Introduced)
	printProblems(w, "Problems fixed", p.Fixed)

	if !p.CodeScanned {
		return
	}
	fmt.Fprintln(w, "\nCode that imports what changes")
	if len(p.Code) == 0 {
		fmt.Fprintln(w, "  none")
	}
	for _, c := range p.Code {
		syms := make([]string, len(c.Symbols))
		for i, s := range c.Symbols {
			syms[i] = s.Name
		}
		mark := ""
		if c.Breaks {
			mark = "  WILL BREAK: no longer declared"
		}
		fmt.Fprintf(w, "  %s in %s: %d file(s)%s\n", c.Package, c.Workspace, c.Files, mark)
		if len(syms) > 0 {
			fmt.Fprintf(w, "    uses %s\n", strings.Join(syms, ", "))
		}
		for i, r := range c.Refs {
			if i == 5 {
				fmt.Fprintf(w, "    and %d more\n", len(c.Refs)-5)
				break
			}
			fmt.Fprintf(w, "    %s:%d\n", r.File, r.Line)
		}
	}
}

func printProblems(w io.Writer, title string, ps []planner.Problem) {
	if len(ps) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s\n", title)
	for _, p := range ps {
		fmt.Fprintf(w, "  [%s] %s: %s\n", p.Kind, p.Subject, p.Detail)
	}
}

func declared(spec, version string) string {
	switch {
	case spec == "" && version == "":
		return "(none)"
	case spec == "" || spec == version:
		return version
	default:
		return spec + " (" + version + ")"
	}
}

func joinOr(vs []string, empty string) string {
	if len(vs) == 0 {
		return empty
	}
	return strings.Join(vs, ", ")
}
