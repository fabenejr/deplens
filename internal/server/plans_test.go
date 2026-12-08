package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fabenejr/deplens/internal/ecosystem/node"
	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/model"
	"github.com/fabenejr/deplens/internal/scanner/javascript"
)

// noopRunner leaves the copied lockfile as it is.
type noopRunner struct{}

func (noopRunner) Run(context.Context, string, string) error { return nil }

const host = "127.0.0.1:4000"

func planServer(t *testing.T, root string) (*Server, *int) {
	t.Helper()
	g, err := pnpm.Adapter{}.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	files, err := javascript.ScanDir(root, javascript.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(node.Ecosystem{}, g, nil, root, fstest.MapFS{"index.html": {Data: []byte("ui")}})
	if err != nil {
		t.Fatal(err)
	}
	loads := 0
	s.EnableReload(ReloadConfig{
		Files: files,
		Load: func() (*model.Graph, error) {
			loads++
			return pnpm.Adapter{}.Load(root)
		},
	})
	s.EnablePlanning(PlanConfig{Files: files, Runner: noopRunner{}})
	return s, &loads
}

func post(t *testing.T, s *Server, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", target, strings.NewReader(body))
	req.Host = host
	req.Header.Set("Authorization", "Bearer "+s.Token())
	req.Header.Set("Origin", "http://"+host)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

const alignZod = `{"kind":"align","package":"zod"}`

func TestPlanWriteProtection(t *testing.T) {
	s, _ := planServer(t, fixture)
	tests := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"no origin", map[string]string{"Origin": ""}, 403},
		{"other origin", map[string]string{"Origin": "http://evil.example"}, 403},
		{"other port", map[string]string{"Origin": "http://127.0.0.1:5000"}, 403},
		{"cross site", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"form post", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 415},
		{"text post", map[string]string{"Content-Type": "text/plain"}, 415},
		{"no token", map[string]string{"Authorization": ""}, 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := post(t, s, "/api/plans", alignZod, tt.headers); rec.Code != tt.want {
				t.Errorf("status %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestCreateAndGetPlan(t *testing.T) {
	s, _ := planServer(t, fixture)
	rec := post(t, s, "/api/plans", alignZod, nil)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var p Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Title != "Align zod on 3.24.1 across workspaces" || len(p.Files) != 1 || p.Files[0].Path != "apps/web/package.json" || !p.CodeScanned {
		t.Errorf("plan = %+v", p)
	}
	if p.Code == nil || len(p.Versions) != 0 { // the no-op runner changes no version
		t.Errorf("versions = %+v, code = %+v", p.Versions, p.Code)
	}

	get := do(t, s, "GET", "/api/plans/"+p.ID, host, "Bearer "+s.Token())
	if get.Code != 200 || !strings.Contains(get.Body.String(), p.ID) {
		t.Errorf("get: %d %s", get.Code, get.Body)
	}
	if rec := do(t, s, "GET", "/api/plans/nope", host, "Bearer "+s.Token()); rec.Code != 404 {
		t.Errorf("unknown plan: %d", rec.Code)
	}
}

func TestCreatePlanErrors(t *testing.T) {
	s, _ := planServer(t, fixture)
	for body, want := range map[string]int{
		`{"kind":"remove","package":"-rf"}`:       400,
		`{"kind":"remove","package":"js-tokens"}`: 400,
		`{"kind":"remove","package":"zod","x":1}`: 400,
		`not json`: 400,
		`{"kind":"catalog","package":"zod","spec":1}`: 400,
	} {
		if rec := post(t, s, "/api/plans", body, nil); rec.Code != want {
			t.Errorf("%s: status %d, want %d: %s", body, rec.Code, want, rec.Body)
		}
	}
	off, err := New(node.Ecosystem{}, s.cur().graph, nil, fixture, fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	if rec := post(t, off, "/api/plans", alignZod, nil); rec.Code != 503 {
		t.Errorf("planning off: %d", rec.Code)
	}
}

func TestApplyPlan(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	copyTree(t, fixture, root)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.name", "t"}, {"config", "user.email", "t@example.invalid"},
		{"config", "commit.gpgsign", "false"}, {"add", "."}, {"commit", "-q", "-m", "fixture"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	s, loads := planServer(t, root)
	rec := post(t, s, "/api/plans", alignZod, nil)
	var p Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	before := s.cur()
	rec = post(t, s, "/api/plans/"+p.ID+"/apply", "{}", nil)
	if rec.Code != 200 {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	var a ApplyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || !strings.HasPrefix(a.Branch, "deplens/align-zod-") || a.Next != "pnpm install" {
		t.Errorf("applied = %+v (%v)", a, err)
	}
	if *loads != 1 || s.cur() == before {
		t.Error("state was not reloaded after apply")
	}
	if rec := post(t, s, "/api/plans/"+p.ID+"/apply", "{}", nil); rec.Code != 409 {
		t.Errorf("second apply: %d", rec.Code)
	}
	get := do(t, s, "GET", "/api/plans/"+p.ID, host, "Bearer "+s.Token())
	if !strings.Contains(get.Body.String(), `"applied"`) {
		t.Errorf("plan does not show it was applied: %s", get.Body)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
