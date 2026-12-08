package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fabenejr/deplens/internal/ecosystem/node"
)

func TestMCPTools(t *testing.T) {
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := newMCPServer("../../testdata/does-not-exist", node.Ecosystem{}).Connect(ctx, serverSide, nil); err != nil {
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
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	if got := strings.Join(names, ","); got != "check_problems,explain_upgrade,find_references,why" {
		t.Fatalf("tools: %s", got)
	}

	// A value that looks like a flag must not become one.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "why", Arguments: map[string]any{"package": "react", "version": "-dir=/"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return
	}
	t.Fatalf("expected an error: %+v", res)
}
