package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
)

// depFlags are shared by the commands that read the lockfile.
type depFlags struct {
	fs     *flag.FlagSet
	dir    *string
	eco    *string
	asJSON *bool
	check  *bool
}

func newDepFlags(name string, stderr io.Writer, withCheck bool) depFlags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	f := depFlags{
		fs:     fs,
		dir:    fs.String("dir", ".", "repository root containing the lockfile"),
		eco:    ecosystemFlag(fs),
		asJSON: fs.Bool("json", false, "machine-readable output"),
	}
	if withCheck {
		f.check = fs.Bool("check", false, "exit with status 1 when problems are found")
	}
	return f
}

// open picks the ecosystem and reads its lockfile. When it returns no graph,
// it has reported why and code is the exit status.
func (f depFlags) open(stderr io.Writer) (eco ecosystem.Ecosystem, g *model.Graph, code int) {
	eco, ok := selectEcosystem(*f.dir, *f.eco, stderr)
	if !ok {
		return nil, nil, exitUsage
	}
	g, ok = loadGraph(eco, *f.dir, stderr)
	if !ok {
		return eco, nil, exitProblems
	}
	return eco, g, exitOK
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
	eco, g, code := f.open(stderr)
	if g == nil {
		return code
	}
	name, version := splitSpec(f.fs.Arg(0)) // "react", "@scope/a@1.0.0"
	res := graph.Why(g, name, graph.WhyOptions{MaxPaths: *maxPaths, Version: version})
	if len(res.Targets) == 0 {
		fmt.Fprintf(stderr, "deplens: %s is not installed\n", f.fs.Arg(0))
		return exitProblems
	}
	return finish(f, stdout, stderr, res, 0, func() { printWhy(stdout, g, res, eco.Capabilities(g.Manager).Peers) })
}

func printWhy(w io.Writer, g *model.Graph, res graph.WhyResult, peers bool) {
	instances := map[string]int{}
	for _, t := range res.Targets {
		instances[t.Label()]++
	}
	for _, label := range sortedKeys(toSet(instances)) {
		extra := ""
		if instances[label] > 1 {
			why := "different peer dependencies"
			if !peers {
				why = "different sources"
			}
			extra = fmt.Sprintf(" (%d instances: %s)", instances[label], why)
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
	_, g, code := f.open(stderr)
	if g == nil {
		return code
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
	eco, g, code := f.open(stderr)
	if g == nil {
		return code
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
		peers := ""
		if eco.Capabilities(g.Manager).Peers {
			peers = " ×N = peer-dependency instances."
		}
		fmt.Fprintf(stdout, "\n%d duplicated package(s);%s Use 'deplens why <pkg>' for chains.\n", len(items), peers)
		if note := eco.Info().DuplicateNote; note != "" {
			fmt.Fprintln(stdout, note)
		}
	})
}

func runPeers(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("peers", stderr, true)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	eco, g, code := f.open(stderr)
	if g == nil {
		return code
	}
	if !eco.Capabilities(g.Manager).Peers {
		return unavailable(stderr, eco, "peers")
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
