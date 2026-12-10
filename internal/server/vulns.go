package server

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/fabenejr/deplens/internal/graph"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/vuln"
)

// VulnConfig turns on the "Vulnerable packages" group (ADR-0027).
type VulnConfig struct {
	// Source checks the installed packages; nil means off.
	Source vuln.Source
	// Timeout bounds one check; zero means vulnCheckTimeout.
	Timeout time.Duration
}

const (
	vulnCheckTimeout = 5 * time.Minute
	// vulnWait is how long GET /api/vulnerabilities waits for a check that
	// is running before it answers "checking"; under the write timeout.
	vulnWait = 20 * time.Second
)

// vulnRun is the check of one graph. It starts on first use and runs once.
type vulnRun struct {
	once sync.Once
	done chan struct{}
	// report is set before done is closed.
	report VulnerabilityReport
	// findings index the report's advisories by name@version, for explain.
	findings map[string][]vuln.Advisory
}

func newVulnRun() *vulnRun { return &vulnRun{done: make(chan struct{})} }

// EnableVulnerabilities checks the installed packages with cfg.Source. Call
// it after New and before serving; the first check starts right away, in the
// background.
func (s *Server) EnableVulnerabilities(cfg VulnConfig) {
	if cfg.Source == nil {
		return
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = vulnCheckTimeout
	}
	s.vulnCfg = &cfg
	s.vulnStart(s.cur())
}

// vulnStart starts the check of st's graph if it has not started.
func (s *Server) vulnStart(st *state) *vulnRun {
	cfg := s.vulnCfg
	run := st.vuln
	if cfg == nil || run == nil {
		return nil
	}
	run.once.Do(func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
			defer cancel()
			run.report, run.findings = s.checkVulns(ctx, cfg.Source, st)
			close(run.done)
		}()
	})
	return run
}

// checkVulns runs the source on every published installed version.
func (s *Server) checkVulns(ctx context.Context, src vuln.Source, st *state) (VulnerabilityReport, map[string][]vuln.Advisory) {
	g := st.graph
	out := VulnerabilityReport{Source: src.Name(), Items: []VulnerableItem{}}
	eco := s.eco.Info().ID
	if !vuln.Supports(eco) {
		out.Status, out.Error = "error", "vulnerabilities are not looked up for "+s.eco.Info().Name+" projects"
		return out, nil
	}
	var pkgs []vuln.Package
	byRelease := map[vuln.Package][]string{} // release -> installed version strings
	for _, p := range st.idx.installed {
		rel := g.Release(p.Version)
		if rel == "" {
			continue // a local link or workspace: nothing published to check
		}
		k := vuln.Package{Name: p.Name, Version: rel}
		if byRelease[k] == nil {
			pkgs = append(pkgs, k)
		}
		byRelease[k] = append(byRelease[k], p.Version)
	}
	rep, err := src.Check(ctx, vuln.Request{Root: s.root, Ecosystem: eco, Packages: pkgs, Compare: g.CompareVersions})
	if err != nil {
		out.Status, out.Error = "error", err.Error()
		out.Unchecked = len(pkgs)
		return out, nil
	}
	out.Status, out.Error, out.Checked, out.Unchecked = string(rep.Status), rep.Error, rep.Checked, rep.Unchecked
	findings := map[string][]vuln.Advisory{}
	workspaces := g.Workspaces()
	planOK := s.capabilities(g.Manager).Plan && slices.Contains(s.eco.Capabilities(g.Manager).Operations, "update")
	for _, f := range rep.Findings {
		findings[f.Package.Name+"@"+f.Package.Version] = f.Advisories
		item := VulnerableItem{Name: f.Package.Name, Version: f.Package.Version, Severity: string(vuln.Unknown), Advisories: []VulnAdvisory{}, Workspaces: []string{}, Via: []string{}}
		fixedAll := true
		for _, a := range f.Advisories {
			item.Severity = string(vuln.Worst(vuln.Severity(item.Severity), a.Severity))
			item.Advisories = append(item.Advisories, VulnAdvisory{
				ID: a.ID, Aliases: nonNil(a.Aliases), Severity: string(a.Severity), Summary: a.Summary, Details: a.Details, Fixed: a.Fixed, URL: a.URL,
			})
			switch {
			case a.Fixed == "":
				fixedAll = false
			case item.Fixed == "" || g.CompareVersions(a.Fixed, item.Fixed) > 0:
				item.Fixed = a.Fixed
			}
		}
		item.FixesAll = fixedAll && item.Fixed != ""
		// Workspaces and direct use, over every installed string of this release.
		wsSet, via := map[string]bool{}, map[string]bool{}
		for _, ip := range st.idx.installed {
			if ip.Name != f.Package.Name || !slices.Contains(byRelease[f.Package], ip.Version) {
				continue
			}
			item.Direct = item.Direct || ip.Direct
			for _, i := range ip.Workspaces {
				if i < len(workspaces) {
					wsSet[workspaces[i].Label()] = true
				}
			}
		}
		if !item.Direct {
			for _, d := range directVia(g, f.Package.Name, byRelease[f.Package]) {
				via[d] = true
			}
		}
		item.Workspaces = sortedKeys(wsSet)
		item.Via = sortedKeys(via)
		if planOK && item.Direct && item.Fixed != "" {
			item.Fix = &PlanRequest{Kind: "update", Package: item.Name, Spec: fixSpec(eco, item.Fixed)}
		}
		out.Items = append(out.Items, item)
	}
	// Worst first, then by name.
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := vuln.Severity(out.Items[i].Severity).Rank(), vuln.Severity(out.Items[j].Severity).Rank()
		if a != b {
			return a > b
		}
		return out.Items[i].Name < out.Items[j].Name
	})
	return out, findings
}

// directVia names the direct dependencies of workspaces whose chains lead
// to name at one of versions.
func directVia(g *model.Graph, name string, versions []string) []string {
	set := map[string]bool{}
	for _, v := range versions {
		for _, p := range graph.Why(g, name, graph.WhyOptions{MaxPaths: maxChains, Version: v}).Paths {
			if len(p.Hops) > 1 {
				if n := g.Node(p.Hops[0].To); n != nil {
					set[n.Name] = true
				}
			}
		}
	}
	return sortedKeys(set)
}

// fixSpec is the range that asks for at least version, in the manifest's
// own syntax.
func fixSpec(eco, version string) string {
	switch eco {
	case "python":
		return ">=" + version
	case "rust":
		return version // Cargo reads a bare version as ^version
	}
	return "^" + version
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// vulnReport is the report of the current graph, waiting up to wait for a
// check that runs. ok is false when the check is still running.
func (s *Server) vulnReport(ctx context.Context, wait time.Duration) (VulnerabilityReport, bool) {
	if s.vulnCfg == nil {
		return VulnerabilityReport{Source: "off", Status: "off", Items: []VulnerableItem{}}, true
	}
	run := s.vulnStart(s.cur())
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-run.done:
		case <-t.C:
		case <-ctx.Done():
		}
	}
	select {
	case <-run.done:
		return run.report, true
	default:
		return VulnerabilityReport{Source: s.vulnCfg.Source.Name(), Status: "checking", Items: []VulnerableItem{}}, false
	}
}

// vulnerabilities serves GET /api/vulnerabilities. It waits a while for a
// running check; "wait=0" answers at once.
func (s *Server) vulnerabilities(w http.ResponseWriter, r *http.Request) {
	wait := vulnWait
	if r.URL.Query().Get("wait") == "0" {
		wait = 0
	}
	rep, _ := s.vulnReport(r.Context(), wait)
	writeJSON(w, rep)
}

// vulnsOf returns the advisories known to affect pkg at version, or nil
// while the check runs: explaining does not wait for it.
func (s *Server) vulnsOf(pkg, version string) []vuln.Advisory {
	if s.vulnCfg == nil {
		return nil
	}
	run := s.cur().vuln
	select {
	case <-run.done:
		return run.findings[pkg+"@"+version]
	default:
		return nil
	}
}

// vulnCount is the number of vulnerable packages, or -1 while unknown.
func (s *Server) vulnCount() (count int, status string) {
	rep, ok := s.vulnReport(context.Background(), 0)
	if !ok {
		return -1, rep.Status
	}
	if rep.Status == "off" || rep.Status == "error" || rep.Status == "offline" {
		return -1, rep.Status
	}
	return len(rep.Items), rep.Status
}

// Vulnerabilities checks the graph and waits for the report, for commands
// that do not serve.
func (s *Server) Vulnerabilities(ctx context.Context) VulnerabilityReport {
	wait := vulnCheckTimeout + time.Minute
	if s.vulnCfg != nil {
		wait = s.vulnCfg.Timeout + time.Minute
	}
	rep, _ := s.vulnReport(ctx, wait)
	return rep
}
