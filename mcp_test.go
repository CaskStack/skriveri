package skriveri_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
)

// mcpCall calls a tool over the MCP route and returns its result.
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

// mcpToken is a token long enough for the MCP route.
const mcpToken = "0123456789abcdef0123456789abcdef"

// mcpOn turns the MCP route on with mcpToken.
var mcpOn = laraveltest.Env(map[string]string{
	"SKRIVERI_MCP_ENABLED": "true",
	"SKRIVERI_MCP_TOKEN":   mcpToken,
})

// rpc posts a JSON-RPC message to the MCP route, as curl would.
func rpc(c *laraveltest.Client, token string, msg string) *webtest.Response {
	if token != "" {
		c = c.WithHeader("Authorization", "Bearer "+token)
	}

	return c.WithHeader("Accept", "application/json, text/event-stream").
		PostBody("/skriveri/mcp", "application/json", []byte(msg))
}

const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}`

func TestTheMCPRouteIsOffByDefault(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	rpc(s.Client, mcpToken, initialize).AssertNotFound()
}

func TestTheMCPRouteNeedsTheToken(t *testing.T) {
	t.Parallel()
	s := newSite(t, mcpOn)

	for _, header := range []string{"", "Bearer", "Bearer wrong", "Basic " + mcpToken, "Bearer " + mcpToken + "x"} {
		c := s.Client
		if header != "" {
			c = c.WithHeader("Authorization", header)
		}
		res := c.WithHeader("Accept", "application/json, text/event-stream").
			PostBody("/skriveri/mcp", "application/json", []byte(initialize)).
			AssertUnauthorized()
		if got := res.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, "Bearer") {
			t.Errorf("Authorization %q: WWW-Authenticate = %q", header, got)
		}
		if strings.Contains(res.Body, "serverInfo") {
			t.Errorf("Authorization %q reached the server: %s", header, res.Body)
		}
	}
}

func TestTheMCPRouteServesAnAgentWithTheToken(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn)...)
		s.post(t, "hello", "Hello", "")

		res := rpc(s.Client, mcpToken, initialize).AssertOK()
		var init struct {
			Result struct {
				ServerInfo   struct{ Name string } `json:"serverInfo"`
				Instructions string                `json:"instructions"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(res.Body), &init); err != nil || init.Result.ServerInfo.Name != "skriveri" || init.Result.Instructions == "" {
			t.Fatalf("initialize answered %s (%v)", res.Body, err)
		}
		if res.Header.Get("Mcp-Session-Id") != "" {
			t.Fatal("the stateless server started a session")
		}

		res = rpc(s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_entries","arguments":{"collection":"blog"}}}`).AssertOK()
		var call struct {
			Result struct {
				IsError           bool `json:"isError"`
				StructuredContent struct {
					Total   int `json:"total"`
					Entries []struct {
						Slug string `json:"slug"`
					} `json:"entries"`
				} `json:"structuredContent"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(res.Body), &call); err != nil || call.Result.IsError || call.Result.StructuredContent.Total != 1 || call.Result.StructuredContent.Entries[0].Slug != "hello" {
			t.Fatalf("tools/call answered %s (%v)", res.Body, err)
		}
	})
}

// laravelTransport sends an HTTP client's requests to a test application.
type laravelTransport struct{ c *laraveltest.Client }

func (tr laravelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res := tr.c.Do(r)

	return &http.Response{
		StatusCode: res.Status,
		Header:     res.Header,
		Body:       io.NopCloser(strings.NewReader(res.Body)),
		Request:    r,
	}, nil
}

// bearer adds the token to every request.
type bearer struct{ next http.RoundTripper }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+mcpToken)

	return b.next.RoundTrip(r)
}

func TestAnMCPClientWorksOverHTTP(t *testing.T) {
	t.Parallel()
	s := newSite(t, mcpOn, laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true", "SKRIVERI_MCP_PATH": "agents/"}))
	ctx := context.Background()

	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:             "http://localhost/agents",
		HTTPClient:           &http.Client{Transport: bearer{laravelTransport{s.Client}}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "create_entry" || tool.Name == "update_entry" || tool.Name == "delete_entry" {
			t.Errorf("SKRIVERI_MCP_READONLY left %s in", tool.Name)
		}
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "get_collection", Arguments: map[string]any{"collection": "pages"}})
	if err != nil || res.IsError {
		t.Fatalf("got %v, %v", res, err)
	}
	if got := s.cms.Config().MCPPath; got != "/agents" {
		t.Fatalf("MCPPath = %q", got)
	}
}

func TestTheMCPRouteNeedsALongToken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"SKRIVERI_MCP_ENABLED": "true"}, "SKRIVERI_MCP_TOKEN is empty"},
		{map[string]string{"SKRIVERI_MCP_ENABLED": "true", "SKRIVERI_MCP_TOKEN": "short"}, "shorter than the 32 the MCP server's HTTP route requires"},
		{map[string]string{"SKRIVERI_MCP_ENABLED": "true", "SKRIVERI_MCP_TOKEN": mcpToken, "SKRIVERI_MCP_PATH": "/"}, "SKRIVERI_MCP_PATH"},
		{map[string]string{"SKRIVERI_MCP_ENABLED": "true", "SKRIVERI_MCP_TOKEN": mcpToken, "SKRIVERI_MCP_PATH": "/cp"}, "both answer at /cp"},
	} {
		tc.env["SKRIVERI_CONTENT_PATH"] = t.TempDir()
		_, err := laravel.New(laravel.Options{
			Config:   laraveltest.Config(),
			Env:      config.NewEnv(tc.env),
			Packages: []laravel.Package{skriveri.New()},
		})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("env %v: got %v, want an error containing %q", tc.env, err, tc.want)
		}
		// The framework names the package; Skriveri says what to fix, once.
		if err != nil && strings.Count(err.Error(), "skriveri:") != 1 {
			t.Errorf("env %v: the error repeats itself: %v", tc.env, err)
		}
	}
	// Without the route, the token is not needed.
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"SKRIVERI_CONTENT_PATH": t.TempDir()}),
		Packages: []laravel.Package{skriveri.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
}

// stdioHelperDir names the environment variable that makes
// TestMCPCommandHelperProcess run the skriveri:mcp command on this
// process's standard input and output, with content in that directory.
const stdioHelperDir = "SKRIVERI_TEST_MCP_STDIO_DIR"

// stdioHelperDatabase names the environment variable that gives
// TestMCPCommandHelperProcess the database driver, with the database at
// that URL.
const stdioHelperDatabase = "SKRIVERI_TEST_MCP_STDIO_DATABASE"

// stdioHelperWritable names the environment variable that makes
// TestMCPCommandHelperProcess serve the tools that change content too.
const stdioHelperWritable = "SKRIVERI_TEST_MCP_STDIO_WRITABLE"

// TestMCPCommandHelperProcess is the agent's side of
// TestTheMCPCommandServesOverStdio, which runs this test binary as the
// command an MCP client launches.
func TestMCPCommandHelperProcess(t *testing.T) {
	dir := os.Getenv(stdioHelperDir)
	if dir == "" {
		t.Skip("run by TestTheMCPCommandServesOverStdio")
	}
	var with []laraveltest.Option
	if url := os.Getenv(stdioHelperDatabase); url != "" {
		with = append(with, withSQLite, laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "DATABASE_URL": url}))
	}
	client, _ := newCMS(t, dir, nil, with...)
	flags := "skriveri:mcp --read-only"
	if os.Getenv(stdioHelperWritable) != "" {
		flags = "skriveri:mcp"
	}
	res := client.Command(flags).AssertSuccessful()
	if _, err := os.Stat(dir); err != nil {
		// The content directory is missing: the command warns on its
		// standard error, and prints nothing else.
		res.AssertOutputMissing("not found").
			AssertErrorOutputContains("skriveri: warning: the content directory was not found at " + dir)
		if n := strings.Count(strings.TrimSpace(res.Stderr), "\n"); n != 0 {
			t.Errorf("the warning is %d lines, want 1:\n%s", n+1, res.Stderr)
		}
		return
	}
	res.AssertNoOutput()
}

// A server started where there is no content directory, as from the wrong
// directory, warns on standard error, never on standard output, still
// speaks MCP, and creates no directory.
func TestTheMCPCommandWarnsWhenTheContentDirectoryIsMissing(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "content")
	ctx := context.Background()

	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPCommandHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), stdioHelperDir+"="+dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "content_problems"})
	if err != nil || res.IsError {
		t.Fatalf("got %v, %v\n%s", res, err, stderr.String())
	}
	if text := res.Content[0].(*sdk.TextContent).Text; !strings.Contains(text, `"kind": "missing"`) {
		t.Fatalf("got %s", text)
	}
	if err := cs.Close(); err != nil {
		t.Fatalf("closing: %v\n%s", err, stderr.String())
	}
	if !cmd.ProcessState.Success() {
		t.Fatalf("the command failed:\n%s", stderr.String())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the content directory was created: %v", err)
	}
}

func TestTheMCPCommandServesOverStdio(t *testing.T) {
	t.Parallel()
	t.Run("flatfile", func(t *testing.T) {
		t.Parallel()
		s := newSite(t)
		testMCPOverStdio(t, s, nil)
	})
	// The command's context carries the application, so the database
	// driver can query from inside the server's tool calls.
	t.Run("database", func(t *testing.T) {
		t.Parallel()
		url := "sqlite://" + filepath.Join(t.TempDir(), "app.sqlite")
		s := newSite(t, withSQLite, laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "DATABASE_URL": url}))
		s.Command("migrate --force").AssertSuccessful()
		testMCPOverStdio(t, s, []string{stdioHelperDatabase + "=" + url})
	})
}

func testMCPOverStdio(t *testing.T, s *site, env []string) {
	t.Helper()
	s.post(t, "hello", "Hello", "")
	ctx := context.Background()

	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPCommandHelperProcess$", "-test.count=1")
	cmd.Env = append(append(os.Environ(), stdioHelperDir+"="+s.dir), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("listing tools: %v\n%s", err, stderr.String())
	}
	if len(tools.Tools) != 25 {
		t.Errorf("--read-only served %d tools, want 25 (list_asset_references, list_deleted_entries, get_term, get_working_copy, get_structure, get_page_tree, list_navigations, get_navigation, list_assets, list_taxonomies, list_terms, list_globals, get_global, list_revisions, get_revision, and the forms tools that only read are read-only)", len(tools.Tools))
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "list_entries", Arguments: map[string]any{"collection": "blog"}})
	if err != nil || res.IsError {
		t.Fatalf("got %v, %v\n%s", res, err, stderr.String())
	}
	if text := res.Content[0].(*sdk.TextContent).Text; !strings.Contains(text, `"slug": "hello"`) {
		t.Fatalf("got %s", text)
	}
	if err := cs.Close(); err != nil {
		t.Fatalf("closing: %v\n%s", err, stderr.String())
	}
	if !cmd.ProcessState.Success() {
		t.Fatalf("the command failed:\n%s", stderr.String())
	}
}

func TestTheMCPRouteIsRateLimited(t *testing.T) {
	t.Parallel()
	s := newSite(t, mcpOn, laraveltest.Env(map[string]string{"SKRIVERI_MCP_RATE_LIMIT": "2"}))

	rpc(s.Client, mcpToken, initialize).AssertOK()
	rpc(s.Client, "wrong-token-is-counted-too-0123456789", initialize).AssertUnauthorized()
	rpc(s.Client, mcpToken, initialize).AssertStatus(http.StatusTooManyRequests)
}

// A read-only server loads content without writing to it, so a file that
// lacks an id is left as it is; a server that may write assigns the id.
func TestAReadOnlyMCPCommandLeavesContentFilesAlone(t *testing.T) {
	t.Parallel()
	const file = "---\ntitle: By hand\n---\n\nHello.\n"
	for _, tc := range []struct {
		flags    string
		rewrites bool
	}{{"skriveri:mcp --read-only", false}, {"skriveri:mcp", true}} {
		t.Run(tc.flags, func(t *testing.T) {
			t.Parallel()
			s := newSite(t)
			path := filepath.Join(s.dir, "collections", "blog", "by-hand.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
				t.Fatal(err)
			}
			s.Command(tc.flags).AssertSuccessful()
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if rewritten := string(got) != file; rewritten != tc.rewrites {
				t.Errorf("file rewritten = %v, want %v:\n%s", rewritten, tc.rewrites, got)
			}
		})
	}
}
