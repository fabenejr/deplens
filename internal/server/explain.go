package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/fabenejr/deplens/internal/explain"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
)

// ExplainConfig enables explaining the packages of a plan (ADR-0017). Who
// summarizes the evidence is set apart, with EnableAI or SetProvider.
type ExplainConfig struct {
	Sources explain.Sources
}

// explainWriteTime bounds an explain response: registry, GitHub and the
// model each have their own, shorter timeouts.
const explainWriteTime = 4 * time.Minute

type explained struct {
	evidence *explain.Evidence
	payload  explain.Payload
}

// explainTargets lists the packages of a plan whose installed version moves.
func explainTargets(p *planner.Plan, g *model.Graph) []ExplainTarget {
	out := []ExplainTarget{}
	for _, v := range p.Versions {
		from, to := lowest(g, v.Before), highest(g, v.After)
		if from == "" || to == "" || from == to {
			continue
		}
		out = append(out, ExplainTarget{Package: v.Name, From: from, To: to})
	}
	// The package the plan is about comes first.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Package == p.Op.Package && out[j].Package != p.Op.Package
	})
	return out
}

func lowest(g *model.Graph, vs []string) string {
	out := ""
	for _, v := range vs {
		if v = g.Release(v); v != "" && (out == "" || g.CompareVersions(v, out) < 0) {
			out = v
		}
	}
	return out
}

func highest(g *model.Graph, vs []string) string {
	out := ""
	for _, v := range vs {
		if v = g.Release(v); v != "" && (out == "" || g.CompareVersions(v, out) > 0) {
			out = v
		}
	}
	return out
}

// usedBy returns the symbols the scanned code imports from pkg; nil when
// the code was not scanned.
func usedBy(p *planner.Plan, pkg string) []string {
	if !p.CodeScanned {
		return nil
	}
	set := map[string]bool{}
	for _, c := range p.Code {
		if c.Package != pkg {
			continue
		}
		for _, s := range c.Symbols {
			set[s.Name] = true
		}
	}
	out := []string{}
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// explainEntry finds the plan and the requested target, or answers.
func (s *Server) explainEntry(w http.ResponseWriter, r *http.Request, pkg string) (*planEntry, ExplainTarget, bool) {
	if s.plans == nil || s.plans.cfg.Explain == nil {
		writeError(w, http.StatusServiceUnavailable, "explaining changes is turned off")
		return nil, ExplainTarget{}, false
	}
	e := s.plans.get(r.PathValue("id"))
	if e == nil {
		writeError(w, http.StatusNotFound, "unknown plan; plans last until deplens stops")
		return nil, ExplainTarget{}, false
	}
	for _, t := range e.view.Explainable {
		if t.Package == pkg {
			return e, t, true
		}
	}
	writeError(w, http.StatusBadRequest, "this plan does not change the installed version of that package")
	return nil, ExplainTarget{}, false
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// explainPlan gathers the evidence for one package of a plan and returns it
// with the exact payload an AI provider would receive. Nothing is sent to a
// provider here.
func (s *Server) explainPlan(w http.ResponseWriter, r *http.Request) {
	var req ExplainRequest
	if !decodeBody(w, r, &req) {
		return
	}
	e, t, ok := s.explainEntry(w, r, req.Package)
	if !ok {
		return
	}
	select {
	case s.plans.explainBusy <- struct{}{}:
		defer func() { <-s.plans.explainBusy }()
	default:
		writeError(w, http.StatusConflict, "another explanation is being gathered; try again when it finishes")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(explainWriteTime))

	cfg := s.plans.cfg.Explain
	xreq := explain.Request{Package: t.Package, From: t.From, To: t.To, Used: usedBy(e.plan, t.Package)}
	xreq.Vulns = s.vulnsOf(t.Package, t.From)
	ev, err := explain.Gather(r.Context(), cfg.Sources, xreq)
	if err != nil {
		writeExplainError(w, err)
		return
	}
	x := &explained{evidence: ev, payload: explain.BuildPayload(ev)}
	s.plans.mu.Lock()
	if e.explained == nil {
		e.explained = map[string]*explained{}
	}
	e.explained[t.Package] = x
	s.plans.mu.Unlock()

	out := Explanation{Evidence: evidenceView(ev), Payload: AIPayload(x.payload)}
	if p := s.currentProvider(); p != nil {
		out.Provider = &AIProvider{Name: p.Name(), Model: p.Model()}
		if rep := explain.Cached(p, ev, cfg.Sources.Cache); rep != nil {
			v := reportView(rep)
			out.Report = &v
		}
	}
	writeJSON(w, out)
}

// explainAI sends the payload the user was shown to the AI provider. The
// request names that payload by hash, so nothing else can be sent.
func (s *Server) explainAI(w http.ResponseWriter, r *http.Request) {
	var req ExplainAIRequest
	if !decodeBody(w, r, &req) {
		return
	}
	e, t, ok := s.explainEntry(w, r, req.Package)
	if !ok {
		return
	}
	cfg := s.plans.cfg.Explain
	provider := s.currentProvider()
	if provider == nil {
		writeError(w, http.StatusServiceUnavailable, "no AI provider is configured: set one up in the AI settings")
		return
	}
	// The user agreed to send to the provider they were shown, not to
	// whichever one is selected by now.
	if req.Provider != provider.Name() || req.Model != provider.Model() {
		writeError(w, http.StatusConflict, "the AI provider changed since the evidence was shown; look it up again")
		return
	}
	s.plans.mu.Lock()
	x := e.explained[t.Package]
	s.plans.mu.Unlock()
	if x == nil || x.payload.Hash != req.PayloadHash {
		writeError(w, http.StatusConflict, "the evidence changed since it was shown; look it up again")
		return
	}
	select {
	case s.plans.explainBusy <- struct{}{}:
		defer func() { <-s.plans.explainBusy }()
	default:
		writeError(w, http.StatusConflict, "another explanation is running; try again when it finishes")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(explainWriteTime))
	rep, err := explain.Run(r.Context(), provider, x.evidence, cfg.Sources.Cache)
	if err != nil {
		writeExplainError(w, err)
		return
	}
	writeJSON(w, reportView(rep))
}

func writeExplainError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway // the registry, GitHub or the model failed
	switch {
	case errors.Is(err, model.ErrInvalidPackage), errors.Is(err, explain.ErrSameVersion):
		status = http.StatusBadRequest
	case errors.Is(err, model.ErrNotPublished):
		status = http.StatusNotFound
	case errors.Is(err, context.Canceled):
		status = 499 // client closed the request
	}
	writeError(w, status, err.Error())
}

func evidenceView(e *explain.Evidence) Evidence {
	v := Evidence{
		Package: e.Package, From: e.From, To: e.To, Scanned: e.Scanned, Used: nonNil(e.Used),
		Excerpts: []Excerpt{}, OmittedVersions: e.OmittedVersions, Notes: nonNil(e.Notes),
		API: APIDiff{
			Unsupported: e.API.Unsupported, Partial: e.API.Partial, AllSymbols: e.API.AllSymbols, Changes: []APIChange{},
			Removed: e.API.Removed, Changed: e.API.Changed, Added: e.API.Added, Omitted: e.API.Omitted,
		},
	}
	v.Advisories = []EvidenceAdvisory{}
	for _, a := range e.Advisories {
		v.Advisories = append(v.Advisories, EvidenceAdvisory{
			Ref: a.Ref, ID: a.ID, Aliases: nonNil(a.Aliases), Severity: a.Severity, Summary: a.Summary, Fixed: a.Fixed,
			FixedByUpgrade: a.FixedByUpgrade, Known: a.Known,
		})
	}
	for _, x := range e.Excerpts {
		v.Excerpts = append(v.Excerpts, Excerpt{ID: x.ID, Version: x.Version, Source: x.Source, Location: x.Location, Text: x.Text, Truncated: x.Truncated})
	}
	for _, c := range e.API.Changes {
		v.API.Changes = append(v.API.Changes, APIChange{
			ID: c.ID, Symbol: c.Symbol, Kind: c.Kind, Change: c.Change, Before: c.Before, After: c.After, Via: c.Via,
			RemovedMembers: nonNil(c.RemovedMembers), AddedMembers: nonNil(c.AddedMembers), ChangedMembers: nonNil(c.ChangedMembers),
		})
	}
	return v
}

func reportView(r *explain.Report) AIReport {
	v := AIReport{Summary: r.Summary, Items: []AIItem{}, Provider: r.Provider, Model: r.Model, Cached: r.Cached}
	for _, it := range r.Items {
		v.Items = append(v.Items, AIItem{Claim: it.Claim, Severity: it.Severity, Symbols: nonNil(it.Symbols), Citations: nonNil(it.Citations), Guess: it.Guess})
	}
	return v
}
