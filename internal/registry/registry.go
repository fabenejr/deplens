// Package registry reads published packages from an npm registry: the
// manifest of one version and the parts of its tarball deplens explains
// changes with (package.json, changelogs and type declarations). Nothing is
// written to disk except the cache, and nothing in a tarball is executed.
// See docs/adr/0017-explaining-changes.md.
package registry

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1" //nolint:gosec // only to check the registry's own legacy shasum
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/fabenejr/deplens/internal/cache"
)

// DefaultURL is the public npm registry.
const DefaultURL = "https://registry.npmjs.org/"

// Limits on what is downloaded and kept.
const (
	maxManifest    = 8 << 20
	maxTarball     = 64 << 20  // compressed
	maxUnpacked    = 256 << 20 // read through, kept or not
	maxKeptFile    = 4 << 20
	maxKeptTotal   = 48 << 20
	maxKeptFiles   = 4000
	requestTimeout = 60 * time.Second
)

// Errors callers can tell apart.
var (
	ErrNotFound  = errors.New("not found in the registry")
	ErrInvalid   = errors.New("invalid package name or version")
	ErrIntegrity = errors.New("tarball does not match the registry's integrity hash")
)

// Client fetches from one registry, plus per-scope registries from .npmrc.
// It never sends credentials.
type Client struct {
	HTTP   *http.Client
	URL    string            // base URL with a trailing slash
	Scopes map[string]string // "@scope" -> base URL
	Cache  *cache.Dir
}

// New returns a client for the registry at base (DefaultURL when empty).
func New(base string, c *cache.Dir) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{HTTP: &http.Client{Timeout: requestTimeout}, URL: withSlash(base), Cache: c}
}

func withSlash(u string) string {
	if !strings.HasSuffix(u, "/") {
		return u + "/"
	}
	return u
}

// FromNpmrc returns a client for the registries configured in root/.npmrc
// ("registry=" and "@scope:registry="), falling back to DefaultURL. Values
// that use environment variables or are not http(s) URLs are ignored.
func FromNpmrc(root string, c *cache.Dir) *Client {
	cl := New("", c)
	b, err := os.ReadFile(filepath.Join(root, ".npmrc"))
	if err != nil || len(b) > 1<<20 {
		return cl
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if !validBase(v) {
			continue
		}
		switch {
		case k == "registry":
			cl.URL = withSlash(v)
		case strings.HasPrefix(k, "@") && strings.HasSuffix(k, ":registry"):
			if cl.Scopes == nil {
				cl.Scopes = map[string]string{}
			}
			cl.Scopes[strings.TrimSuffix(k, ":registry")] = withSlash(v)
		}
	}
	return cl
}

func validBase(v string) bool {
	if strings.Contains(v, "${") {
		return false
	}
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

func (c *Client) base(name string) string {
	if scope, _, ok := strings.Cut(name, "/"); ok && strings.HasPrefix(name, "@") {
		if b, ok := c.Scopes[scope]; ok {
			return b
		}
	}
	return c.URL
}

var (
	nameRE    = regexp.MustCompile(`^(@[A-Za-z0-9][A-Za-z0-9._~-]*/)?[A-Za-z0-9][A-Za-z0-9._~-]*$`)
	versionRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]*$`)
	exactRE   = regexp.MustCompile(`^\d+\.\d+\.\d+([-+][0-9A-Za-z.+-]+)?$`)
)

// ValidName reports whether name is a package name deplens will request.
func ValidName(name string) bool { return len(name) <= 214 && nameRE.MatchString(name) }

// Manifest is the part of a published version's package.json deplens reads.
type Manifest struct {
	Name       string          `json:"name"`
	Version    string          `json:"version"`
	Types      string          `json:"types,omitempty"`
	Typings    string          `json:"typings,omitempty"`
	Main       string          `json:"main,omitempty"`
	Exports    json.RawMessage `json:"exports,omitempty"`
	Repository json.RawMessage `json:"repository,omitempty"`
	Dist       struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity,omitempty"`
		Shasum    string `json:"shasum,omitempty"`
	} `json:"dist"`
}

// Manifest fetches the manifest of name at version, which may also be a
// dist-tag such as "latest".
func (c *Client) Manifest(ctx context.Context, name, version string) (*Manifest, error) {
	if !ValidName(name) || !versionRE.MatchString(version) || len(version) > 256 {
		return nil, fmt.Errorf("%w: %s@%s", ErrInvalid, name, version)
	}
	base := c.base(name)
	key := base + name + "@" + version
	exact := exactRE.MatchString(version)
	var m Manifest
	if exact && c.Cache.Get("manifest", key, 0, &m) {
		return &m, nil
	}
	u := base + strings.Replace(name, "/", "%2f", 1) + "/" + url.PathEscape(version)
	b, err := c.get(ctx, u, maxManifest, "application/json")
	if err != nil {
		return nil, fmt.Errorf("%s@%s: %w", name, version, err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s@%s: reading the manifest: %w", name, version, err)
	}
	if m.Name != name || m.Version == "" {
		return nil, fmt.Errorf("%s@%s: the registry answered with another package", name, version)
	}
	if exact {
		_ = c.Cache.Put("manifest", key, m)
	}
	return &m, nil
}

// Package holds the texts of one published version that deplens reads.
type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Files maps a path inside the package (without the tarball's top
	// directory) to its text: package.json, changelogs at the top level and
	// type declarations anywhere outside node_modules.
	Files map[string]string `json:"files"`
	// Truncated is true when some declaration files were left out.
	Truncated bool `json:"truncated,omitempty"`
}

// Package downloads m's tarball, checks it against the registry's integrity
// hash and keeps the files deplens reads.
func (c *Client) Package(ctx context.Context, m *Manifest) (*Package, error) {
	key := c.base(m.Name) + m.Name + "@" + m.Version
	var p Package
	if c.Cache.Get("tarball", key, 0, &p) {
		return &p, nil
	}
	if err := c.checkTarballURL(m); err != nil {
		return nil, err
	}
	b, err := c.get(ctx, m.Dist.Tarball, maxTarball, "application/octet-stream")
	if err != nil {
		return nil, fmt.Errorf("%s@%s tarball: %w", m.Name, m.Version, err)
	}
	if err := verify(b, m.Dist.Integrity, m.Dist.Shasum); err != nil {
		return nil, fmt.Errorf("%s@%s: %w", m.Name, m.Version, err)
	}
	files, truncated, err := unpack(b)
	if err != nil {
		return nil, fmt.Errorf("%s@%s tarball: %w", m.Name, m.Version, err)
	}
	p = Package{Name: m.Name, Version: m.Version, Files: files, Truncated: truncated}
	_ = c.Cache.Put("tarball", key, p)
	return &p, nil
}

// checkTarballURL accepts https, or http only when the registry itself is
// served over http (a local registry).
func (c *Client) checkTarballURL(m *Manifest) error {
	u, err := url.Parse(m.Dist.Tarball)
	if err != nil || u.Host == "" || u.User != nil {
		return fmt.Errorf("%s@%s: invalid tarball URL", m.Name, m.Version)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if strings.HasPrefix(c.base(m.Name), "http://") {
			return nil
		}
	}
	return fmt.Errorf("%s@%s: refusing tarball URL with scheme %q", m.Name, m.Version, u.Scheme)
}

func (c *Client) get(ctx context.Context, u string, limit int64, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "deplens")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("registry answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("larger than %d MiB", limit>>20)
	}
	return b, nil
}

// verify checks the strongest hash the registry gave.
func verify(b []byte, integrity, shasum string) error {
	for _, f := range strings.Fields(integrity) {
		algo, sum, ok := strings.Cut(f, "-")
		if !ok || algo != "sha512" {
			continue
		}
		want, err := base64.StdEncoding.DecodeString(sum)
		if err != nil {
			return ErrIntegrity
		}
		got := sha512.Sum512(b)
		if !bytes.Equal(got[:], want) {
			return ErrIntegrity
		}
		return nil
	}
	if shasum != "" {
		got := sha1.Sum(b) //nolint:gosec // legacy registry checksum, not a security boundary on its own
		if !strings.EqualFold(hex.EncodeToString(got[:]), shasum) {
			return ErrIntegrity
		}
		return nil
	}
	return errors.New("the registry gave no integrity hash for the tarball")
}

// keep reports whether a path inside the package is read by deplens.
func keep(rel string) bool {
	if rel == "package.json" {
		return true
	}
	if !strings.Contains(rel, "/") && IsChangelog(rel) {
		return true
	}
	if strings.Contains("/"+rel, "/node_modules/") {
		return false
	}
	return IsDeclaration(rel)
}

// IsDeclaration reports whether p is a TypeScript declaration file.
func IsDeclaration(p string) bool {
	l := strings.ToLower(p)
	return strings.HasSuffix(l, ".d.ts") || strings.HasSuffix(l, ".d.mts") || strings.HasSuffix(l, ".d.cts")
}

// IsChangelog reports whether a top-level file name looks like a changelog.
func IsChangelog(name string) bool {
	l := strings.ToLower(name)
	stem := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(l, ".md"), ".markdown"), ".txt")
	switch stem {
	case "changelog", "changes", "history", "releases", "release-notes", "release_notes":
		return true
	}
	return false
}

// unpack reads a gzipped tar and keeps the files deplens reads. Paths drop
// the top directory ("package/" on npm) and must stay inside the package.
func unpack(b []byte) (map[string]string, bool, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = zr.Close() }() // read-only
	tr := tar.NewReader(io.LimitReader(zr, maxUnpacked))
	files := map[string]string{}
	total, truncated := 0, false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if len(files) > 0 && errors.Is(err, io.ErrUnexpectedEOF) {
				return files, true, nil // the unpacked-size cap was reached
			}
			return nil, false, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		name := strings.ReplaceAll(h.Name, `\`, "/")
		_, rel, ok := strings.Cut(strings.TrimPrefix(name, "./"), "/")
		if !ok || rel == "" || path.Clean(rel) != rel || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
			continue
		}
		if !keep(rel) {
			continue
		}
		if h.Size > maxKeptFile || total+int(h.Size) > maxKeptTotal || len(files) >= maxKeptFiles {
			truncated = true
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxKeptFile+1))
		if err != nil {
			return nil, false, err
		}
		total += len(data)
		files[rel] = string(data)
	}
	return files, truncated, nil
}
