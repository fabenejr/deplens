package vuln

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/fabenejr/deplens/internal/childenv"
)

// snykWaitDelay is how long output is still read after the CLI is stopped:
// on Windows, stopping the .cmd shim leaves node holding the pipe.
const snykWaitDelay = 10 * time.Second

// snykTimeout bounds one `snyk test`, which resolves the whole project.
const snykTimeout = 5 * time.Minute

// maxSnykOutput bounds what is read from the Snyk CLI.
const maxSnykOutput = 64 << 20

// Runner runs a program in dir and returns its standard output and exit
// code. err is set only when the program could not run at all.
type Runner func(ctx context.Context, dir, name string, args ...string) (stdout []byte, exit int, err error)

// Snyk runs the user's Snyk CLI, signed in to their own account. Snyk
// resolves the dependency tree from the manifests and lockfiles and sends it
// to Snyk; it does not upload source code for `snyk test`.
type Snyk struct {
	// Path is the snyk executable; empty looks it up on PATH.
	Path string
	Run  Runner
}

// NewSnyk returns the Snyk source using the CLI found on PATH.
func NewSnyk() *Snyk { return &Snyk{Run: execRunner} }

// Name implements Source.
func (*Snyk) Name() string { return "snyk" }

func (s *Snyk) path() (string, error) {
	if s.Path != "" {
		return s.Path, nil
	}
	p, err := exec.LookPath("snyk")
	if err != nil {
		return "", errors.New("the Snyk CLI is not on PATH: install it and run `snyk auth`, or use OSV.dev")
	}
	return p, nil
}

// Available reports whether the Snyk CLI is installed and signed in, without
// testing anything.
func (s *Snyk) Available(ctx context.Context) bool {
	p, err := s.path()
	if err != nil {
		return false
	}
	if os.Getenv("SNYK_TOKEN") != "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, code, err := s.Run(ctx, "", p, "whoami", "--experimental")
	return err == nil && code == 0
}

// snykResult is the part of `snyk test --json` deplens reads.
type snykResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	// What was tested.
	PackageManager    string `json:"packageManager"`
	TargetFile        string `json:"targetFile"`
	DisplayTargetFile string `json:"displayTargetFile"`
	Vulnerabilities   []struct {
		ID          string   `json:"id"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Severity    string   `json:"severity"`
		PackageName string   `json:"packageName"`
		Version     string   `json:"version"`
		FixedIn     []string `json:"fixedIn"`
		Identifiers struct {
			CVE  []string `json:"CVE"`
			GHSA []string `json:"GHSA"`
		} `json:"identifiers"`
	} `json:"vulnerabilities"`
}

// snykSupports reports whether the Snyk CLI reads ecosystem's projects.
func snykSupports(ecosystem string) bool { return ecosystem == "node" || ecosystem == "python" }

// snykManagers maps the package manager of a Snyk result to an ecosystem.
var snykManagers = map[string]string{
	"npm": "node", "yarn": "node", "yarn-workspace": "node", "pnpm": "node",
	"pip": "python", "pipenv": "python", "poetry": "python", "uv": "python",
}

// testedRootLockfile reports whether r tested the lockfile deplens reads,
// which covers every package of the repository.
func testedRootLockfile(r snykResult) bool {
	file := r.DisplayTargetFile
	if file == "" {
		file = r.TargetFile
	}
	switch snykManagers[r.PackageManager] {
	case "node":
		return file == "package-lock.json" || file == "pnpm-lock.yaml" || file == "yarn.lock"
	case "python":
		return file == "uv.lock"
	}
	return false
}

// Check implements Source: it runs `snyk test --json --all-projects --dev`
// in the repository and keeps the findings for the packages asked about.
func (s *Snyk) Check(ctx context.Context, req Request) (*Report, error) {
	if !snykSupports(req.Ecosystem) {
		return nil, errors.New("Snyk: the Snyk CLI does not read this kind of project; use -vuln-source osv")
	}
	p, err := s.path()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, snykTimeout)
	defer cancel()
	out, code, err := s.Run(ctx, req.Root, p, "test", "--json", "--all-projects", "--dev")
	if err != nil {
		return nil, fmt.Errorf("could not run the Snyk CLI: %w", err)
	}
	results, perr := parseSnyk(out)
	// 0: no issues, 1: issues found; anything else is a failure.
	if code > 1 || perr != nil {
		msg := ""
		for _, r := range results {
			if r.Error != "" {
				msg = r.Error
				break
			}
		}
		if msg == "" {
			msg = fmt.Sprintf("snyk test exited with status %d; run it in the project folder to see why", code)
		}
		return nil, errors.New("Snyk: " + shorten(msg, 300))
	}
	var tested []snykResult
	root, failed := false, false
	for _, r := range results {
		failed = failed || r.Error != ""
		if r.Error == "" && snykManagers[r.PackageManager] == req.Ecosystem {
			tested = append(tested, r)
			root = root || testedRootLockfile(r)
		}
	}
	if len(tested) == 0 {
		return nil, errors.New("Snyk: it did not test any project of this kind here; use -vuln-source osv")
	}
	rep := snykReport(tested, req)
	if !root || failed {
		// Snyk does not list what it tested: only what it reported is known.
		rep.Status = StatusPartial
		rep.Unchecked, rep.Checked = rep.Checked-len(rep.Findings), len(rep.Findings)
		rep.Error = "Snyk did not test the whole project, so the packages it did not report are not confirmed clean; use -vuln-source osv"
	}
	return rep, nil
}

// parseSnyk reads one result or, with --all-projects, a list of them.
func parseSnyk(out []byte) ([]snykResult, error) {
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil, errors.New("no output")
	}
	if out[0] == '[' {
		var list []snykResult
		err := json.Unmarshal(out, &list)
		return list, err
	}
	var one snykResult
	if err := json.Unmarshal(out, &one); err != nil {
		return nil, err
	}
	return []snykResult{one}, nil
}

// snykReport maps Snyk's issues, one per dependency path, to one finding per
// package and one advisory per issue.
func snykReport(results []snykResult, req Request) *Report {
	pkgs := dedupe(req.Packages)
	installed := map[Package]bool{}
	for _, p := range pkgs {
		installed[p] = true
	}
	byPkg := map[Package]map[string]Advisory{}
	for _, r := range results {
		for _, v := range r.Vulnerabilities {
			p := Package{Name: v.PackageName, Version: v.Version}
			if !installed[p] {
				// Snyk may name a package differently; keep it if the name
				// matches one installed version.
				if q, ok := matchInstalled(pkgs, req.Ecosystem, p); ok {
					p = q
				} else {
					continue
				}
			}
			if byPkg[p] == nil {
				byPkg[p] = map[string]Advisory{}
			}
			if _, dup := byPkg[p][v.ID]; dup {
				continue
			}
			var ranges []Range
			for _, f := range v.FixedIn {
				ranges = append(ranges, Range{Fixed: f})
			}
			byPkg[p][v.ID] = Advisory{
				ID:       v.ID,
				Aliases:  aliasIDs(v.ID, append(append([]string{}, v.Identifiers.CVE...), v.Identifiers.GHSA...)),
				Severity: severityWord(v.Severity),
				Summary:  shorten(v.Title, 300),
				Details:  shorten(v.Description, maxDetails),
				Fixed:    FixedAbove(ranges, p.Version, req.Compare),
				FixedIn:  v.FixedIn,
				URL:      "https://security.snyk.io/vuln/" + url.PathEscape(v.ID),
			}
		}
	}
	rep := &Report{Source: "snyk", Status: StatusOK, Findings: []Finding{}, Checked: len(pkgs)}
	for p, advs := range byPkg {
		f := Finding{Package: p}
		for _, a := range advs {
			f.Advisories = append(f.Advisories, a)
		}
		rep.Findings = append(rep.Findings, f)
	}
	sortFindings(rep.Findings, req.Compare)
	return rep
}

func matchInstalled(pkgs []Package, ecosystem string, p Package) (Package, bool) {
	eco := osvEcosystems[ecosystem]
	for _, q := range pkgs {
		if q.Version == p.Version && sameName(eco, q.Name, p.Name) {
			return q, true
		}
	}
	return Package{}, false
}

// execRunner runs a real program. Its environment is the user's, so the
// Snyk CLI finds its own sign-in; deplens never reads or logs the token.
func execRunner(ctx context.Context, dir, name string, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = childenv.Environ(childenv.NoCurrentDirSearch)
	cmd.WaitDelay = snykWaitDelay
	var out limitedBuffer
	out.max = maxSnykOutput
	cmd.Stdout = &out
	// Snyk's progress and errors on stderr are dropped: they may name the
	// organization, and the JSON on stdout carries the error message.
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, -1, ctx.Err()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the CLI succeeded; something it started kept the pipe open
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, err
	}
	if out.over {
		return nil, -1, errors.New("the Snyk CLI printed too much")
	}
	return out.Bytes(), 0, nil
}

type limitedBuffer struct {
	bytes.Buffer
	max  int
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		b.over = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

// ParseSource checks the value of -vuln-source.
func ParseSource(s string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case "osv", "snyk", "off", "auto":
		return v, nil
	case "":
		return "osv", nil
	}
	return "", fmt.Errorf("-vuln-source must be osv, snyk, auto or off, not %q", s)
}
