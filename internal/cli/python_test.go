package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fabenejr/deplens/internal/ecosystem/python"
)

const pythonDir = "../lockfile/uv/testdata/workspace"

func TestPythonCommands(t *testing.T) {
	for _, tt := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"why", "Socksio"}, 0, "fixture-web → fixture-core [prod] → httpx@0.29.0 [optional] → socksio@1.0.0 [optional]"},
		{[]string{"drift", "-check"}, 1, "typing-extensions"},
		{[]string{"dupes"}, 0, "An environment holds one version"},
		{[]string{"peers"}, exitUsage, "not available for Python projects"},
		{[]string{"refs", "httpx"}, exitUsage, "not available for Python projects"},
		{[]string{"undeclared"}, exitUsage, "not available for Python projects"},
		{[]string{"scan"}, exitUsage, "not available for Python projects"},
		{[]string{"plan", "update", "httpx"}, exitUsage, "not available for Python projects"},
		{[]string{"explain", "httpx", "1.0"}, exitUsage, "not available for Python projects"},
	} {
		args := append([]string{tt.args[0], "-dir", pythonDir}, tt.args[1:]...)
		if tt.args[0] == "scan" {
			args = []string{"scan", "-ecosystem", "python", pythonDir}
		}
		code, stdout, stderr := run(args...)
		if code != tt.code || !strings.Contains(stdout+stderr, tt.out) {
			t.Errorf("%v: code=%d out=%q", tt.args, code, stdout+stderr)
		}
	}
}

func TestPythonMCPTools(t *testing.T) {
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := newMCPServer(pythonDir, python.Ecosystem{}, "osv").Connect(ctx, serverSide, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	if got := strings.Join(names, ","); got != "check_problems,why" {
		t.Fatalf("tools: %s", got)
	}
	for tool, args := range map[string]map[string]any{
		"why":            {"package": "PyYAML"},
		"check_problems": {"kind": "drift"},
	} {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil || res.IsError {
			t.Errorf("%s: %v %+v", tool, err, res)
		}
	}
}
