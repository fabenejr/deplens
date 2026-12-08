package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/refs"
	"github.com/fabenejr/deplens/internal/scanner"
)

// ReloadConfig keeps the served graph up to date with the lockfile (ADR-0025).
type ReloadConfig struct {
	// Load reads the lockfile of the repository.
	Load func() (*model.Graph, error)
	// Lockfiles are the file names, in the repository root, whose change
	// calls for a Load.
	Lockfiles []string
	// Files are the scanned sources, resolved again against each new graph;
	// nil when the code was not scanned.
	Files []scanner.FileResult
	// Read is the LockfileSignature taken before the graph given to New was
	// read, so a change made since then is not missed.
	Read string
}

type watcher struct {
	cfg ReloadConfig
	// seen is the signature of the lockfiles last read; guarded by
	// Server.watchMu.
	seen string
}

// EnableReload makes every API request see the lockfile as it is on disk. Call
// it after New and before serving.
func (s *Server) EnableReload(cfg ReloadConfig) {
	s.watch = &watcher{cfg: cfg, seen: cfg.Read}
}

// LockfileSignature changes when one of the files names in root is written,
// replaced, added or removed.
func LockfileSignature(root string, names []string) string {
	var b strings.Builder
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(root, name)); err == nil {
			b.WriteString(name + " " + strconv.FormatInt(info.Size(), 10) + " " + strconv.FormatInt(info.ModTime().UnixNano(), 10))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// refresh loads the lockfile again if it changed, or in any case when force is
// set. A lockfile that cannot be read, such as one with merge conflicts, leaves
// the last graph in place and is tried again once it changes.
func (s *Server) refresh(force bool) {
	r := s.watch
	if r == nil {
		return
	}
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	// Taken before reading: a write during Load is caught by the next call.
	sig := LockfileSignature(s.root, r.cfg.Lockfiles)
	if sig == r.seen && !force {
		return
	}
	r.seen = sig
	g, err := r.cfg.Load()
	if err != nil {
		st := *s.cur()
		st.reloadError = err.Error()
		s.state.Store(&st)
		return
	}
	var code *refs.Index
	if scan := s.eco.Code(); scan != nil && r.cfg.Files != nil {
		code = scan.Index(g, s.root, r.cfg.Files)
	}
	s.setState(g, code)
}

func (s *Server) reloadChanged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.refresh(false)
		next.ServeHTTP(w, r)
	})
}
