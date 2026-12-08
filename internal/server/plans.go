package server

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/planner"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// PlanConfig enables the write side of the API (ADR-0016).
type PlanConfig struct {
	// Files are the scanned sources; nil when the code was not scanned.
	Files []scanner.FileResult
	// Load re-reads the lockfile after a plan is applied.
	Load func() (*model.Graph, error)
	// Runner and Latest default to the real package manager.
	Runner planner.Runner
	Latest func(ctx context.Context, manager, pkg string) (string, error)
	// Explain enables the changelog, API diff and AI summary of a plan's
	// packages; nil turns it off.
	Explain *ExplainConfig
}

const (
	maxPlans       = 20
	maxRequestBody = 64 << 10
	// planWriteTime is how long a plan or apply response may take to write.
	planWriteTime = planner.SimulateTimeout + time.Minute
)

type planEntry struct {
	plan *planner.Plan
	view Plan
	// explained holds, per package, the evidence and payload last shown;
	// guarded by planStore.mu.
	explained map[string]*explained
}

type planStore struct {
	cfg  PlanConfig
	busy chan struct{} // one resolution or apply at a time
	// explainBusy allows one explanation at a time, apart from planning.
	explainBusy chan struct{}
	mu          sync.Mutex
	byID        map[string]*planEntry
	order       []string
}

// EnablePlanning turns on POST /api/plans and apply.
func (s *Server) EnablePlanning(cfg PlanConfig) {
	s.plans = &planStore{cfg: cfg, busy: make(chan struct{}, 1), explainBusy: make(chan struct{}, 1), byID: map[string]*planEntry{}}
}

func (ps *planStore) put(e *planEntry) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.byID[e.view.ID] = e
	ps.order = append(ps.order, e.view.ID)
	if len(ps.order) > maxPlans {
		delete(ps.byID, ps.order[0])
		ps.order = ps.order[1:]
	}
}

func (ps *planStore) get(id string) *planEntry {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.byID[id]
}

// requireWrite guards state-changing endpoints. The bearer token already
// proves the caller read the URL fragment; on top of that the request must
// come from the UI's own origin and carry JSON, which a cross-site form or
// "simple" request cannot do (ADR-0014).
func requireWrite(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin, err := url.Parse(r.Header.Get("Origin"))
		if err != nil || origin.Scheme != "http" || origin.Host != r.Host || origin.Path != "" {
			writeError(w, http.StatusForbidden, "cross-origin request refused")
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			writeError(w, http.StatusForbidden, "cross-site request refused")
			return
		}
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "send application/json")
			return
		}
		next(w, r)
	}
}

// acquire takes the single planning slot or answers 409.
func (s *Server) acquire(w http.ResponseWriter) bool {
	if s.plans == nil {
		writeError(w, http.StatusServiceUnavailable, "planning is turned off")
		return false
	}
	select {
	case s.plans.busy <- struct{}{}:
		return true
	default:
		writeError(w, http.StatusConflict, "another change is being resolved; try again when it finishes")
		return false
	}
}

func (s *Server) release() { <-s.plans.busy }

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) {
	if !s.acquire(w) {
		return
	}
	defer s.release()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(planWriteTime))

	var req PlanRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	op := planner.Op{Kind: planner.OpKind(req.Kind), Package: req.Package, Spec: req.Spec, With: req.With, Workspaces: req.Workspaces}
	st := s.cur()
	backend := s.eco.Planner()
	if backend == nil {
		writeError(w, http.StatusServiceUnavailable, "planning changes is not supported for "+s.eco.Info().Name+" projects")
		return
	}
	p, err := planner.Build(r.Context(), s.root, st.graph, op, planner.Options{
		Backend: backend, Runner: s.plans.cfg.Runner, Files: s.plans.cfg.Files, Latest: s.plans.cfg.Latest,
	})
	if err != nil {
		writePlanError(w, err)
		return
	}
	e := &planEntry{plan: p, view: planView(p, st.graph)}
	s.plans.put(e)
	writeJSON(w, e.view)
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) {
	if s.plans == nil {
		writeError(w, http.StatusServiceUnavailable, "planning is turned off")
		return
	}
	e := s.plans.get(r.PathValue("id"))
	if e == nil {
		writeError(w, http.StatusNotFound, "unknown plan; plans last until deplens stops")
		return
	}
	s.plans.mu.Lock()
	view := e.view
	s.plans.mu.Unlock()
	writeJSON(w, view)
}

func (s *Server) applyPlan(w http.ResponseWriter, r *http.Request) {
	if !s.acquire(w) {
		return
	}
	defer s.release()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(planWriteTime))
	e := s.plans.get(r.PathValue("id"))
	if e == nil {
		writeError(w, http.StatusNotFound, "unknown plan; plans last until deplens stops")
		return
	}
	a, err := e.plan.Apply(r.Context())
	if err != nil {
		writePlanError(w, err)
		return
	}
	res := &ApplyResult{Branch: a.Branch, Base: a.Base, Commit: a.Commit, Files: a.Files, Next: a.Next}
	s.plans.mu.Lock()
	e.view.Applied = res
	s.plans.mu.Unlock()

	// The repository is now on the new branch: serve its graph.
	if s.plans.cfg.Load != nil {
		if g, err := s.plans.cfg.Load(); err == nil {
			var code *refs.Index
			if scan := s.eco.Code(); scan != nil && s.plans.cfg.Files != nil {
				code = scan.Index(g, s.root, s.plans.cfg.Files)
			}
			s.setState(g, code)
		}
	}
	writeJSON(w, res)
}

func writePlanError(w http.ResponseWriter, err error) {
	status := http.StatusUnprocessableEntity // the package manager could not resolve it
	switch {
	case errors.Is(err, planner.ErrInvalidOp), errors.Is(err, planner.ErrNotDeclared), errors.Is(err, planner.ErrNoChange):
		status = http.StatusBadRequest
	case errors.Is(err, planner.ErrDirty), errors.Is(err, planner.ErrStale), errors.Is(err, planner.ErrApplied),
		errors.Is(err, planner.ErrNotGit), errors.Is(err, planner.ErrNoHead):
		status = http.StatusConflict
	case errors.Is(err, planner.ErrManagerMissing):
		status = http.StatusServiceUnavailable
	case errors.Is(err, context.Canceled):
		status = 499 // client went away; nobody reads this
	}
	writeError(w, status, err.Error())
}

// planView maps a plan to its API shape; g is the graph it was made from.
func planView(p *planner.Plan, g *model.Graph) Plan {
	v := Plan{
		ID: p.ID, Title: p.Title, Manager: p.Manager, CodeScanned: p.CodeScanned,
		Request: PlanRequest{Kind: string(p.Op.Kind), Package: p.Op.Package, Spec: p.Op.Spec, With: p.Op.With, Workspaces: p.Op.Workspaces},
		Files:   []PlanFile{}, Versions: []VersionChange{}, Direct: []DirectChange{},
		Introduced: []PlanProblem{}, Fixed: []PlanProblem{}, Code: []CodeImpact{},
		Explainable: explainTargets(p, g),
	}
	for _, f := range p.Files {
		pf := PlanFile{Path: f.Path, Lockfile: f.Lockfile, Added: f.Added, Removed: f.Removed, Diff: []DiffLine{}}
		for _, l := range f.Diff {
			pf.Diff = append(pf.Diff, DiffLine(l))
		}
		v.Files = append(v.Files, pf)
	}
	for _, c := range p.Versions {
		v.Versions = append(v.Versions, VersionChange{Name: c.Name, Before: nonNil(c.Before), After: nonNil(c.After)})
	}
	for _, d := range p.Direct {
		v.Direct = append(v.Direct, DirectChange(d))
	}
	for _, pr := range p.Introduced {
		v.Introduced = append(v.Introduced, PlanProblem(pr))
	}
	for _, pr := range p.Fixed {
		v.Fixed = append(v.Fixed, PlanProblem(pr))
	}
	for _, c := range p.Code {
		ci := CodeImpact{Package: c.Package, Workspace: c.Workspace, Files: c.Files, Truncated: c.Truncated, Breaks: c.Breaks,
			Symbols: []SymbolUse{}, References: []CodeRef{}}
		for _, sym := range c.Symbols {
			ci.Symbols = append(ci.Symbols, SymbolUse{Name: sym.Name, Files: sym.Files, TypeOnly: sym.TypeOnly})
		}
		for _, r := range c.Refs {
			ci.References = append(ci.References, codeRef(g, r))
		}
		v.Code = append(v.Code, ci)
	}
	return v
}
