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
	if code, _, stderr := run(); code != 2 || !strings.Contains(stderr, "Usage:") {
		t.Errorf("no args: code=%d stderr=%q", code, stderr)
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
