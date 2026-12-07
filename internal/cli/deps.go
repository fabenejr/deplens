package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/lockfile"
	"github.com/fabenejr/deplens/internal/lockfile/npm"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
)

// adapters lists the supported lockfile formats, in detection order.
var adapters = []lockfile.Adapter{pnpm.Adapter{}, npm.Adapter{}}

// depFlags are shared by the commands that read the lockfile.
type depFlags struct {
	fs     *flag.FlagSet
	dir    *string
	asJSON *bool
	check  *bool
}

func newDepFlags(name string, stderr io.Writer, withCheck bool) depFlags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	f := depFlags{
		fs:     fs,
		dir:    fs.String("dir", ".", "repository root containing the lockfile"),
		asJSON: fs.Bool("json", false, "machine-readable output"),
	}
	if withCheck {
		f.check = fs.Bool("check", false, "exit with status 1 when problems are found")
	}
	return f
}

func loadGraph(dir string, stderr io.Writer) (*model.Graph, bool) {
	g, err := lockfile.Load(dir, adapters...)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return nil, false
	}
	return g, true
}

// finish renders a result and computes the exit code for -check.
func finish(f depFlags, stdout, stderr io.Writer, v any, problems int, text func()) int {
	if *f.asJSON {
		if err := writeJSON(stdout, v); err != nil {
			fmt.Fprintf(stderr, "deplens: %v\n", err)
			return exitProblems
		}
	} else {
		text()
	}
	if f.check != nil && *f.check && problems > 0 {
		return exitProblems
	}
	return exitOK
}

func runWhy(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("why", stderr, false)
	maxPaths := f.fs.Int("max-paths", 20, "maximum number of chains to show")
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	if f.fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: deplens why [flags] <package>[@version]")
		return exitUsage
	}
	g, ok := loadGraph(*f.dir, stderr)
	if !ok {
		return exitProblems
	}
	name, version := pnpm.SplitKey(f.fs.Arg(0)) // "react", "@scope/a@1.0.0"
	res := graph.Why(g, name, graph.WhyOptions{MaxPaths: *maxPaths, Version: version})
	if len(res.Targets) == 0 {
		fmt.Fprintf(stderr, "deplens: %s is not installed\n", f.fs.Arg(0))
		return exitProblems
	}
	return finish(f, stdout, stderr, res, 0, func() { printWhy(stdout, g, res) })
}

func printWhy(w io.Writer, g *model.Graph, res graph.WhyResult) {
	instances := map[string]int{}
	for _, t := range res.Targets {
		instances[t.Label()]++
	}
	for _, label := range sortedKeys(toSet(instances)) {
		extra := ""
		if instances[label] > 1 {
			extra = fmt.Sprintf(" (%d instances: different peer dependencies)", instances[label])
		}
		fmt.Fprintf(w, "%s%s\n", label, extra)
	}
	seen := map[string]bool{}
	var deps []string
	for _, e := range res.Dependents {
		d := fmt.Sprintf("%s [%s]", g.Node(e.From).Label(), e.Kind)
		if !seen[d] {
			seen[d] = true
			deps = append(deps, d)
		}
	}
	fmt.Fprintf(w, "direct dependents (%d): %s\n\nchains from workspaces:\n", len(deps), strings.Join(deps, ", "))
	for _, p := range res.Paths {
		var b strings.Builder
		b.WriteString(g.Node(p.Workspace).Label())
		for _, h := range p.Hops {
			to := g.Node(h.To)
			label := to.Label()
			if h.Alias != "" {
				label = fmt.Sprintf("%s (alias of %s)", h.Alias, label)
			}
			fmt.Fprintf(&b, " → %s [%s]", label, h.Kind)
		}
		fmt.Fprintln(w, b.String())
	}
	if res.Truncated {
		fmt.Fprintln(w, "… more chains exist; raise -max-paths to see them")
	}
}

func runDrift(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("drift", stderr, true)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	g, ok := loadGraph(*f.dir, stderr)
	if !ok {
		return exitProblems
	}
	items := graph.Drift(g)
	return finish(f, stdout, stderr, items, len(items), func() {
		if len(items) == 0 {
			fmt.Fprintln(stdout, "No version drift: every workspace uses the same version of each direct dependency.")
			return
		}
		for _, it := range items {
			fmt.Fprintf(stdout, "%s  (%s)\n", it.Name, strings.Join(it.Versions, " ≠ "))
			for _, u := range it.Usages {
				fmt.Fprintf(stdout, "  %-28s %-12s %s  [%s]\n", u.Workspace, u.Version, u.Specifier, u.Kind)
			}
		}
		fmt.Fprintf(stdout, "\n%d package(s) with drift\n", len(items))
	})
}

func runDupes(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("dupes", stderr, true)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	g, ok := loadGraph(*f.dir, stderr)
	if !ok {
		return exitProblems
	}
	items := graph.Duplicates(g)
	return finish(f, stdout, stderr, items, len(items), func() {
		if len(items) == 0 {
			fmt.Fprintln(stdout, "No duplicates: every package is installed once.")
			return
		}
		for _, it := range items {
			parts := make([]string, len(it.Versions))
			for i, v := range it.Versions {
				parts[i] = v.Version
				if v.Instances > 1 {
					parts[i] += fmt.Sprintf(" ×%d", v.Instances)
				}
			}
			fmt.Fprintf(stdout, "%-40s %s\n", it.Name, strings.Join(parts, ", "))
		}
		fmt.Fprintf(stdout, "\n%d duplicated package(s); ×N = peer-dependency instances. Use 'deplens why <pkg>' for chains.\n", len(items))
	})
}

func runPeers(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("peers", stderr, true)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	g, ok := loadGraph(*f.dir, stderr)
	if !ok {
		return exitProblems
	}
	issues := graph.Peers(g)
	return finish(f, stdout, stderr, issues, len(issues), func() {
		if len(issues) == 0 {
			fmt.Fprintln(stdout, "No peer dependency problems.")
			return
		}
		for _, is := range issues {
			found := "not installed"
			if is.Found != "" {
				found = "found " + is.Found
			}
			opt := ""
			if is.Optional {
				opt = " (optional peer)"
			}
			fmt.Fprintf(stdout, "%s %s: needs %s %s, %s%s\n", strings.ToUpper(is.Kind), is.Package, is.Peer, is.Range, found, opt)
			fmt.Fprintf(stdout, "  required by: %s\n", strings.Join(is.Dependents, ", "))
		}
		fmt.Fprintf(stdout, "\n%d peer problem(s)\n", len(issues))
	})
}

func toSet(m map[string]int) map[string]bool {
	s := make(map[string]bool, len(m))
	for k := range m {
		s[k] = true
	}
	return s
}
