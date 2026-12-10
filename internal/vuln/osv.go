package vuln

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/fabenejr/deplens/internal/cache"
)

// OSVBaseURL is the public OSV.dev API.
const OSVBaseURL = "https://api.osv.dev"

const (
	// osvBatch is the most queries OSV takes in one querybatch request.
	osvBatch = 1000
	// queryMaxAge is how long a package's list of advisories is trusted
	// before asking again. Advisory texts never expire: they are cached
	// under their modification time.
	queryMaxAge = 6 * time.Hour
	// osvWorkers fetch advisory details in parallel.
	osvWorkers   = 8
	maxBatchBody = 32 << 20
	maxVulnBody  = 4 << 20
	// maxPages bounds the pagination of one batch.
	maxPages = 10
)

// OSV looks packages up in OSV.dev. The zero value is not usable: use NewOSV.
type OSV struct {
	BaseURL string
	Client  *http.Client
	Cache   *cache.Dir
	// UserAgent names the client to OSV.dev.
	UserAgent string
}

// NewOSV returns the OSV.dev source with the given cache (nil caches
// nothing).
func NewOSV(c *cache.Dir, userAgent string) *OSV {
	return &OSV{BaseURL: OSVBaseURL, Client: &http.Client{Timeout: 45 * time.Second}, Cache: c, UserAgent: userAgent}
}

// Name implements Source.
func (*OSV) Name() string { return "osv" }

type osvPackage struct {
	Name      string `json:"name"`
	Ecosystem string `json:"ecosystem"`
}

type osvQuery struct {
	Package   osvPackage `json:"package"`
	Version   string     `json:"version"`
	PageToken string     `json:"page_token,omitempty"`
}

// osvRef is a vulnerability as querybatch lists it.
type osvRef struct {
	ID       string `json:"id"`
	Modified string `json:"modified"`
}

type osvBatchResponse struct {
	Results []struct {
		Vulns         []osvRef `json:"vulns"`
		NextPageToken string   `json:"next_page_token"`
	} `json:"results"`
}

// osvVuln is the part of an OSV record deplens reads.
type osvVuln struct {
	ID        string   `json:"id"`
	Modified  string   `json:"modified"`
	Withdrawn string   `json:"withdrawn"`
	Summary   string   `json:"summary"`
	Details   string   `json:"details"`
	Aliases   []string `json:"aliases"`
	Severity  []struct {
		Type  string `json:"type"`
		Score string `json:"score"`
	} `json:"severity"`
	Affected []struct {
		Package osvPackage `json:"package"`
		Ranges  []struct {
			Type   string `json:"type"`
			Events []struct {
				Introduced   string `json:"introduced"`
				Fixed        string `json:"fixed"`
				LastAffected string `json:"last_affected"`
			} `json:"events"`
		} `json:"ranges"`
		Versions          []string `json:"versions"`
		EcosystemSpecific struct {
			Severity string `json:"severity"`
		} `json:"ecosystem_specific"`
		DatabaseSpecific struct {
			Severity string `json:"severity"`
		} `json:"database_specific"`
	} `json:"affected"`
	DatabaseSpecific struct {
		Severity string `json:"severity"`
	} `json:"database_specific"`
}

// Check implements Source. A package whose advisories cannot be read, from
// OSV.dev or the cache, counts as unchecked; the check fails only when the
// request itself is wrong.
func (o *OSV) Check(ctx context.Context, req Request) (*Report, error) {
	eco := osvEcosystems[req.Ecosystem]
	if eco == "" {
		return nil, fmt.Errorf("OSV.dev has no data for the %s ecosystem here", req.Ecosystem)
	}
	pkgs := dedupe(req.Packages)
	rep := &Report{Source: o.Name(), Findings: []Finding{}}

	refs := make([][]osvRef, len(pkgs))
	known := make([]bool, len(pkgs))
	var missing []int
	for i, p := range pkgs {
		if o.Cache.Get("vuln-osv-query", queryKey(eco, p), queryMaxAge, &refs[i]) {
			known[i] = true
		} else {
			missing = append(missing, i)
		}
	}
	var netErr error
	for start := 0; start < len(missing) && netErr == nil; start += osvBatch {
		chunk := missing[start:min(start+osvBatch, len(missing))]
		got, err := o.batch(ctx, eco, pkgs, chunk)
		if err != nil {
			netErr = err
			break
		}
		for j, i := range chunk {
			refs[i], known[i] = got[j], true
			_ = o.Cache.Put("vuln-osv-query", queryKey(eco, pkgs[i]), got[j])
		}
	}
	var oldest time.Time
	if netErr != nil {
		// Offline: fall back to whatever was cached, however old, and say so.
		for _, i := range missing {
			if known[i] {
				continue
			}
			if stored, ok := o.Cache.GetStored("vuln-osv-query", queryKey(eco, pkgs[i]), 0, &refs[i]); ok {
				known[i] = true
				rep.Stale++
				if oldest.IsZero() || stored.Before(oldest) {
					oldest = stored
				}
			}
		}
	}

	ids := map[osvRef]bool{}
	for i := range pkgs {
		if !known[i] {
			rep.Unchecked++
			continue
		}
		rep.Checked++
		for _, r := range refs[i] {
			ids[r] = true
		}
	}
	details := o.details(ctx, ids)

	for i, p := range pkgs {
		if !known[i] || len(refs[i]) == 0 {
			continue
		}
		f := Finding{Package: p}
		for _, r := range refs[i] {
			v := details[r.ID]
			if v != nil && v.Withdrawn != "" {
				continue
			}
			f.Advisories = append(f.Advisories, advisoryFromOSV(r.ID, v, eco, p, req.Compare))
		}
		if len(f.Advisories) > 0 {
			rep.Findings = append(rep.Findings, f)
		}
	}
	sortFindings(rep.Findings, req.Compare)

	switch {
	case rep.Unchecked == 0 && rep.Stale == 0:
		rep.Status = StatusOK
	case rep.Checked == 0:
		rep.Status = StatusOffline
	default:
		rep.Status = StatusPartial
	}
	if netErr != nil && (rep.Unchecked > 0 || rep.Stale > 0) {
		rep.Error = "OSV.dev could not be reached: " + netErr.Error()
		if rep.Stale > 0 {
			rep.Error += fmt.Sprintf("; %d package version(s) were answered from a cache saved as early as %s", rep.Stale, oldest.UTC().Format("2006-01-02 15:04 UTC"))
		}
	}
	return rep, nil
}

func queryKey(eco string, p Package) string { return eco + "\x00" + p.Name + "\x00" + p.Version }

// batch asks OSV.dev about pkgs[idx...], following pagination.
func (o *OSV) batch(ctx context.Context, eco string, pkgs []Package, idx []int) ([][]osvRef, error) {
	out := make([][]osvRef, len(idx))
	pending := make([]int, len(idx)) // positions in idx still to ask
	tokens := make([]string, len(idx))
	for j := range idx {
		pending[j] = j
	}
	for page := 0; len(pending) > 0; page++ {
		if page == maxPages {
			return nil, errors.New("too many pages of results")
		}
		body := struct {
			Queries []osvQuery `json:"queries"`
		}{}
		for _, j := range pending {
			p := pkgs[idx[j]]
			body.Queries = append(body.Queries, osvQuery{Package: osvPackage{Name: p.Name, Ecosystem: eco}, Version: p.Version, PageToken: tokens[j]})
		}
		var res osvBatchResponse
		if err := o.post(ctx, "/v1/querybatch", body, &res); err != nil {
			return nil, err
		}
		if len(res.Results) != len(pending) {
			return nil, fmt.Errorf("OSV.dev answered %d results for %d queries", len(res.Results), len(pending))
		}
		var next []int
		for k, j := range pending {
			r := res.Results[k]
			out[j] = append(out[j], r.Vulns...)
			if r.NextPageToken != "" {
				tokens[j] = r.NextPageToken
				next = append(next, j)
			}
		}
		pending = next
	}
	for j := range out {
		if out[j] == nil {
			out[j] = []osvRef{}
		}
	}
	return out, nil
}

// details reads each advisory, from the cache when its modification time
// is known there. Advisories that cannot be read map to nil.
func (o *OSV) details(ctx context.Context, ids map[osvRef]bool) map[string]*osvVuln {
	out := map[string]*osvVuln{}
	var mu sync.Mutex
	work := make(chan osvRef)
	var wg sync.WaitGroup
	for range osvWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range work {
				v := o.vuln(ctx, r)
				mu.Lock()
				if v != nil || out[r.ID] == nil {
					out[r.ID] = v
				}
				mu.Unlock()
			}
		}()
	}
	for r := range ids {
		work <- r
	}
	close(work)
	wg.Wait()
	return out
}

func (o *OSV) vuln(ctx context.Context, r osvRef) *osvVuln {
	key := r.ID + "\x00" + r.Modified
	var v osvVuln
	if o.Cache.Get("vuln-osv-vuln", key, 0, &v) {
		return &v
	}
	if err := o.get(ctx, "/v1/vulns/"+url.PathEscape(r.ID), &v); err != nil || v.ID != r.ID {
		return nil
	}
	_ = o.Cache.Put("vuln-osv-vuln", key, v)
	return &v
}

func (o *OSV) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return o.do(req, maxBatchBody, out)
}

func (o *OSV) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.BaseURL+path, nil)
	if err != nil {
		return err
	}
	return o.do(req, maxVulnBody, out)
}

func (o *OSV) do(req *http.Request, limit int64, out any) error {
	req.Header.Set("Accept", "application/json")
	if o.UserAgent != "" {
		req.Header.Set("User-Agent", o.UserAgent)
	}
	res, err := o.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		return fmt.Errorf("OSV.dev answered %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, limit)).Decode(out)
}

// advisoryFromOSV maps an OSV record to an Advisory for package p; v nil
// means its details could not be read.
func advisoryFromOSV(id string, v *osvVuln, eco string, p Package, compare func(a, b string) int) Advisory {
	a := Advisory{ID: id, Aliases: []string{}, Severity: Unknown, URL: "https://osv.dev/vulnerability/" + url.PathEscape(id)}
	if v == nil {
		a.Summary = "Details could not be read from OSV.dev."
		return a
	}
	a.Aliases = aliasIDs(id, v.Aliases)
	a.Summary = shorten(firstLine(v.Summary, v.Details), 300)
	a.Details = shorten(v.Details, maxDetails)
	sev := v.DatabaseSpecific.Severity
	for _, af := range v.Affected {
		if af.Package.Ecosystem != eco || !sameName(eco, af.Package.Name, p.Name) {
			continue
		}
		a.Versions = append(a.Versions, af.Versions...)
		for _, r := range af.Ranges {
			if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
				continue
			}
			a.Ranges = append(a.Ranges, eventsToRanges(r.Events)...)
		}
		if sev == "" {
			sev = af.DatabaseSpecific.Severity
		}
		if sev == "" {
			sev = af.EcosystemSpecific.Severity
		}
	}
	a.Severity = severityWord(sev)
	if a.Severity == Unknown {
		for _, s := range v.Severity {
			if strings.HasPrefix(s.Type, "CVSS_V3") || strings.HasPrefix(s.Score, "CVSS:3.") {
				if score, ok := CVSS3Score(s.Score); ok {
					a.Severity = severityOfScore(score)
					break
				}
			}
		}
	}
	a.Fixed = FixedAbove(a.Ranges, p.Version, compare)
	return a
}

// eventsToRanges turns OSV's ordered events into ranges.
func eventsToRanges(events []struct {
	Introduced   string `json:"introduced"`
	Fixed        string `json:"fixed"`
	LastAffected string `json:"last_affected"`
}) []Range {
	var out []Range
	var open *Range
	for _, e := range events {
		switch {
		case e.Introduced != "":
			if open != nil {
				out = append(out, *open)
			}
			open = &Range{Introduced: e.Introduced}
		case e.Fixed != "":
			if open == nil {
				open = &Range{}
			}
			open.Fixed = e.Fixed
			out = append(out, *open)
			open = nil
		case e.LastAffected != "":
			if open == nil {
				open = &Range{}
			}
			open.LastAffected = e.LastAffected
			out = append(out, *open)
			open = nil
		}
	}
	if open != nil {
		out = append(out, *open)
	}
	return out
}

func firstLine(summary, details string) string {
	if s := strings.TrimSpace(summary); s != "" {
		return s
	}
	details = strings.TrimSpace(details)
	if i := strings.IndexAny(details, "\r\n"); i >= 0 {
		details = details[:i]
	}
	return strings.TrimLeft(details, "# ")
}

// sameName compares package names as the ecosystem does.
func sameName(eco, a, b string) bool {
	if eco == "PyPI" {
		return normalizePyPI(a) == normalizePyPI(b)
	}
	return a == b
}

func normalizePyPI(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer("_", "-", ".", "-").Replace(s)
}

// severityWord reads the words used by GitHub, RustSec and Snyk.
func severityWord(s string) Severity {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return Critical
	case "high":
		return High
	case "moderate", "medium":
		return Medium
	case "low":
		return Low
	}
	return Unknown
}

func severityOfScore(score float64) Severity {
	switch {
	case score >= 9:
		return Critical
	case score >= 7:
		return High
	case score >= 4:
		return Medium
	case score > 0:
		return Low
	}
	return Unknown
}
