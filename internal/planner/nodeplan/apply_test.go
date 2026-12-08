package nodeplan

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/lockfile/pnpm"
	"github.com/fabenejr/deplens/internal/planner"
)

// gitFixture copies the pnpm fixture into a new git repository.
func gitFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	err := filepath.WalkDir(pnpmFixture, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(pnpmFixture, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "deplens test"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "commit.gpgsign", "false"},
		{"add", "."},
		{"commit", "-q", "-m", "fixture"},
	} {
		mustGit(t, dir, args...)
	}
	return dir
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func planIn(t *testing.T, dir string) *planner.Plan {
	t.Helper()
	g, err := pnpm.Adapter{}.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := fakeRunner{replace: []string{webZod, apiZod, oldZodPkg, "", oldZodSnp, ""}}
	p, err := planner.Build(context.Background(), dir, g, planner.Op{Kind: planner.OpAlign, Package: "zod"}, planner.Options{Backend: Backend{}, Runner: r})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestApply(t *testing.T) {
	dir := gitFixture(t)
	p := planIn(t, dir)
	res, err := p.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Branch, "deplens/align-zod-") || res.Base != "main" || res.Next != "pnpm install" {
		t.Errorf("applied = %+v", res)
	}
	if got := mustGit(t, dir, "branch", "--show-current"); got != res.Branch {
		t.Errorf("on branch %s", got)
	}
	if got := mustGit(t, dir, "status", "--porcelain"); got != "" {
		t.Errorf("tree not clean after apply:\n%s", got)
	}
	files := mustGit(t, dir, "show", "--name-only", "--format=", "HEAD")
	if files != "apps/web/package.json\npnpm-lock.yaml" {
		t.Errorf("committed files:\n%s", files)
	}
	msg := mustGit(t, dir, "log", "-1", "--format=%B")
	if !strings.HasPrefix(msg, "Align zod on 3.24.1 across workspaces") || !strings.Contains(msg, "zod: 3.23.8, 3.24.1 -> 3.24.1") {
		t.Errorf("message:\n%s", msg)
	}
	if _, err := p.Apply(context.Background()); !errors.Is(err, planner.ErrApplied) {
		t.Errorf("second apply: %v", err)
	}
}

func TestApplyRefusesDirtyTree(t *testing.T) {
	dir := gitFixture(t)
	p := planIn(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Apply(context.Background()); !errors.Is(err, planner.ErrDirty) {
		t.Errorf("err = %v", err)
	}
}

func TestApplyRefusesStalePlan(t *testing.T) {
	dir := gitFixture(t)
	p := planIn(t, dir)
	web := filepath.Join(dir, "apps", "web", "package.json")
	b, _ := os.ReadFile(web)
	if err := os.WriteFile(web, []byte(strings.Replace(string(b), "15.3.0", "15.3.1", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit(t, dir, "commit", "-q", "-am", "bump next")
	if _, err := p.Apply(context.Background()); !errors.Is(err, planner.ErrStale) {
		t.Errorf("err = %v", err)
	}
	if got := mustGit(t, dir, "branch", "--show-current"); got != "main" {
		t.Errorf("on branch %s", got)
	}
}

func TestApplyRollsBackWhenCommitFails(t *testing.T) {
	dir := gitFixture(t)
	p := planIn(t, dir)
	hook := filepath.Join(dir, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho blocked by hook >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := p.Apply(context.Background())
	if err == nil || !strings.Contains(err.Error(), "blocked by hook") {
		t.Fatalf("err = %v", err)
	}
	if got := mustGit(t, dir, "branch", "--show-current"); got != "main" {
		t.Errorf("on branch %s", got)
	}
	if got := mustGit(t, dir, "status", "--porcelain"); got != "" {
		t.Errorf("files not restored:\n%s", got)
	}
	if got := mustGit(t, dir, "branch", "--list", "deplens/*"); got != "" {
		t.Errorf("branch not deleted: %s", got)
	}
}
