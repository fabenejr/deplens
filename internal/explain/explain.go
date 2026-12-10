// Package explain gathers the evidence about a version change of one
// package (changelog excerpts and the API diff of its published
// declarations), builds the exact text an AI provider would receive, and
// turns the provider's answer into a report whose every claim cites that
// evidence or is marked as a guess (ADR-0006, ADR-0017).
package explain

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/apidiff"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/changelog"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/vuln"
)

// Registry reads the published packages of one ecosystem.
type Registry interface {
	// ValidName reports whether name is a package name safe to request.
	ValidName(name string) bool
	// Lookup describes name at version. Errors wrap model.ErrInvalidPackage
	// or model.ErrNotPublished when that is what happened.
	Lookup(ctx context.Context, name, version string) (*model.Release, error)
}

// Sources are where evidence comes from.
type Sources struct {
	Registry  Registry
	Changelog *changelog.Fetcher
	Cache     *cache.Dir
	// API reads the public API from a published package's files; nil when
	// the ecosystem has no way to compare two versions.
	API func(name string, files map[string]string) *apidiff.API
	// Words name the ecosystem's things in the text sent to the provider.
	Words Words
	// Versions is the ecosystem's version scheme.
	Versions model.Versions
}

// Words are how the provider's input names an ecosystem's things.
type Words struct {
	Dependency   string // "npm dependency"
	Declarations string // "TypeScript declarations"
}

// Request names a change: one package from one installed version to another.
type Request struct {
	Package string
	// From is the installed version; empty when the package is new.
	From string
	// To is an exact version or a dist-tag such as "latest".
	To string
	// Used are the export names the repository's code imports from the
	// package; nil when the code was not scanned.
	Used []string
	// Vulns are the known vulnerabilities of From (ADR-0027); Gather says
	// for each whether the target version fixes it.
	Vulns []vuln.Advisory
}

// Advisory is a known vulnerability of the installed version, as evidence.
type Advisory struct {
	// Ref is the id a report cites: V1, V2... Set by Gather.
	Ref      string   `json:"ref"`
	ID       string   `json:"id"`
	Aliases  []string `json:"aliases,omitempty"`
	Severity string   `json:"severity"`
	Summary  string   `json:"summary"`
	// Details is the advisory text, already shortened.
	Details string `json:"details,omitempty"`
	// Fixed is the first version that fixes it; empty when none is known.
	Fixed string `json:"fixed,omitempty"`
	// FixedByUpgrade says the target version is free of it; meaningful
	// only when Known.
	FixedByUpgrade bool `json:"fixedByUpgrade"`
	Known          bool `json:"known"`
}

// AdvisoryOf turns a vulnerability of the installed version into evidence,
// saying whether to fixes it: from its affected ranges when the source gave
// them, else from its first fixed version.
func AdvisoryOf(a vuln.Advisory, to string, compare func(a, b string) int) Advisory {
	x := Advisory{ID: a.ID, Aliases: a.Aliases, Severity: string(a.Severity), Summary: a.Summary, Details: a.Details, Fixed: a.Fixed}
	if affected, known := a.Affects(to, compare); known {
		x.FixedByUpgrade, x.Known = !affected, true
	} else if a.Fixed != "" {
		x.FixedByUpgrade, x.Known = compare(to, a.Fixed) >= 0, true
	}
	return x
}

// Evidence is everything deplens knows about a change without AI.
type Evidence struct {
	Package string `json:"package"`
	From    string `json:"from,omitempty"`
	To      string `json:"to"`
	// Scanned is false when the code was not scanned, so every API change
	// counts.
	Scanned  bool                `json:"scanned"`
	Used     []string            `json:"used,omitempty"`
	Excerpts []changelog.Excerpt `json:"excerpts"`
	// OmittedVersions counts changelog entries left out to stay small.
	OmittedVersions int `json:"omittedVersions,omitempty"`
	// MissingMajors are major releases in the range with no changelog entry.
	MissingMajors []string     `json:"missingMajors,omitempty"`
	API           apidiff.Diff `json:"api"`
	Notes         []string     `json:"notes,omitempty"`
	// Advisories are the known vulnerabilities of From.
	Advisories []Advisory `json:"advisories,omitempty"`

	words Words
}

// ErrSameVersion is returned when there is nothing to explain.
var ErrSameVersion = errors.New("from and to are the same version")

// Gather fetches the evidence for req. Only a failure to read the target
// version is an error; anything else becomes a note.
func Gather(ctx context.Context, src Sources, req Request) (*Evidence, error) {
	if !src.Registry.ValidName(req.Package) {
		return nil, fmt.Errorf("%w: %q", model.ErrInvalidPackage, req.Package)
	}
	if req.To == "" {
		req.To = "latest"
	}
	toR, err := src.Registry.Lookup(ctx, req.Package, req.To)
	if err != nil {
		return nil, err
	}
	e := &Evidence{Package: req.Package, From: req.From, To: toR.Version, Scanned: req.Used != nil, Excerpts: []changelog.Excerpt{}, words: src.Words}
	if req.Used != nil {
		e.Used = append([]string{}, req.Used...)
		sort.Strings(e.Used)
	}
	if e.From == e.To {
		return nil, ErrSameVersion
	}
	toP, err := toR.Download(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		e.Notes = append(e.Notes, "could not read the published files of "+req.Package+"@"+e.To+": "+err.Error())
	}

	var fromP *model.Published
	if e.From != "" && src.API != nil {
		fromR, err := src.Registry.Lookup(ctx, req.Package, e.From)
		if err == nil {
			fromP, err = fromR.Download(ctx)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			e.Notes = append(e.Notes, "could not read "+req.Package+"@"+e.From+": "+err.Error())
		}
	}

	switch {
	case src.API == nil:
		e.API = apidiff.Diff{Unsupported: "deplens cannot compare the API of two versions in this ecosystem", Changes: []apidiff.Change{}}
	case e.From == "":
		e.API = apidiff.Diff{Unsupported: "the package is new to the repository: there is no earlier version to compare", Changes: []apidiff.Change{}}
	case fromP == nil || toP == nil:
		e.API = apidiff.Diff{Unsupported: "the declarations of both versions are needed", Changes: []apidiff.Change{}}
	default:
		e.API = apidiff.Compare(src.API(req.Package, fromP.Files), src.API(req.Package, toP.Files), req.Used)
		if fromP.Truncated || toP.Truncated {
			e.API.Partial = true
		}
	}
	for i := range e.API.Changes {
		e.API.Changes[i].ID = fmt.Sprintf("D%d", i+1)
	}

	if e.From == "" {
		e.Notes = append(e.Notes, "the changelog is read only for upgrades, from an installed version")
	} else {
		res, err := src.Changelog.Collect(ctx, toP, e.From, e.To, toR.Repository)
		if err != nil {
			return nil, err
		}
		e.Excerpts, e.OmittedVersions = res.Excerpts, res.Omitted
		e.Notes = append(e.Notes, res.Notes...)
		if len(res.MissingMajors) > 0 {
			e.MissingMajors = res.MissingMajors
			e.Notes = append(e.Notes, "no release notes were found for "+strings.Join(res.MissingMajors, ", ")+
				": check the package's migration guide, because a major release is where breaking changes are")
		}
	}
	for i := range e.Excerpts {
		e.Excerpts[i].ID = fmt.Sprintf("E%d", i+1)
	}
	compare := strings.Compare
	if src.Versions != nil {
		compare = src.Versions.Compare
	}
	for i, v := range req.Vulns {
		a := AdvisoryOf(v, e.To, compare)
		a.Ref = fmt.Sprintf("V%d", i+1)
		e.Advisories = append(e.Advisories, a)
	}
	return e, nil
}

// ids are the handles a report may cite.
func (e *Evidence) ids() map[string]bool {
	out := map[string]bool{}
	for _, x := range e.Excerpts {
		out[x.ID] = true
	}
	for _, c := range e.API.Changes {
		out[c.ID] = true
	}
	for _, a := range e.Advisories {
		out[a.Ref] = true
	}
	return out
}
