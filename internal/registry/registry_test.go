package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fabenejr/deplens/internal/cache"
)

// tarball builds a gzipped npm-style tarball.
func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func integrity(b []byte) string {
	sum := sha512.Sum512(b)
	return "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
}

func fakeRegistry(t *testing.T, tgz []byte, badHash bool) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.EscapedPath() {
		case "/@scope%2fpkg/1.2.0":
			m := map[string]any{"name": "@scope/pkg", "version": "1.2.0", "types": "index.d.ts",
				"repository": map[string]string{"url": "git+https://github.com/o/r.git"},
				"dist":       map[string]string{"tarball": srv.URL + "/t.tgz", "integrity": integrity(tgz)}}
			if badHash {
				m["dist"] = map[string]string{"tarball": srv.URL + "/t.tgz", "integrity": integrity([]byte("x"))}
			}
			_ = json.NewEncoder(w).Encode(m)
		case "/t.tgz":
			_, _ = w.Write(tgz)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestManifestAndPackage(t *testing.T) {
	tgz := tarball(t, map[string]string{
		"package/package.json":                   `{"name":"@scope/pkg"}`,
		"package/CHANGELOG.md":                   "# 1.2.0\n- new\n",
		"package/index.d.ts":                     "export declare function f(): void;",
		"package/dist/sub/types.d.mts":           "export type T = 1;",
		"package/index.js":                       "module.exports = 1",
		"package/node_modules/x/index.d.ts":      "nope",
		"package/../evil.d.ts":                   "nope",
		"package/docs/CHANGELOG.md":              "not top level",
		"package/README.md":                      "readme",
		"package/lib/deep/CHANGES.md":            "not top level",
		"package/types/other/index.d.cts":        "export {}",
		"package/types/other/IGNORED.d.ts.map":   "{}",
		"package/./types/../types/odd.d.ts":      "not clean",
		"package/types/emptyish.d.ts":            "",
		"package/HISTORY.md":                     "## 1.1.0",
		"package/types/other/nested/more.d.ts":   "export {}",
		"package/types/other/nested/more.js.map": "{}",
	})
	srv, hits := fakeRegistry(t, tgz, false)
	c := New(srv.URL, cache.New(t.TempDir()))
	ctx := context.Background()

	m, err := c.Manifest(ctx, "@scope/pkg", "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if m.Types != "index.d.ts" || m.Dist.Tarball == "" {
		t.Fatalf("manifest: %+v", m)
	}
	p, err := c.Package(ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range p.Files {
		got = append(got, k)
	}
	want := []string{"CHANGELOG.md", "HISTORY.md", "dist/sub/types.d.mts", "index.d.ts", "package.json",
		"types/emptyish.d.ts", "types/other/index.d.cts", "types/other/nested/more.d.ts"}
	if strings.Join(sorted(got), ",") != strings.Join(want, ",") {
		t.Fatalf("kept files:\n got %v\nwant %v", sorted(got), want)
	}

	// Both come from the cache the second time.
	before := hits.Load()
	if _, err := c.Manifest(ctx, "@scope/pkg", "1.2.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Package(ctx, m); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != before {
		t.Fatalf("expected cache hits, got %d new requests", hits.Load()-before)
	}
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func TestIntegrityMismatch(t *testing.T) {
	tgz := tarball(t, map[string]string{"package/package.json": "{}"})
	srv, _ := fakeRegistry(t, tgz, true)
	c := New(srv.URL, nil)
	m, err := c.Manifest(context.Background(), "@scope/pkg", "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Package(context.Background(), m); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("want ErrIntegrity, got %v", err)
	}
}

func TestRefusesBadInput(t *testing.T) {
	c := New("http://127.0.0.1:1/", nil)
	for _, tc := range [][2]string{{"../x", "1.0.0"}, {"a", "../1"}, {"-a", "1.0.0"}, {"a b", "1"}, {"a", ""}} {
		if _, err := c.Manifest(context.Background(), tc[0], tc[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: want ErrInvalid, got %v", tc, err)
		}
	}
	m := &Manifest{Name: "a", Version: "1.0.0"}
	m.Dist.Tarball = "file:///etc/passwd"
	if _, err := c.Package(context.Background(), m); err == nil {
		t.Fatal("file: tarball URL accepted")
	}
	m.Dist.Tarball = "http://example.com/a.tgz" // http, but the registry is https
	c.URL = DefaultURL
	if _, err := c.Package(context.Background(), m); err == nil {
		t.Fatal("http tarball from an https registry accepted")
	}
}

func TestNotFound(t *testing.T) {
	srv, _ := fakeRegistry(t, nil, false)
	_, err := New(srv.URL, nil).Manifest(context.Background(), "missing", "1.0.0")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestFromNpmrc(t *testing.T) {
	dir := t.TempDir()
	npmrc := "registry=https://npm.example.com/r\n@acme:registry=https://acme.example.com/\n@env:registry=${REG}\n" +
		"//npm.example.com/:_authToken=secret\n# comment\n@bad:registry=file:///x\n"
	if err := os.WriteFile(filepath.Join(dir, ".npmrc"), []byte(npmrc), 0o600); err != nil {
		t.Fatal(err)
	}
	c := FromNpmrc(dir, nil)
	if c.URL != "https://npm.example.com/r/" {
		t.Errorf("URL = %q", c.URL)
	}
	if c.base("@acme/x") != "https://acme.example.com/" || c.base("@env/x") != c.URL || c.base("@bad/x") != c.URL || c.base("plain") != c.URL {
		t.Errorf("scopes = %v", c.Scopes)
	}
	if New("", nil).URL != DefaultURL || FromNpmrc(t.TempDir(), nil).URL != DefaultURL {
		t.Error("default registry")
	}
}

func TestIsChangelog(t *testing.T) {
	for name, want := range map[string]bool{
		"CHANGELOG.md": true, "changelog": true, "History.md": true, "CHANGES.txt": true, "RELEASES.md": true,
		"README.md": false, "changelog.js": false,
	} {
		if IsChangelog(name) != want {
			t.Errorf("IsChangelog(%q) = %v", name, !want)
		}
	}
}
