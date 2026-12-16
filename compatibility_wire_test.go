package skriveri_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/laraveltest"
)

// TestWireCompatibility runs unchanged on the baseline and the candidate.
// Compare decoded JSON so whitespace and object key order are immaterial.
func TestWireCompatibility(t *testing.T) {
	cli := newSite(t)
	cli.TravelTo(day)
	post := dated(cli, t, "hello", "Hello", "", day, map[string]any{"content": "*Hello*"})
	entry := decode[map[string]any](t, cli.Command("skriveri:entry blog hello --json").AssertSuccessful())
	if entry["id"] != post.ID {
		t.Fatal("CLI returned a different entry")
	}
	entry["id"] = "<id>"
	for _, k := range []string{"created_at", "updated_at"} {
		if _, err := time.Parse(time.RFC3339, fmt.Sprint(entry[k])); err != nil {
			t.Fatal(err)
		}
		entry[k] = "<timestamp>"
	}
	if v, present := entry["version"]; present {
		if s, ok := v.(string); !ok || s == "" {
			t.Fatal("expected a non-empty version token")
		}
		entry["version"] = "<opaque>"
	}
	site := contentSite(t, false)
	site.TravelTo(day)
	dated(site, t, "hello", "Hello", "", day, map[string]any{"content": "*Hello*", "summary": "Hidden"})
	api := site.WithHeader("X-Roles", "reader")
	data := map[string]any{
		"cli_entry":       entry,
		"cli_collections": decode[any](t, cli.Command("skriveri:collections --json").AssertSuccessful()),
		"cli_missing":     decode[any](t, cli.Command("skriveri:entries news --json").AssertExitCode(1)),
		"cli_invalid":     decode[any](t, cli.Command("skriveri:entries blog --status=live --json").AssertExitCode(2)),
		"http_list":       json.RawMessage(api.Get(apiBlog).AssertOK().Body),
		"http_entry":      json.RawMessage(api.Get(apiBlog + "/hello").AssertOK().Body),
		"http_missing":    json.RawMessage(api.Get(apiBlog + "/missing").AssertNotFound().Body),
		"http_invalid":    json.RawMessage(api.Get(apiBlog + "?page=0").AssertBadRequest().Body),
	}
	for _, readOnly := range []bool{false, true} {
		s := newSite(t, mcpOn, laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": strconv.FormatBool(readOnly)}))
		httpCatalog := wireDiscovery(t, readOnly, &sdk.StreamableClientTransport{
			Endpoint: "http://localhost/skriveri/mcp", HTTPClient: &http.Client{Transport: bearer{laravelTransport{s.Client}}}, DisableStandaloneSSE: true,
		})
		cmd := exec.Command(os.Args[0], "-test.run=^TestMCPCommandHelperProcess$", "-test.count=1")
		writable := ""
		if !readOnly {
			writable = "1"
		}
		cmd.Env = append(os.Environ(), stdioHelperDir+"="+s.dir, stdioHelperWritable+"="+writable, stdioHelperDatabase+"=")
		stdioCatalog := wireDiscovery(t, readOnly, &sdk.CommandTransport{Command: cmd})
		if !reflect.DeepEqual(httpCatalog, stdioCatalog) {
			t.Fatalf("MCP discovery differs by transport (read-only %t)", readOnly)
		}
		key := "mcp_writable"
		if readOnly {
			key = "mcp_read_only"
		}
		data[key] = httpCatalog
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var canonical any
	if err := json.Unmarshal(raw, &canonical); err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(canonical, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const file = "scripts/compat-wire/candidate.json"
	if os.Getenv("SKRIVERI_TEST_RECORD_WIRE") == "1" {
		if err := os.WriteFile(file, append(got, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, bytes.TrimSpace(want)) {
		t.Fatalf("wire contract changed, see scripts/compat-wire/README.md\n%s", got)
	}
}

func wireDiscovery(t *testing.T, readOnly bool, tr sdk.Transport) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "compatibility", Version: "1"}, nil)
	cs, err := client.Connect(ctx, tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools := map[string]string{}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		schema, err := json.Marshal([]any{tool.InputSchema, tool.OutputSchema})
		if err != nil {
			t.Fatal(err)
		}
		tools[tool.Name] = fmt.Sprintf("%x", sha256.Sum256(schema))
	}
	if _, ok := tools["create_entry"]; ok == readOnly {
		t.Fatalf("unexpected create_entry discovery for readOnly=%t", readOnly)
	}
	if readOnly {
		if _, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "create_entry", Arguments: map[string]any{}}); err == nil {
			t.Fatal("read-only session recognized a write tool")
		}
	}
	resources := map[string]string{}
	for r, err := range cs.Resources(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		resources[r.URI] = r.MIMEType
	}
	templates := map[string]string{}
	for r, err := range cs.ResourceTemplates(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		templates[r.URITemplate] = r.MIMEType
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "get_collection", Arguments: map[string]any{"collection": "news"}})
	if err != nil || !res.IsError {
		t.Fatalf("missing collection error: %v, %v", res, err)
	}
	return map[string]any{"tools": tools, "resources": resources, "templates": templates, "missing_collection": res.StructuredContent}
}
