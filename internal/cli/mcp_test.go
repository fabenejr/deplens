package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fabenejr/deplens/internal/ecosystem/node"
	"github.com/fabenejr/deplens/internal/ecosystem/rust"
)

func TestMCPTools(t *testing.T) {
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := newMCPServer("../../testdata/does-not-exist", node.Ecosystem{}, "osv").Connect(ctx, serverSide, nil); err != nil {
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

func TestMCPRust(t *testing.T) {
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := newMCPServer("../lockfile/cargo/testdata/workspace", rust.Ecosystem{}, "osv").Connect(ctx, serverSide, nil); err != nil {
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
	for _, call := range []struct {
		tool, want string
		args       map[string]any
	}{
		{"why", `"log@0.3.9"`, map[string]any{"package": "log", "version": "0.3.9"}},
		{"check_problems", `"0.4.22"`, map[string]any{"kind": "drift"}},
		{"check_problems", "not available for Rust projects", map[string]any{"kind": "peers"}},
	} {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: call.tool, Arguments: call.args})
		if err != nil {
			t.Fatal(err)
		}
		got := res.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(got, call.want) {
			t.Errorf("%s %v: %q is not in %s", call.tool, call.args, call.want, got)
		}
	}
}

func TestMCPVulnSourceOff(t *testing.T) {
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err := newMCPServer("../lockfile/cargo/testdata/workspace", rust.Ecosystem{}, "off").Connect(ctx, serverSide, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "check_problems", Arguments: map[string]any{"kind": "vulnerable"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Content[0].(*mcp.TextContent).Text; !res.IsError || !strings.Contains(got, "off") {
		t.Fatalf("lookup was not off: %s", got)
	}
}
