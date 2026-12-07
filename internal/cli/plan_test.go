package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fabenejr/deplens/internal/planner"
)

func TestParseOp(t *testing.T) {
	tests := []struct {
		args []string
		want planner.Op
		ok   bool
	}{
		{[]string{"update", "zod"}, planner.Op{Kind: planner.OpUpdate, Package: "zod"}, true},
		{[]string{"update", "zod", "^3"}, planner.Op{Kind: planner.OpUpdate, Package: "zod", Spec: "^3"}, true},
		{[]string{"remove", "zod"}, planner.Op{Kind: planner.OpRemove, Package: "zod"}, true},
		{[]string{"replace", "zod", "valibot", "1"}, planner.Op{Kind: planner.OpReplace, Package: "zod", With: "valibot", Spec: "1"}, true},
		{[]string{"align", "zod"}, planner.Op{Kind: planner.OpAlign, Package: "zod"}, true},
		{[]string{"remove", "zod", "x"}, planner.Op{}, false},
		{[]string{"replace", "zod"}, planner.Op{}, false},
		{[]string{"upgrade", "zod"}, planner.Op{}, false},
		{[]string{"update"}, planner.Op{}, false},
	}
	for _, tt := range tests {
		got, ok := parseOp(tt.args)
		if ok != tt.ok || (ok && (got.Kind != tt.want.Kind || got.Package != tt.want.Package || got.Spec != tt.want.Spec || got.With != tt.want.With)) {
			t.Errorf("parseOp(%v) = %+v, %v", tt.args, got, ok)
		}
	}
}

func TestPlanUsageErrors(t *testing.T) {
	for _, args := range [][]string{{}, {"update", "-rf"}, {"frobnicate", "zod"}} {
		var out, errOut bytes.Buffer
		if code := Run(append([]string{"plan"}, args...), &out, &errOut); code != exitUsage {
			t.Errorf("plan %v: exit %d, stderr %s", args, code, errOut.String())
		}
	}
}

func TestPlanNotDeclared(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run([]string{"plan", "remove", "js-tokens", "-no-code", "-dir", "../lockfile/pnpm/testdata/workspace"}, &out, &errOut)
	if code != exitProblems || !strings.Contains(errOut.String(), "no workspace declares") {
		t.Errorf("exit %d, stderr %s", code, errOut.String())
	}
}
