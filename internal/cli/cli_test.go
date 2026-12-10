package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/scanner"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestRunUsageAndUnknown(t *testing.T) {
	if code, stdout, _ := run("help"); code != 0 || !strings.Contains(stdout, "Usage:") {
		t.Errorf("help: code=%d stdout=%q", code, stdout)
	}
	if code, _, stderr := run("-dir", t.TempDir()); code != 1 || !strings.Contains(stderr, "no supported lockfile") {
		t.Errorf("flags only should run ui: code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := run("nope"); code != 2 || !strings.Contains(stderr, `unknown command "nope"`) {
		t.Errorf("unknown: code=%d stderr=%q", code, stderr)
	}
	if code, stdout, _ := run("version"); code != 0 || strings.TrimSpace(stdout) != Version {
		t.Errorf("version: code=%d stdout=%q", code, stdout)
	}
}

func TestRunScan(t *testing.T) {
	dir := t.TempDir()
	src := "import { z } from 'zod';\nconst { merge } = require('lodash');\n"
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := run("scan", dir)
	if code != 0 {
		t.Fatalf("scan: code=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{"lodash\t1 file(s)\tmerge", "zod\t1 file(s)\tz", "2 package(s) referenced in 1 file(s)"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("scan output missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, _ = run("scan", "-json", dir)
	if code != 0 {
		t.Fatalf("scan -json: code=%d", code)
	}
	var results []scanner.FileResult
	if err := json.Unmarshal([]byte(stdout), &results); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout)
	}
	if len(results) != 1 || len(results[0].Imports) != 2 {
		t.Errorf("unexpected JSON results: %+v", results)
	}
}

const fixtureDir = "../lockfile/pnpm/testdata/workspace"

func TestRunDepCommands(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
	}{
		{"why, flags after positional", []string{"why", "clsx", "-dir", fixtureDir}, 0, "@fixture/web → @fixture/ui [prod] → clsx@2.1.1 [prod]"},
		{"why alias", []string{"why", "-dir", fixtureDir, "string-width"}, 0, "string-width-cjs (alias of string-width@4.2.3) [prod]"},
		{"why scoped with version", []string{"why", "-dir", fixtureDir, "@testing-library/react-hooks@8.0.1"}, 0, "@fixture/web → @testing-library/react-hooks@8.0.1 [dev]"},
		{"why not installed", []string{"why", "-dir", fixtureDir, "left-pad"}, 1, ""},
		{"drift", []string{"drift", "-dir", fixtureDir}, 0, "zod  (3.23.8 ≠ 3.24.1)"},
		{"drift -check fails", []string{"drift", "-check", "-dir", fixtureDir}, 1, "1 package(s) with drift"},
		{"dupes", []string{"dupes", "-dir", fixtureDir}, 0, "3 duplicated package(s)"},
		{"peers -check fails", []string{"peers", "-dir", fixtureDir, "-check"}, 1, "INVALID @testing-library/react-hooks@8.0.1: needs react ^16.9.0 || ^17.0.0, found 19.1.0"},
		{"no lockfile", []string{"drift", "-dir", t.TempDir()}, 1, ""},
		{"why without package", []string{"why", "-dir", fixtureDir}, 2, ""},
		{"refs", []string{"refs", "react", "-dir", fixtureDir}, 0, "react: 3 import(s) in 2 file(s)"},
		{"refs with version", []string{"refs", "-dir", fixtureDir, "zod@3.24.1"}, 0, "apps/api/src/server.js  (@fixture/api)"},
		{"refs of a workspace", []string{"refs", "-dir", fixtureDir, "@fixture/ui"}, 0, "Button"},
		{"refs not installed", []string{"refs", "-dir", fixtureDir, "left-pad"}, 1, ""},
		{"undeclared", []string{"undeclared", "-dir", fixtureDir}, 0, "2 undeclared import(s)"},
		{"undeclared -check fails", []string{"undeclared", "-check", "-dir", fixtureDir}, 1, "left-pad"},
		{"npm lockfile", []string{"drift", "-dir", "../lockfile/npm/testdata/workspace"}, 0, "zod  (3.23.8 ≠ 3.24.1)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := run(tt.args...)
			if code != tt.wantCode {
				t.Fatalf("code = %d, want %d\nstdout: %s\nstderr: %s", code, tt.wantCode, stdout, stderr)
			}
			if !strings.Contains(stdout, tt.wantOut) {
				t.Errorf("stdout missing %q:\n%s", tt.wantOut, stdout)
			}
		})
	}
}

func TestEcosystemFlag(t *testing.T) {
	if code, stdout, stderr := run("drift", "-ecosystem", "node", "-dir", fixtureDir); code != 0 || !strings.Contains(stdout, "zod") {
		t.Errorf("named: code=%d stderr=%q", code, stderr)
	}
	for _, cmd := range []string{"drift", "scan", "mcp", "ui"} {
		code, _, stderr := run(cmd, "-ecosystem", "cobol")
		if code != exitUsage || !strings.Contains(stderr, `unknown ecosystem "cobol" (supported: node, rust, python)`) {
			t.Errorf("%s: code=%d stderr=%q", cmd, code, stderr)
		}
	}
}

func TestRunDepCommandsJSON(t *testing.T) {
	code, stdout, _ := run("peers", "-json", "-dir", fixtureDir)
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	var issues []map[string]any
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil || len(issues) != 2 {
		t.Fatalf("peers JSON: err=%v len=%d\n%s", err, len(issues), stdout)
	}
	code, stdout, _ = run("why", "-json", "-dir", fixtureDir, "react")
	var why struct {
		Targets []map[string]any `json:"targets"`
		Paths   []map[string]any `json:"paths"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &why) != nil || len(why.Targets) != 1 || len(why.Paths) == 0 {
		t.Errorf("why JSON: code=%d\n%s", code, stdout)
	}
}

// Rust reads the lockfile; the rest says it is not there yet.
func TestRustCommands(t *testing.T) {
	const dir = "../lockfile/cargo/testdata/workspace"
	for _, tt := range []struct {
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{[]string{"why", "log@0.3.9"}, 0, "app → old_log (alias of log@0.3.9) [prod]", ""},
		{[]string{"why", "codegen"}, 0, "app → codegen@0.1.0 [build]", ""},
		{[]string{"drift", "-check"}, 1, "log  (0.3.9 ≠ 0.4.22)", ""},
		{[]string{"dupes"}, 0, "1 duplicated package(s); Use", ""},
		{[]string{"peers"}, 2, "", "peers: not available for Rust projects"},
		{[]string{"refs", "log"}, 2, "", "refs: not available for Rust projects"},
		{[]string{"undeclared"}, 2, "", "undeclared: not available for Rust projects"},
		{[]string{"plan", "remove", "log"}, 2, "", "plan: not available for Rust projects"},
		{[]string{"explain", "log"}, 2, "", "explain: not available for Rust projects"},
	} {
		code, stdout, stderr := run(append(tt.args, "-dir", dir)...)
		if code != tt.wantCode || !strings.Contains(stdout, tt.wantOut) || !strings.Contains(stderr, tt.wantErr) {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", tt.args, code, stdout, stderr)
		}
	}
}

func TestVulnSourceFlag(t *testing.T) {
	for _, args := range [][]string{
		{"vulns", "-dir", "../lockfile/pnpm/testdata/workspace", "-vuln-source", "nvd"},
		{"vulns", "-dir", "../lockfile/pnpm/testdata/workspace", "-vuln-source", "off"},
		{"ui", "-dir", "../lockfile/pnpm/testdata/workspace", "-no-open", "-vuln-source", "nvd"},
	} {
		var out, errOut bytes.Buffer
		if code := Run(args, &out, &errOut); code != exitUsage {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut.String())
		}
	}
}

func TestMCPRejectsUnknownVulnSource(t *testing.T) {
	var errOut bytes.Buffer
	if code := runMCP([]string{"-dir", "../lockfile/pnpm/testdata/workspace", "-vuln-source", "nvd"}, &errOut); code != exitUsage {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
}
