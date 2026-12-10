package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing/fstest"

	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/server"
	"github.com/fabenejr/deplens/internal/vuln"
)

const vulnSourceHelp = "where known vulnerabilities come from: osv (OSV.dev, no account), snyk (your signed-in Snyk CLI), auto (snyk when signed in, else osv) or off. Only package names and versions are sent, never source code"

// vulnSourceFlag adds -vuln-source to fs.
func vulnSourceFlag(fs *flag.FlagSet) *string {
	return fs.String("vuln-source", "osv", vulnSourceHelp)
}

// newVulnSource checks the flag's value and returns the source; nil for off.
func newVulnSource(ctx context.Context, value string, stderr io.Writer) (vuln.Source, bool) {
	choice, err := vuln.ParseSource(value)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return nil, false
	}
	return vuln.Select(ctx, choice, cache.Default(), "deplens/"+Version), true
}

func runVulns(args []string, stdout, stderr io.Writer) int {
	f := newDepFlags("vulns", stderr, true)
	source := vulnSourceFlag(f.fs)
	if code, ok := parseFlags(f.fs, args); !ok {
		return code
	}
	eco, g, code := f.open(stderr)
	if g == nil {
		return code
	}
	if !vuln.Supports(eco.Info().ID) {
		return unavailable(stderr, eco, "vulns")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	src, ok := newVulnSource(ctx, *source, stderr)
	if !ok {
		return exitUsage
	}
	if src == nil {
		fmt.Fprintln(stderr, "deplens: -vuln-source off: nothing to check")
		return exitUsage
	}
	root, err := filepath.Abs(*f.dir)
	if err != nil {
		root = *f.dir
	}
	srv, err := server.New(eco, g, nil, root, fstest.MapFS{})
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	srv.EnableVulnerabilities(server.VulnConfig{Source: src})
	rep := srv.Vulnerabilities(ctx)
	if rep.Status == "error" || rep.Status == "offline" {
		fmt.Fprintf(stderr, "deplens: %s\n", rep.Error)
		if *f.asJSON {
			_ = writeJSON(stdout, rep)
		}
		return exitProblems
	}
	return finish(f, stdout, stderr, rep, len(rep.Items), func() { printVulns(stdout, rep) })
}

func printVulns(w io.Writer, rep server.VulnerabilityReport) {
	from := map[string]string{"osv": "OSV.dev", "snyk": "Snyk"}[rep.Source]
	if len(rep.Items) == 0 {
		fmt.Fprintf(w, "No known vulnerabilities in %d checked package version(s) (source: %s).\n", rep.Checked, from)
	}
	for _, it := range rep.Items {
		fmt.Fprintf(w, "%s@%s  [%s]", it.Name, it.Version, it.Severity)
		switch {
		case it.Fixed != "" && it.FixesAll:
			fmt.Fprintf(w, "  fixed in %s", it.Fixed)
		case it.Fixed != "":
			fmt.Fprintf(w, "  %s fixes some; others have no fix", it.Fixed)
		default:
			fmt.Fprint(w, "  no fixed version known")
		}
		fmt.Fprintln(w)
		for _, a := range it.Advisories {
			ids := a.ID
			if len(a.Aliases) > 0 {
				ids += " (" + strings.Join(a.Aliases, ", ") + ")"
			}
			fmt.Fprintf(w, "  - %s %s: %s\n", a.Severity, ids, a.Summary)
		}
		if len(it.Workspaces) > 0 {
			fmt.Fprintf(w, "  used by: %s\n", strings.Join(it.Workspaces, ", "))
		}
		if !it.Direct && len(it.Via) > 0 {
			fmt.Fprintf(w, "  brought in by: %s\n", strings.Join(it.Via, ", "))
		}
	}
	if len(rep.Items) > 0 {
		fmt.Fprintf(w, "\n%d vulnerable package version(s) out of %d checked (source: %s)\n", len(rep.Items), rep.Checked, from)
	}
	if rep.Unchecked > 0 {
		fmt.Fprintf(w, "%d package version(s) not checked: %s\n", rep.Unchecked, rep.Error)
	}
}
