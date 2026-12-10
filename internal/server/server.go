// Package server exposes a model.Graph to the local web UI over HTTP.
//
// Security model (ADR-0003): the server listens on loopback only, every API
// request must carry a random per-session bearer token, and the Host header
// must be a loopback name so a malicious web page cannot reach the API through
// DNS rebinding. There is no CORS: browsers block cross-origin reads.
package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
)

// Server serves the API and the embedded UI.
type Server struct {
	// Version is the deplens release, reported by GET /api/version.
	Version string

	eco    ecosystem.Ecosystem
	root   string
	token  string
	assets fs.FS
	state  atomic.Pointer[state]
	plans  *planStore // nil until EnablePlanning
	// provider is who summarizes evidence; it can change while serving.
	provider atomic.Pointer[activeProvider]
	ai       *aiSettings // nil until EnableAI
	// vulnCfg is nil until EnableVulnerabilities.
	vulnCfg *VulnConfig

	watchMu sync.Mutex
	watch   *watcher // nil until EnableReload

	// embed lets the VS Code editor show the UI in a panel (ADR-0026).
	embed bool
}

// state is what the read endpoints serve. It is replaced as a whole when the
// lockfile changes, so a request never sees a mix.
type state struct {
	graph *model.Graph
	idx   *index
	// refs is nil when the code was not scanned.
	refs *refs.Index
	// reloadError is set when a newer lockfile could not be read.
	reloadError string
	// vuln is the vulnerability check of this graph, started on first use.
	vuln *vulnRun
}

func (s *Server) cur() *state { return s.state.Load() }

func (s *Server) setState(g *model.Graph, code *refs.Index) {
	s.state.Store(&state{graph: g, idx: buildIndex(g, code), refs: code, vuln: newVulnRun()})
}

// New returns a server for g, a graph of the ecosystem eco, and the code
// references in code (nil when the code was not scanned). root is the repository root shown in the UI; assets
// is the built web UI (index.html at its root).
func New(eco ecosystem.Ecosystem, g *model.Graph, code *refs.Index, root string, assets fs.FS) (*Server, error) {
	token, err := newToken()
	if err != nil {
		return nil, err
	}
	s := &Server{eco: eco, root: root, token: token, assets: assets}
	s.setState(g, code)
	return s, nil
}

// Token is the bearer token the UI must send. It is handed to the browser in
// the URL fragment, which is never sent to servers or written to logs.
func (s *Server) Token() string { return s.token }

// AllowEmbedding lets the UI be framed by the VS Code editor, whose documents
// use the vscode-webview: and vscode-file: schemes that no web page can have.
// Every other page still cannot frame it (ADR-0026). Call it before Handler.
func (s *Server) AllowEmbedding() { s.embed = true }

// Handler returns the HTTP handler with all security middleware applied.
func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/version", s.version)
	api.HandleFunc("GET /api/overview", s.overview)
	api.HandleFunc("GET /api/drift", s.drift)
	api.HandleFunc("GET /api/duplicates", s.duplicates)
	api.HandleFunc("GET /api/peers", s.peers)
	api.HandleFunc("GET /api/deprecated", s.deprecated)
	api.HandleFunc("GET /api/undeclared", s.undeclared)
	api.HandleFunc("GET /api/vulnerabilities", s.vulnerabilities)
	api.HandleFunc("GET /api/search", s.search)
	api.HandleFunc("GET /api/packages", s.packages)
	api.HandleFunc("GET /api/package", s.pkg)
	api.HandleFunc("POST /api/plans", requireWrite(s.createPlan))
	api.HandleFunc("GET /api/plans/{id}", s.getPlan)
	api.HandleFunc("POST /api/plans/{id}/apply", requireWrite(s.applyPlan))
	api.HandleFunc("POST /api/plans/{id}/explain", requireWrite(s.explainPlan))
	api.HandleFunc("POST /api/plans/{id}/explain/ai", requireWrite(s.explainAI))
	api.HandleFunc("GET /api/ai", s.aiState)
	api.HandleFunc("GET /api/ai/login", s.aiLoginState)
	api.HandleFunc("POST /api/ai/save", requireWrite(s.aiSave))
	api.HandleFunc("POST /api/ai/use", requireWrite(s.aiUse))
	api.HandleFunc("POST /api/ai/test", requireWrite(s.aiTest))
	api.HandleFunc("POST /api/ai/logout", requireWrite(s.aiLogout))
	api.HandleFunc("POST /api/ai/login", requireWrite(s.aiLogin))
	api.HandleFunc("POST /api/ai/login/cancel", requireWrite(s.aiLoginCancel))
	api.HandleFunc("GET /api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "unknown endpoint")
	})

	mux := http.NewServeMux()
	mux.Handle("/api/", s.requireToken(s.reloadChanged(api)))
	mux.Handle("/", s.static())
	return securityHeaders(s.embed, loopbackHostOnly(mux))
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, VersionInfo{APIVersion: APIVersion, Version: s.Version})
}

// static serves the UI; unknown paths fall back to index.html (SPA routing).
func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" {
			if _, err := fs.Stat(s.assets, name); err != nil {
				r = r.Clone(r.Context())
				r.URL.Path = "/"
			}
		}
		files.ServeHTTP(w, r)
	})
}

func (s *Server) requireToken(next http.Handler) http.Handler {
	want := []byte("Bearer " + s.token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			writeError(w, http.StatusUnauthorized, "missing or invalid session token; reopen the URL printed by deplens")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loopbackHostOnly rejects requests whose Host is not a loopback name.
func loopbackHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if host != "localhost" {
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() {
				writeError(w, http.StatusForbidden, "deplens only answers on localhost")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// frameAncestors is who may frame the UI: nobody, or with embed only the
// documents of the VS Code editor (ADR-0026).
func frameAncestors(embed bool) string {
	if embed {
		return "vscode-webview: vscode-file:"
	}
	return "'none'"
}

func securityHeaders(embed bool, next http.Handler) http.Handler {
	csp := "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors " + frameAncestors(embed) + "; base-uri 'none'; form-action 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(APIError{Error: msg})
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
