package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fabenejr/deplens/internal/ecosystem/node"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/scanner/javascript"
)

// reloadServer serves a copy of the fixture that the test can change.
func reloadServer(t *testing.T) (s *Server, root string, loads *int) {
	t.Helper()
	root = t.TempDir()
	copyTree(t, fixture, root)
	eco := node.Ecosystem{}
	read := LockfileSignature(root, eco.Lockfiles())
	g, err := eco.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	files, err := javascript.ScanDir(root, javascript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err = New(eco, g, eco.Code().Index(g, root, files), root, fstest.MapFS{"index.html": {Data: []byte("ui")}})
	if err != nil {
		t.Fatal(err)
	}
	loads = new(int)
	s.EnableReload(ReloadConfig{
		Lockfiles: eco.Lockfiles(),
		Files:     files,
		Read:      read,
		Load: func() (*model.Graph, error) {
			*loads++
			return eco.Load(root)
		},
	})
	return s, root, loads
}

func overviewOf(t *testing.T, s *Server) Overview {
	t.Helper()
	rec := do(t, s, "GET", "/api/overview", host, "Bearer "+s.Token())
	var ov Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil || rec.Code != 200 {
		t.Fatalf("overview: %d %s (%v)", rec.Code, rec.Body, err)
	}
	return ov
}

// write replaces a file and moves its time forward, so the change shows even on
// a filesystem with coarse timestamps.
func write(t *testing.T, path, content string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

const smallLock = `lockfileVersion: '9.0'
importers:
  .:
    dependencies:
      zod:
        specifier: ^3.0.0
        version: 3.24.1
packages:
  zod@3.24.1: {}
snapshots:
  zod@3.24.1: {}
`

func TestReloadOnLockfileChange(t *testing.T) {
	s, root, loads := reloadServer(t)
	lock := filepath.Join(root, "pnpm-lock.yaml")
	before := overviewOf(t, s)
	if *loads != 0 {
		t.Fatalf("loaded %d time(s) without a change", *loads)
	}

	// A request without the token does not touch the repository.
	write(t, lock, smallLock, time.Minute)
	if rec := do(t, s, "GET", "/api/overview", host, ""); rec.Code != 401 || *loads != 0 {
		t.Fatalf("unauthenticated: %d, %d load(s)", rec.Code, *loads)
	}

	ov := overviewOf(t, s)
	if ov.Counts.Packages != 1 || before.Counts.Packages == 1 || !ov.CodeScanned || ov.ReloadError != "" {
		t.Errorf("after the change: %+v", ov)
	}
	overviewOf(t, s)
	if *loads != 1 {
		t.Errorf("loaded %d time(s), want 1", *loads)
	}

	// A broken lockfile keeps the last graph and says why, reading it once.
	write(t, lock, "<<<<<<< HEAD\n", 2*time.Minute)
	for range 2 {
		if ov = overviewOf(t, s); ov.Counts.Packages != 1 || ov.ReloadError == "" {
			t.Errorf("broken lockfile: %+v", ov)
		}
	}
	if *loads != 2 {
		t.Errorf("loaded %d time(s), want 2", *loads)
	}

	// So does a removed one.
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if ov = overviewOf(t, s); ov.Counts.Packages != 1 || ov.ReloadError == "" {
		t.Errorf("removed lockfile: %+v", ov)
	}

	write(t, lock, smallLock, 3*time.Minute)
	if ov = overviewOf(t, s); ov.ReloadError != "" {
		t.Errorf("restored lockfile: %+v", ov)
	}
}

func TestReloadChangeBeforeServing(t *testing.T) {
	s, root, loads := reloadServer(t)
	read := s.watch.cfg.Read
	write(t, filepath.Join(root, "pnpm-lock.yaml"), smallLock, time.Minute)
	cfg := s.watch.cfg
	cfg.Read = read
	s.EnableReload(cfg)
	if ov := overviewOf(t, s); ov.Counts.Packages != 1 || *loads != 1 {
		t.Errorf("change made before serving was missed: %+v, %d load(s)", ov.Counts, *loads)
	}
}

func TestReloadConcurrent(t *testing.T) {
	s, root, loads := reloadServer(t)
	write(t, filepath.Join(root, "pnpm-lock.yaml"), smallLock, time.Minute)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if rec := do(t, s, "GET", "/api/drift", host, "Bearer "+s.Token()); rec.Code != 200 {
				t.Errorf("status %d", rec.Code)
			}
		})
	}
	wg.Wait()
	if *loads != 1 {
		t.Errorf("loaded %d time(s), want 1", *loads)
	}
}

func TestVersion(t *testing.T) {
	s := newTestServer(t)
	s.Version = "1.2.3"
	rec := do(t, s, "GET", "/api/version", host, "Bearer "+s.Token())
	if want := `{"apiVersion":1,"version":"1.2.3"}` + "\n"; rec.Code != 200 || rec.Body.String() != want {
		t.Errorf("version: %d %q", rec.Code, rec.Body)
	}
	if rec := do(t, s, "GET", "/api/version", host, ""); rec.Code != 401 {
		t.Errorf("without token: %d", rec.Code)
	}
}
