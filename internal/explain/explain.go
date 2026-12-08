// Package explain gathers the evidence about a version change of one
// package (changelog excerpts and the API diff of its type declarations),
// builds the exact text an AI provider would receive, and turns the
// provider's answer into a report whose every claim cites that evidence or
// is marked as a guess (ADR-0006, ADR-0017).
package explain

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/fabenejr/deplens/internal/apidiff"
	"github.com/fabenejr/deplens/internal/cache"
	"github.com/fabenejr/deplens/internal/changelog"
	"github.com/fabenejr/deplens/internal/registry"
)

// Sources are where evidence comes from.
type Sources struct {
	Registry  *registry.Client
	Changelog *changelog.Fetcher
	Cache     *cache.Dir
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
}

// ErrSameVersion is returned when there is nothing to explain.
var ErrSameVersion = errors.New("from and to are the same version")

var exactRE = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z][0-9A-Za-z.-]*)?`)

// Exact returns the plain semver part of an installed version string
// ("1.2.3(react@18)" or "1.2.3_peer" give "1.2.3").
func Exact(v string) string { return exactRE.FindString(v) }

// Gather fetches the evidence for req. Only a failure to read the target
// version is an error; anything else becomes a note.
func Gather(ctx context.Context, src Sources, req Request) (*Evidence, error) {
	if !registry.ValidName(req.Package) {
		return nil, fmt.Errorf("%w: %q", registry.ErrInvalid, req.Package)
	}
	if req.To == "" {
		req.To = "latest"
	}
	toM, err := src.Registry.Manifest(ctx, req.Package, req.To)
	if err != nil {
		return nil, err
	}
	e := &Evidence{Package: req.Package, From: req.From, To: toM.Version, Scanned: req.Used != nil, Excerpts: []changelog.Excerpt{}}
	if req.Used != nil {
		e.Used = append([]string{}, req.Used...)
		sort.Strings(e.Used)
	}
	if e.From == e.To {
		return nil, ErrSameVersion
	}
	toP, err := src.Registry.Package(ctx, toM)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		e.Notes = append(e.Notes, "could not read the published files of "+req.Package+"@"+e.To+": "+err.Error())
	}

	var fromP *registry.Package
	if e.From != "" {
		fromM, err := src.Registry.Manifest(ctx, req.Package, e.From)
		if err == nil {
			fromP, err = src.Registry.Package(ctx, fromM)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			e.Notes = append(e.Notes, "could not read "+req.Package+"@"+e.From+": "+err.Error())
		}
	}

	switch {
	case e.From == "":
		e.API = apidiff.Diff{Unsupported: "the package is new to the repository: there is no earlier version to compare", Changes: []apidiff.Change{}}
	case fromP == nil || toP == nil:
		e.API = apidiff.Diff{Unsupported: "the declarations of both versions are needed", Changes: []apidiff.Change{}}
	default:
		e.API = apidiff.Compare(apidiff.Extract(req.Package, fromP.Files), apidiff.Extract(req.Package, toP.Files), req.Used)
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
		res, err := src.Changelog.Collect(ctx, toP, e.From, e.To, toM.Repository)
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
	return out
}
