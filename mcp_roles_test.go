package skriveri_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// mcpRoleSite is a site with the test roles whose MCP route acts with a
// role.
func mcpRoleSite(t *testing.T, role string, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeFile(t, dir, "roles.yaml", testRoles)
	client, cms := newCMS(t, dir, nil, append([]laraveltest.Option{
		local, mcpOn, laraveltest.FakeDisk("public"),
		laraveltest.Env(map[string]string{"SKRIVERI_MCP_ROLE": role}),
	}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// callTool calls a tool over the MCP route and returns its result.
func mcpCall(t *testing.T, s *site, name string, args map[string]any) (structured map[string]any, isError bool) {
	t.Helper()
	msg, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := rpc(s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, string(msg)).AssertOK()
	var call struct {
		Result struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(res.Body), &call); err != nil {
		t.Fatalf("%s answered %s: %v", name, res.Body, err)
	}

	return call.Result.StructuredContent, call.Result.IsError
}

func TestTheMCPRoleLimitsAgentsOverHTTP(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := mcpRoleSite(t, "reader", driver...)
		s.post(t, "hello", "Hello", content.StatusPublished)
		s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})

		got, isErr := mcpCall(t, s, "list_collections", map[string]any{})
		if isErr {
			t.Fatalf("list_collections failed: %v", got)
		}
		cols := got["collections"].([]any)
		if len(cols) != 1 || cols[0].(map[string]any)["handle"] != "pages" {
			t.Fatalf("list_collections = %v, want pages only", cols)
		}

		for _, tc := range []struct {
			tool       string
			args       map[string]any
			permission string
		}{
			{"list_entries", map[string]any{"collection": "blog"}, "view blog entries"},
			{"get_collection", map[string]any{"collection": "blog"}, "view blog entries"},
			{"create_entry", map[string]any{"collection": "pages", "slug": "new", "data": map[string]any{"title": "New"}}, "create pages entries"},
			{"content_problems", map[string]any{}, "view problems"},
			{"list_assets", map[string]any{}, "view assets"},
			{"upload_asset", map[string]any{"name": "a.txt", "content": "YQ=="}, "upload assets"},
		} {
			got, isErr := mcpCall(t, s, tc.tool, tc.args)
			if !isErr || got["code"] != "forbidden" || got["permission"] != tc.permission {
				t.Errorf("%s: got %v, want forbidden for %q", tc.tool, got, tc.permission)
				continue
			}
			if msg, _ := got["message"].(string); !strings.Contains(msg, `you need the "`+tc.permission+`" permission`) {
				t.Errorf("%s: message %q", tc.tool, msg)
			}
		}
		got, isErr = mcpCall(t, s, "list_entries", map[string]any{"collection": "pages"})
		if isErr || got["total"] != float64(1) {
			t.Fatalf("list_entries pages: %v", got)
		}
	})
}

// The role and the read-only switch compose: read-only removes the write
// tools, and the role narrows what is left.
func TestTheMCPRoleComposesWithReadOnly(t *testing.T) {
	t.Parallel()
	s := mcpRoleSite(t, "editor", laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))
	res := rpc(s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`).AssertOK()
	if strings.Contains(res.Body, `"name":"create_entry"`) || !strings.Contains(res.Body, `"name":"list_entries"`) {
		t.Fatalf("read-only served %s", res.Body)
	}
	got, isErr := mcpCall(t, s, "content_problems", map[string]any{})
	if !isErr || got["code"] != "forbidden" {
		t.Fatalf("content_problems: %v", got)
	}
	got, isErr = mcpCall(t, s, "list_entries", map[string]any{"collection": "blog"})
	if isErr {
		t.Fatalf("list_entries: %v", got)
	}
}

// An editor without publish may create drafts through MCP but not publish.
func TestTheMCPRoleHoldsAgentsToThePublishRule(t *testing.T) {
	t.Parallel()
	s := mcpRoleSite(t, "editor")

	got, isErr := mcpCall(t, s, "create_entry", map[string]any{"collection": "blog", "slug": "draft", "data": map[string]any{"title": "Draft"}})
	if isErr {
		t.Fatalf("a draft: %v", got)
	}
	got, isErr = mcpCall(t, s, "create_entry", map[string]any{"collection": "blog", "slug": "live", "status": "published", "data": map[string]any{"title": "Live"}})
	if !isErr || got["code"] != "forbidden" || got["permission"] != "publish blog entries" {
		t.Fatalf("publishing: %v", got)
	}
}

func TestTheMCPRoleLimitsAgentsOverStdio(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	writeFile(t, s.dir, "roles.yaml", testRoles)
	s.post(t, "hello", "Hello", "")
	ctx := context.Background()

	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPCommandHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), stdioHelperDir+"="+s.dir, stdioHelperRole+"=reader")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "list_entries", Arguments: map[string]any{"collection": "blog"}})
	if err != nil || !res.IsError {
		t.Fatalf("got %v, %v\n%s", res, err, stderr.String())
	}
	if got := res.StructuredContent.(map[string]any); got["code"] != "forbidden" || got["permission"] != "view blog entries" {
		t.Fatalf("got %v", got)
	}
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "list_collections"})
	if err != nil || res.IsError {
		t.Fatalf("got %v, %v", res, err)
	}
	if text := res.Content[0].(*sdk.TextContent).Text; strings.Contains(text, `"blog"`) || !strings.Contains(text, `"pages"`) {
		t.Fatalf("list_collections: %s", text)
	}
	if err := cs.Close(); err != nil {
		t.Fatalf("closing: %v\n%s", err, stderr.String())
	}
	if !cmd.ProcessState.Success() {
		t.Fatalf("the command failed:\n%s", stderr.String())
	}
}

// Without a role, MCP is not restricted, even with roles defined.
func TestWithoutAnMCPRoleAgentsAreUnrestricted(t *testing.T) {
	t.Parallel()
	s := mcpRoleSite(t, "")
	got, isErr := mcpCall(t, s, "content_problems", map[string]any{})
	if isErr {
		t.Fatalf("content_problems: %v", got)
	}
}
