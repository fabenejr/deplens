package planner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/fabenejr/deplens/internal/childenv"
)

// Errors that stop Apply before anything is written.
var (
	ErrNotGit  = errors.New("not a git repository")
	ErrDirty   = errors.New("the working tree has uncommitted changes")
	ErrStale   = errors.New("the repository changed since the plan was made; plan again")
	ErrApplied = errors.New("the plan was already applied")
	ErrNoHead  = errors.New("HEAD is not on a branch")
)

// Applied describes a plan written to a new branch.
type Applied struct {
	Branch string   `json:"branch"`
	Base   string   `json:"base"`
	Commit string   `json:"commit"`
	Files  []string `json:"files"`
	// Next is the command that installs the new lockfile. deplens never runs
	// it: installing runs the packages' lifecycle scripts.
	Next string `json:"next"`
}

// Apply writes the plan on a new branch and commits it. It requires a clean
// working tree and inputs identical to those the plan was made from; on any
// failure it restores the files and returns to the original branch.
func (p *Plan) Apply(ctx context.Context) (*Applied, error) {
	if p.writes == nil {
		return nil, ErrApplied
	}
	g := gitIn(p.root)
	if _, err := g.run(ctx, "rev-parse", "--is-inside-work-tree"); err != nil {
		return nil, fmt.Errorf("%s: %w", p.root, ErrNotGit)
	}
	if out, err := g.run(ctx, "status", "--porcelain", "--untracked-files=no"); err != nil {
		return nil, err
	} else if strings.TrimSpace(out) != "" {
		return nil, fmt.Errorf("%w; commit or stash them first:\n%s", ErrDirty, out)
	}
	base, err := g.run(ctx, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || base == "" {
		return nil, ErrNoHead
	}
	if err := p.checkFresh(); err != nil {
		return nil, err
	}

	branch := "deplens/" + slug(p.Op) + "-" + p.ID[:6]
	if _, err := g.run(ctx, "check-ref-format", "--branch", branch); err != nil {
		return nil, fmt.Errorf("invalid branch name %q", branch)
	}
	if _, err := g.run(ctx, "switch", "-c", branch); err != nil {
		return nil, err
	}

	paths := sortedKeys(p.writes)
	originals := map[string][]byte{}
	rollback := func(cause error) error {
		for _, rel := range paths {
			if b, ok := originals[rel]; ok {
				_ = os.WriteFile(filepath.Join(p.root, filepath.FromSlash(rel)), b, 0o644)
			}
		}
		_, _ = g.run(context.WithoutCancel(ctx), append([]string{"reset", "-q", "--"}, paths...)...)
		_, errSwitch := g.run(context.WithoutCancel(ctx), "switch", base)
		_, errDelete := g.run(context.WithoutCancel(ctx), "branch", "-D", branch)
		return errors.Join(cause, errSwitch, errDelete)
	}

	for _, rel := range paths {
		full := filepath.Join(p.root, filepath.FromSlash(rel))
		b, err := os.ReadFile(full)
		if err != nil {
			return nil, rollback(err)
		}
		originals[rel] = b
		mode := os.FileMode(0o644)
		if info, err := os.Stat(full); err == nil {
			mode = info.Mode().Perm()
		}
		if err := os.WriteFile(full, p.writes[rel], mode); err != nil {
			return nil, rollback(err)
		}
	}
	if _, err := g.run(ctx, append([]string{"add", "--"}, paths...)...); err != nil {
		return nil, rollback(err)
	}
	if _, err := g.run(ctx, "commit", "-q", "-m", p.commitMessage()); err != nil {
		return nil, rollback(err)
	}
	sha, err := g.run(ctx, "rev-parse", "--short", "HEAD")
	if err != nil {
		return nil, err
	}
	p.writes = nil
	return &Applied{Branch: branch, Base: base, Commit: sha, Files: paths, Next: p.install.Command}, nil
}

// checkFresh re-reads the plan's inputs and compares their fingerprint.
func (p *Plan) checkFresh() error {
	s := &Snapshot{Root: p.root, Files: map[string][]byte{}}
	for _, rel := range p.inputs {
		b, err := s.readFile(rel)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrStale, err)
		}
		s.Files[rel] = b
	}
	for _, dir := range p.dirs {
		files, err := s.listDir(dir)
		if err != nil {
			return err
		}
		for _, rel := range files {
			if _, ok := s.Files[rel]; !ok {
				return ErrStale
			}
		}
	}
	if s.Hash() != p.hash {
		return ErrStale
	}
	return nil
}

func (p *Plan) commitMessage() string {
	var b strings.Builder
	b.WriteString(p.Title)
	b.WriteString("\n\n")
	for _, v := range p.Versions {
		fmt.Fprintf(&b, "- %s: %s -> %s\n", v.Name, orNone(v.Before), orNone(v.After))
	}
	if len(p.Versions) > 0 {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Planned and applied with deplens. Run `%s` to update %s.\n", p.install.Command, p.install.Updates)
	return b.String()
}

func orNone(vs []string) string {
	if len(vs) == 0 {
		return "none"
	}
	return strings.Join(vs, ", ")
}

var slugUnsafe = regexp.MustCompile(`[^a-z0-9.]+`)

func slug(op Op) string {
	s := string(op.Kind) + "-" + op.Package
	if op.With != "" {
		s += "-" + op.With
	}
	s = strings.Trim(slugUnsafe.ReplaceAllString(strings.ToLower(s), "-"), "-.")
	if len(s) > 60 {
		s = strings.TrimRight(s[:60], "-.")
	}
	return s
}

// git runs git in one directory without fsmonitor (it can execute code) and
// without prompts. Hooks run as usual.
type git struct{ dir string }

func gitIn(dir string) git { return git{dir: dir} }

func (g git) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	full := append([]string{"-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = g.dir
	cmd.Env = childenv.Environ("GIT_TERMINAL_PROMPT=0")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", args[0], err, Tail(errOut.String()+out.String(), 20))
	}
	return strings.TrimSpace(out.String()), nil
}
