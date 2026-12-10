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

	"github.com/fabenejr/deplens/internal/ai"
	"github.com/fabenejr/deplens/internal/apidiff"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/vuln"
)

const explainUsage = `usage:
  deplens explain <pkg> [to]          from the installed version to [to] (default: latest)
  deplens explain <pkg> <from> <to>   between two published versions

Reads the changelog and compares the type declarations of both versions,
filtered to the symbols your code imports. With an AI provider configured
(deplens auth login), a model summarizes that evidence; every claim cites it or is marked as a guess.

flags:
  -dir string   repository root (default ".")
  -ecosystem id read this ecosystem instead of the detected one
  -provider id  use this provider instead of the saved one (see deplens auth)
  -model name   use this model
  -no-ai        do not call the model, even with a key
  -dry-run      print exactly what would be sent to the model, and stop
  -no-code      skip the source scan (every API change is listed)
  -json         machine-readable output
  -vuln-source  osv (default), snyk, auto or off: add the known vulnerabilities
                of the installed version, and whether the target fixes them

environment:
  GITHUB_TOKEN  optional, raises GitHub's rate limit for release notes
`

// explainResult is the JSON shape of 'deplens explain'.
type explainResult struct {
	Evidence *explain.Evidence `json:"evidence"`
	Payload  *explain.Payload  `json:"payload,omitempty"`
	Report   *explain.Report   `json:"report,omitempty"`
	AIError  string            `json:"aiError,omitempty"`
}

func runExplain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, explainUsage) }
	dir := fs.String("dir", ".", "repository root")
	ecoID := ecosystemFlag(fs)
	provider := fs.String("provider", "", "AI provider")
	modelName := fs.String("model", "", "AI model")
	noAI := fs.Bool("no-ai", false, "do not call the model")
	dryRun := fs.Bool("dry-run", false, "print the model's input and stop")
	noCode := fs.Bool("no-code", false, "skip the source scan")
	asJSON := fs.Bool("json", false, "machine-readable output")
	vulnSource := vulnSourceFlag(fs)
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	if fs.NArg() < 1 || fs.NArg() > 3 {
		fmt.Fprint(stderr, explainUsage)
		return exitUsage
	}
	root, err := filepath.Abs(*dir)
	if err != nil {
		root = *dir
	}
	eco, ok := selectEcosystem(root, *ecoID, stderr)
	if !ok {
		return exitUsage
	}
	c := cache.Default()
	src := eco.Sources(root, c, os.Getenv("GITHUB_TOKEN"))
	if src == nil {
		return unavailable(stderr, eco, "explain")
	}
	req := explain.Request{Package: fs.Arg(0), To: "latest"}
	if !eco.ValidName(req.Package) {
		fmt.Fprintf(stderr, "deplens: %q is not a valid package name\n", req.Package)
		return exitUsage
	}
	switch fs.NArg() {
	case 2:
		req.To = fs.Arg(1)
	case 3:
		req.From, req.To = fs.Arg(1), fs.Arg(2)
		if src.Versions.Release(req.From) != req.From {
			fmt.Fprintf(stderr, "deplens: %q is not an exact version\n", req.From)
			return exitUsage
		}
	}

	// The repository gives the installed version and the imported symbols;
	// explaining two explicit versions works outside one too.
	g, gerr := eco.Load(root)
	if fs.NArg() < 3 {
		if gerr != nil {
			fmt.Fprintf(stderr, "deplens: %v\n(give both versions to explain a package outside a repository)\n", gerr)
			return exitProblems
		}
		req.From = installedVersion(g, req.Package)
		if req.From == "" {
			fmt.Fprintf(stderr, "deplens: %s is not installed here; give both versions: deplens explain %s <from> <to>\n", req.Package, req.Package)
			return exitProblems
		}
	}
	if g != nil && !*noCode && eco.Code() != nil {
		req.Used = usedSymbols(eco.Code(), g, root, req.Package, stderr)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if req.From != "" && vuln.Supports(eco.Info().ID) {
		vsrc, ok := newVulnSource(ctx, *vulnSource, eco.Info().ID, stderr)
		if !ok {
			return exitUsage
		}
		req.Vulns = vulnsOf(ctx, vsrc, eco.Info().ID, root, req, src.Versions.Compare, stderr)
	}
	e, err := explain.Gather(ctx, *src, req)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	res := explainResult{Evidence: e}
	payload := explain.BuildPayload(e)

	if *dryRun {
		res.Payload = &payload
		if *asJSON {
			return jsonOut(stdout, stderr, res)
		}
		printEvidence(stdout, e, src.API != nil)
		fmt.Fprintf(stdout, "\nThis is exactly what would be sent (%d characters):\n\n--- system ---\n%s\n--- prompt ---\n%s", len(payload.System)+len(payload.Prompt), payload.System, payload.Prompt)
		return exitOK
	}

	var p ai.Provider
	if !*noAI {
		p, err = aiProvider(*provider, *modelName)
		if err != nil {
			res.AIError = err.Error()
		}
	}
	if p != nil {
		res.Report, err = explain.Run(ctx, p, e, c)
		if err != nil {
			res.AIError = err.Error()
		}
	}
	if *asJSON {
		return jsonOut(stdout, stderr, res)
	}
	printEvidence(stdout, e, src.API != nil)
	switch {
	case res.Report != nil:
		printReport(stdout, res.Report, len(payload.System)+len(payload.Prompt))
	case res.AIError != "":
		fmt.Fprintf(stdout, "\nAI summary failed: %s\n", res.AIError)
	case !*noAI:
		fmt.Fprintln(stdout, "\nFor an AI summary of this evidence, run `deplens auth login` (see what would be sent with -dry-run).")
	}
	return exitOK
}

func jsonOut(stdout, stderr io.Writer, v any) int {
	if err := writeJSON(stdout, v); err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return exitProblems
	}
	return exitOK
}

// installedVersion is the lowest installed version of pkg, so the
// explanation covers every installed copy.
func installedVersion(g *model.Graph, pkg string) string {
	low := ""
	for _, n := range g.Nodes() {
		if n.Kind != model.KindPackage || n.Name != pkg {
			continue
		}
		v := g.Release(n.Version)
		if v != "" && (low == "" || g.CompareVersions(v, low) < 0) {
			low = v
		}
	}
	return low
}

// usedSymbols scans the code and returns the export names it imports from
// pkg; an empty (non-nil) list when nothing imports a named symbol.
func usedSymbols(code ecosystem.Code, g *model.Graph, root, pkg string, stderr io.Writer) []string {
	idx := loadRefs(code, root, g, stderr)
	var ids []string
	for _, n := range g.Nodes() {
		if n.Kind == model.KindPackage && n.Name == pkg {
			ids = append(ids, n.ID)
		}
	}
	used := []string{}
	for _, s := range refs.Symbols(idx.To(ids...)) {
		used = append(used, s.Name)
	}
	return used
}

// printEvidence prints e; apiDiff is false when the ecosystem cannot compare
// two versions' APIs, so that section is left out.
func printEvidence(w io.Writer, e *explain.Evidence, apiDiff bool) {
	from := e.From
	if from == "" {
		from = "(new)"
	}
	fmt.Fprintf(w, "%s %s → %s\n", e.Package, from, e.To)
	switch {
	case !e.Scanned:
		fmt.Fprintln(w, "Code not scanned: every API change is listed.")
	case len(e.Used) == 0:
		fmt.Fprintln(w, "Your code imports no named symbol from it.")
	default:
		fmt.Fprintf(w, "Your code imports: %s\n", strings.Join(e.Used, ", "))
	}
	printAdvisories(w, e)
	if apiDiff {
		printAPI(w, e)
	}
	printChangelog(w, e)
}

func printAdvisories(w io.Writer, e *explain.Evidence) {
	if len(e.Advisories) == 0 {
		return
	}
	fmt.Fprintln(w, "\nKnown vulnerabilities of "+e.From)
	for _, a := range e.Advisories {
		verdict := "unknown whether " + e.To + " fixes it"
		switch {
		case a.Known && a.FixedByUpgrade:
			verdict = "fixed in " + e.To
		case a.Known && a.Fixed != "":
			verdict = "NOT fixed in " + e.To + "; first fixed in " + a.Fixed
		case a.Known:
			verdict = "NOT fixed in " + e.To + "; no fix known"
		}
		fmt.Fprintf(w, "  [%s] %s %s: %s (%s)\n", a.Ref, a.Severity, a.ID, a.Summary, verdict)
	}
}

func printAPI(w io.Writer, e *explain.Evidence) {
	fmt.Fprintln(w, "\nType declarations")
	switch {
	case e.API.Unsupported != "":
		fmt.Fprintf(w, "  not compared: %s\n", e.API.Unsupported)
	case len(e.API.Changes) == 0:
		fmt.Fprintf(w, "  nothing you use changed (whole API: %d removed, %d changed, %d added)\n", e.API.Removed, e.API.Changed, e.API.Added)
	default:
		for _, c := range e.API.Changes {
			via := ""
			if c.Via != "" {
				via = " (through " + c.Via + ")"
			}
			fmt.Fprintf(w, "  %-4s %-8s %s %s%s\n", c.ID, c.Change, c.Kind, c.Symbol, via)
			printMembers(w, "removed", c.RemovedMembers)
			printMembers(w, "changed", c.ChangedMembers)
			if c.Change == apidiff.Changed && c.After != "" {
				fmt.Fprintf(w, "         before: %s\n         after:  %s\n", c.Before, c.After)
			}
		}
		if e.API.Omitted > 0 {
			fmt.Fprintf(w, "  and %d more\n", e.API.Omitted)
		}
		fmt.Fprintf(w, "  whole API: %d removed, %d changed, %d added\n", e.API.Removed, e.API.Changed, e.API.Added)
	}
	if e.API.Partial {
		fmt.Fprintln(w, "  some re-exports could not be followed; the list may be incomplete")
	}
}

func printChangelog(w io.Writer, e *explain.Evidence) {
	fmt.Fprintln(w, "\nChangelog")
	if len(e.Excerpts) == 0 {
		fmt.Fprintln(w, "  nothing found")
	}
	for _, x := range e.Excerpts {
		fmt.Fprintf(w, "  %-4s %s  %s\n", x.ID, x.Version, x.Location)
		for i, l := range strings.Split(x.Text, "\n") {
			if i == 6 {
				fmt.Fprintln(w, "       …")
				break
			}
			fmt.Fprintf(w, "       %s\n", l)
		}
	}
	if e.OmittedVersions > 0 {
		fmt.Fprintf(w, "  %d patch releases left out\n", e.OmittedVersions)
	}
	for _, n := range e.Notes {
		fmt.Fprintf(w, "  note: %s\n", n)
	}
}

func printMembers(w io.Writer, label string, ms []string) {
	for _, m := range ms {
		fmt.Fprintf(w, "         %s: %s\n", label, m)
	}
}

func printReport(w io.Writer, r *explain.Report, chars int) {
	src := fmt.Sprintf("%s %s, %d characters sent", r.Provider, r.Model, chars)
	if r.Cached {
		src = fmt.Sprintf("%s %s, from the cache", r.Provider, r.Model)
	}
	fmt.Fprintf(w, "\nAI summary (%s)\n  %s\n", src, r.Summary)
	for _, it := range r.Items {
		cite := strings.Join(it.Citations, ", ")
		if it.Guess {
			cite = "guess: no evidence cited"
		}
		fmt.Fprintf(w, "  - [%s] %s (%s)\n", it.Severity, it.Claim, cite)
	}
}

// vulnsOf looks up the known vulnerabilities of the version being
// upgraded. A failure only leaves them out, with a note on stderr.
func vulnsOf(ctx context.Context, src vuln.Source, eco, root string, req explain.Request, compare func(a, b string) int, stderr io.Writer) []vuln.Advisory {
	if src == nil {
		return nil
	}
	rep, err := src.Check(ctx, vuln.Request{Root: root, Ecosystem: eco, Packages: []vuln.Package{{Name: req.Package, Version: req.From}}, Compare: compare})
	if err != nil {
		fmt.Fprintf(stderr, "deplens: vulnerabilities not checked: %v\n", err)
		return nil
	}
	if rep.Status != vuln.StatusOK {
		fmt.Fprintf(stderr, "deplens: vulnerability check incomplete: %s\n", rep.Error)
	}
	var out []vuln.Advisory
	for _, f := range rep.Findings {
		out = append(out, f.Advisories...)
	}
	return out
}
