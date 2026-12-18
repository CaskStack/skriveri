package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// agent is an MCP client session connected to a server for a test
// application whose content holds the blog and pages collections.
type agent struct {
	t   *testing.T
	ctx context.Context
	cs  *sdk.ClientSession
	cms *skriveri.CMS
}

// newCMS builds an application whose content directory holds the blog
// (dated, with every built-in field type) and pages collections.
func newCMS(t *testing.T, with ...laraveltest.Option) (*skriveri.CMS, context.Context) {
	t.Helper()

	return newCMSIn(t, t.TempDir(), with...)
}

// newCMSIn is newCMS with the content directory dir, which may already
// hold content files.
func newCMSIn(t *testing.T, dir string, with ...laraveltest.Option) (*skriveri.CMS, context.Context) {
	t.Helper()
	for _, bp := range []*content.Blueprint{storagetest.BlogBlueprint(), storagetest.PageBlueprint()} {
		if err := content.SaveBlueprint(filepath.Join(dir, "blueprints", bp.Handle+".yaml"), bp); err != nil {
			t.Fatal(err)
		}
	}
	for _, col := range []*content.Collection{
		{Handle: "blog", Title: "Blog", Dated: true, Route: "/blog/{slug}"},
		{Handle: "pages", Title: "Pages", Blueprint: "page"},
	} {
		if err := content.SaveCollection(filepath.Join(dir, "collections", col.Handle+".yaml"), col); err != nil {
			t.Fatal(err)
		}
	}
	cms := skriveri.New()
	t.Cleanup(func() {
		if err := cms.Close(); err != nil {
			t.Errorf("closing the CMS: %v", err)
		}
	})
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cms}}, append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
	})}, with...)...)

	return cms, client.Context()
}

// connect returns a client session with a server for a new test
// application, over an in-memory transport.
func connect(t *testing.T, opts mcp.Options) *agent {
	t.Helper()
	cms, ctx := newCMS(t)

	return connectTo(t, cms, ctx, opts)
}

// connectTo returns a client session with a server for cms, over an
// in-memory transport.
func connectTo(t *testing.T, cms *skriveri.CMS, ctx context.Context, opts mcp.Options) *agent {
	t.Helper()
	server := mcp.NewServer(cms.MCPService(), opts)
	serverSide, clientSide := sdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})

	return &agent{t: t, ctx: ctx, cs: cs, cms: cms}
}

// call calls a tool and returns its result and structured content,
// decoded from JSON as a client would see it.
func (a *agent) call(name string, args any) (*sdk.CallToolResult, map[string]any) {
	a.t.Helper()
	res, err := a.cs.CallTool(a.ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		a.t.Fatalf("calling %s: %v", name, err)
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		a.t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		a.t.Fatalf("%s's structured content is not an object: %s", name, b)
	}
	if len(res.Content) != 1 {
		a.t.Fatalf("%s returned %d content blocks, want 1 text block", name, len(res.Content))
	}
	if _, ok := res.Content[0].(*sdk.TextContent); !ok {
		a.t.Fatalf("%s returned %T, want text", name, res.Content[0])
	}

	return res, out
}

// ok calls a tool that must succeed.
func (a *agent) ok(name string, args any) map[string]any {
	a.t.Helper()
	res, out := a.call(name, args)
	if res.IsError {
		a.t.Fatalf("%s failed: %s", name, text(res))
	}

	return out
}

// fail calls a tool that must fail with the given code.
func (a *agent) fail(name string, args any, code string) map[string]any {
	a.t.Helper()
	res, out := a.call(name, args)
	if !res.IsError {
		a.t.Fatalf("%s succeeded, want error %s: %s", name, code, text(res))
	}
	if out["code"] != code {
		a.t.Fatalf("%s failed with code %v, want %s: %s", name, out["code"], code, text(res))
	}
	if msg, _ := out["message"].(string); msg == "" {
		a.t.Fatalf("%s's error has no message: %v", name, out)
	}
	if !strings.Contains(text(res), code) {
		a.t.Fatalf("%s's error text does not name the code: %s", name, text(res))
	}

	return out
}

func text(res *sdk.CallToolResult) string {
	return res.Content[0].(*sdk.TextContent).Text
}

// fieldErr returns the error for field in a validation_failed payload.
func fieldErr(t *testing.T, out map[string]any, field string) map[string]any {
	t.Helper()
	list, _ := out["errors"].([]any)
	for _, item := range list {
		fe := item.(map[string]any)
		if fe["field"] == field {
			return fe
		}
	}
	t.Fatalf("no error for %q in %v", field, out["errors"])
	return nil
}

func toolNames(t *testing.T, a *agent) []string {
	t.Helper()
	res, err := a.cs.ListTools(a.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Description == "" {
			t.Errorf("tool %s has no description", tool.Name)
		}
		schema, _ := tool.InputSchema.(map[string]any)
		switch tool.Name {
		case "update_entry", "update_global", "patch_entry", "patch_global":
			required, _ := schema["required"].([]any)
			props, _ := schema["properties"].(map[string]any)
			if !slices.Contains(required, any("if_version")) || props["if_version"] == nil {
				t.Errorf("%s must require if_version: %v", tool.Name, schema)
			}
		}
		if schema["type"] != "object" {
			t.Errorf("tool %s's input schema is %v", tool.Name, tool.InputSchema)
		}
	}
	slices.Sort(names)

	return names
}

func TestTheServerListsItsToolsAndInstructions(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{Version: "test"})

	got := toolNames(t, a)
	want := []string{"asset_variant", "content_problems", "create_asset_folder", "create_entry", "delete_asset", "delete_asset_folder", "delete_entry", "delete_form", "delete_navigation", "delete_submission", "delete_term", "discard_working_copy", "end_preview", "get_collection", "get_entry", "get_form", "get_global", "get_navigation", "get_page_tree", "get_revision", "get_structure", "get_submission", "get_term", "get_working_copy", "list_asset_references", "list_assets", "list_collections", "list_deleted_entries", "list_entries", "list_form_field_types", "list_forms", "list_globals", "list_navigations", "list_revisions", "list_submissions", "list_taxonomies", "list_terms", "mark_submission", "move_asset", "move_page", "patch_entry", "patch_global", "preview_entry", "publish_working_copy", "redeliver_submission", "rename_term", "restore_revision", "save_form", "save_navigation", "save_page_tree", "save_structure", "save_term", "save_working_copy", "set_asset_metadata", "update_entry", "update_global", "upload_asset"}
	if !slices.Equal(got, want) {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	init := a.cs.InitializeResult()
	if init.ServerInfo.Name != "skriveri" || init.ServerInfo.Version != "test" {
		t.Fatalf("server info = %+v", init.ServerInfo)
	}
	for _, s := range []string{"list_collections", "get_collection", "drafts", "RFC 3339", "validation_failed", "upload_asset", "move_asset", "set_asset_metadata", "asset_variant", "asset_type_not_allowed", "list_globals", "list_navigations", "get_page_tree", "move_page", "save_page_tree", "get_structure", "save_structure", "get_working_copy", "save_working_copy", "publish_working_copy", "discard_working_copy", "update_global", "patch_entry", "patch_global", "invalid_patch", "if_version", "version_conflict", "preview_entry"} {
		if !strings.Contains(init.Instructions, s) {
			t.Errorf("instructions do not mention %q:\n%s", s, init.Instructions)
		}
	}
}

func TestReadOnlyLeavesOutTheWriteTools(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{ReadOnly: true})

	got := toolNames(t, a)
	want := []string{"content_problems", "get_collection", "get_entry", "get_form", "get_global", "get_navigation", "get_page_tree", "get_revision", "get_structure", "get_submission", "get_term", "get_working_copy", "list_asset_references", "list_assets", "list_collections", "list_deleted_entries", "list_entries", "list_form_field_types", "list_forms", "list_globals", "list_navigations", "list_revisions", "list_submissions", "list_taxonomies", "list_terms"}
	if !slices.Equal(got, want) {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	if !strings.Contains(a.cs.InitializeResult().Instructions, "read-only") {
		t.Fatal("the instructions do not say the server is read-only")
	}
	res, err := a.cs.CallTool(a.ctx, &sdk.CallToolParams{Name: "create_entry", Arguments: map[string]any{"collection": "blog", "data": map[string]any{"title": "Hi"}}})
	if err == nil && !res.IsError {
		t.Fatal("create_entry worked on a read-only server")
	}
}

// The agents guide must name every tool a read-only server leaves out, and
// the version that get_entry returns.
func TestAgentsDocListsTheReadOnlyOmissionsAndTheEntryVersion(t *testing.T) {
	t.Parallel()
	full := toolNames(t, connect(t, mcp.Options{}))
	readOnly := toolNames(t, connect(t, mcp.Options{ReadOnly: true}))

	raw, err := os.ReadFile(filepath.Join("..", "docs", "agents.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	const start = "leaves out `create_entry`"
	i := strings.Index(doc, start)
	if i < 0 {
		t.Fatalf("docs/agents.md does not list the tools a read-only server leaves out")
	}
	end := strings.Index(doc[i:], "altogether")
	if end < 0 {
		t.Fatalf("docs/agents.md does not end the read-only list with \"altogether\"")
	}
	omitted := doc[i : i+end]
	for _, name := range full {
		if slices.Contains(readOnly, name) {
			continue
		}
		if !strings.Contains(omitted, "`"+name+"`") {
			t.Errorf("docs/agents.md read-only list omits %s, which a read-only server leaves out", name)
		}
	}

	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "| `get_entry` |") && !strings.Contains(line, " version,") {
			t.Errorf("docs/agents.md get_entry row does not name version: %s", line)
		}
	}
}

func TestCollections(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})

	out := a.ok("list_collections", nil)
	cols := out["collections"].([]any)
	if len(cols) != 2 {
		t.Fatalf("collections = %v", cols)
	}
	blog := cols[0].(map[string]any)
	if blog["handle"] != "blog" || blog["title"] != "Blog" || blog["dated"] != true || blog["route"] != "/blog/{slug}" || blog["count"] != float64(0) {
		t.Fatalf("blog = %v", blog)
	}

	out = a.ok("get_collection", map[string]any{"collection": "blog"})
	col := out["collection"].(map[string]any)
	if col["handle"] != "blog" || col["blueprint"] != "blog" {
		t.Fatalf("collection = %v", col)
	}
	if order := col["default_order"].([]any); len(order) != 1 || order[0].(map[string]any)["field"] != "date" || order[0].(map[string]any)["dir"] != "desc" {
		t.Fatalf("default order = %v", col["default_order"])
	}
	fields := out["blueprint"].(map[string]any)["fields"].([]any)
	title := fields[0].(map[string]any)
	if title["handle"] != "title" || title["type"] != "text" || title["required"] != true || title["config"].(map[string]any)["max_length"] != float64(200) {
		t.Fatalf("title field = %v", title)
	}
	for _, f := range fields {
		f := f.(map[string]any)
		if f["handle"] == "category" {
			opts := f["config"].(map[string]any)["options"].([]any)
			if len(opts) != 2 || opts[0].(map[string]any)["value"] != "news" {
				t.Fatalf("category options = %v", opts)
			}
		}
	}
	schema := out["schema"].(map[string]any)
	if schema["type"] != "object" || schema["properties"].(map[string]any)["title"] == nil || !slices.Contains(schema["required"].([]any), any("title")) {
		t.Fatalf("schema = %v", schema)
	}

	missing := a.fail("get_collection", map[string]any{"collection": "news"}, mcp.CodeCollectionNotFound)
	if got := missing["collections"].([]any); len(got) != 2 || got[0] != "blog" || got[1] != "pages" {
		t.Fatalf("collections = %v", got)
	}
	if !strings.Contains(missing["message"].(string), "blog, pages") {
		t.Fatalf("message = %v", missing["message"])
	}
}

func TestAnAgentWritesAndReadsEntries(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})

	// An invalid entry fails with every problem, field by field.
	res, out := a.call("create_entry", map[string]any{
		"collection": "blog",
		"slug":       "hello-world",
		"data":       map[string]any{"views": "many", "category": "gossip", "colour": "red"},
	})
	if !res.IsError || out["code"] != mcp.CodeValidationFailed || out["collection"] != "blog" || out["blueprint"] != "blog" {
		t.Fatalf("got %v", out)
	}
	if fe := fieldErr(t, out, "title"); fe["rule"] != "required" || fe["message"] == "" {
		t.Fatalf("title error = %v", fe)
	}
	if fe := fieldErr(t, out, "views"); fe["rule"] != "type" {
		t.Fatalf("views error = %v", fe)
	}
	if fe := fieldErr(t, out, "category"); fe["rule"] != "options" || !strings.Contains(fe["message"].(string), "news") {
		t.Fatalf("category error = %v", fe)
	}
	fieldErr(t, out, "colour")
	for _, s := range []string{"title (rule required)", "views (rule type)", "category (rule options)"} {
		if !strings.Contains(text(res), s) {
			t.Errorf("the error text does not list %q:\n%s", s, text(res))
		}
	}

	// A bad date is a validation error on date.
	out = a.fail("create_entry", map[string]any{"collection": "blog", "date": "yesterday", "data": map[string]any{"title": "Hello"}}, mcp.CodeValidationFailed)
	if fe := fieldErr(t, out, "date"); !strings.Contains(fe["message"].(string), "RFC 3339") {
		t.Fatalf("date error = %v", fe)
	}

	// Fixed, it is created as a draft with a slug from its title.
	out = a.ok("create_entry", map[string]any{
		"collection": "blog",
		"date":       "2024-05-01",
		"data": map[string]any{
			"title": "Hello, World!", "views": 7, "category": "news", "tags": []string{"go"},
			"published_on": "2024-05-01", "summary": "",
		},
	})
	entry := out["entry"].(map[string]any)
	id, _ := entry["id"].(string)
	data := entry["data"].(map[string]any)
	if !content.ValidID(id) || entry["collection"] != "blog" || entry["slug"] != "hello-world" || entry["status"] != "draft" || entry["date"] != "2024-05-01T00:00:00Z" || entry["created_at"] == "" {
		t.Fatalf("entry = %v", entry)
	}
	if data["title"] != "Hello, World!" || data["views"] != float64(7) || data["published_on"] != "2024-05-01" || data["category"] != "news" {
		t.Fatalf("data = %v", data)
	}
	if _, ok := data["summary"]; ok {
		t.Fatalf("an empty value was stored: %v", data)
	}

	// The same title again takes a slug in use.
	out = a.fail("create_entry", map[string]any{"collection": "blog", "data": map[string]any{"title": "Hello world"}}, mcp.CodeSlugTaken)
	if out["slug"] != "hello-world" || out["id"] != id || out["collection"] != "blog" {
		t.Fatalf("got %v", out)
	}
	out = a.fail("create_entry", map[string]any{"collection": "blog", "data": map[string]any{"title": "!!!"}}, mcp.CodeInvalidArguments)
	if out["argument"] != "slug" {
		t.Fatalf("got %v", out)
	}
	a.fail("create_entry", map[string]any{"collection": "news", "data": map[string]any{"title": "Hi"}}, mcp.CodeCollectionNotFound)

	// An update changes only what it is given; null removes a field.
	out = a.ok("update_entry", map[string]any{
		"if_version": entry["version"],
		"id":         id,
		"status":     "published",
		"date":       "2024-06-01T10:30:00Z",
		"data":       map[string]any{"views": 8, "category": nil, "summary": "Short"},
	})
	entry = out["entry"].(map[string]any)
	data = entry["data"].(map[string]any)
	if entry["status"] != "published" || entry["slug"] != "hello-world" || entry["date"] != "2024-06-01T10:30:00Z" {
		t.Fatalf("entry = %v", entry)
	}
	if data["title"] != "Hello, World!" || data["views"] != float64(8) || data["summary"] != "Short" || data["published_on"] != "2024-05-01" || data["tags"].([]any)[0] != "go" {
		t.Fatalf("data = %v", data)
	}
	if _, ok := data["category"]; ok {
		t.Fatalf("category was not removed: %v", data)
	}
	out = a.ok("update_entry", map[string]any{"if_version": entry["version"], "id": id, "date": nil})
	if out["entry"].(map[string]any)["date"] != nil {
		t.Fatalf("the date was not removed: %v", out["entry"])
	}
	// Removing a required field fails, and leaves the entry as it was.
	out = a.fail("update_entry", map[string]any{"if_version": a.ok("get_entry", map[string]any{"id": id})["entry"].(map[string]any)["version"], "id": id, "data": map[string]any{"title": nil}}, mcp.CodeValidationFailed)
	if fe := fieldErr(t, out, "title"); fe["rule"] != "required" {
		t.Fatalf("title error = %v", fe)
	}
	a.fail("update_entry", map[string]any{"if_version": a.ok("get_entry", map[string]any{"id": id})["entry"].(map[string]any)["version"], "id": id}, mcp.CodeInvalidArguments)
	a.fail("update_entry", map[string]any{"if_version": "irrelevant", "id": "01HZY3N7Q8V9W0X1Y2Z3A4B5C6", "status": "draft"}, mcp.CodeEntryNotFound)

	// It reads back by ID, and by collection and slug.
	out = a.ok("get_entry", map[string]any{"id": id})
	if got := out["entry"].(map[string]any); got["id"] != id || got["data"].(map[string]any)["views"] != float64(8) {
		t.Fatalf("entry = %v", got)
	}
	out = a.ok("get_entry", map[string]any{"collection": "blog", "slug": "hello-world"})
	if out["entry"].(map[string]any)["id"] != id {
		t.Fatalf("entry = %v", out)
	}
	a.fail("get_entry", map[string]any{"collection": "blog", "slug": "nope"}, mcp.CodeEntryNotFound)
	a.fail("get_entry", map[string]any{"collection": "news", "slug": "nope"}, mcp.CodeCollectionNotFound)
	a.fail("get_entry", map[string]any{}, mcp.CodeInvalidArguments)

	// More entries to list.
	for _, e := range []map[string]any{
		{"title": "Apples", "views": 3},
		{"title": "Bananas", "views": 30},
		{"title": "Hello again", "views": 12},
	} {
		a.ok("create_entry", map[string]any{"collection": "blog", "data": e})
	}

	out = a.ok("list_entries", map[string]any{"collection": "blog"})
	if out["total"] != float64(4) || len(out["entries"].([]any)) != 4 || out["limit"] != float64(25) || out["has_more"] != false {
		t.Fatalf("got %v", out)
	}
	summary := out["entries"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "slug", "title", "status", "date", "updated_at"} {
		if _, ok := summary[k]; !ok {
			t.Fatalf("summary %v has no %s", summary, k)
		}
	}

	out = a.ok("list_entries", map[string]any{
		"collection": "blog",
		"where":      []map[string]any{{"field": "views", "op": "gte", "value": 8}},
		"order_by":   []map[string]any{{"field": "title", "dir": "desc"}},
	})
	if got := titles(out); !slices.Equal(got, []string{"Hello, World!", "Hello again", "Bananas"}) {
		t.Fatalf("titles = %v", got)
	}

	out = a.ok("list_entries", map[string]any{
		"collection": "blog",
		"search":     "HELLO",
		"order_by":   []map[string]any{{"field": "views"}},
		"limit":      1,
	})
	if got := titles(out); !slices.Equal(got, []string{"Hello, World!"}) || out["total"] != float64(2) || out["has_more"] != true {
		t.Fatalf("got %v", out)
	}
	out = a.ok("list_entries", map[string]any{"collection": "blog", "status": "draft", "where": []map[string]any{{"field": "views", "op": "in", "value": []int{3, 30}}}})
	if got := titles(out); len(got) != 2 {
		t.Fatalf("titles = %v", got)
	}

	out = a.fail("list_entries", map[string]any{"collection": "blog", "where": []map[string]any{{"field": "title", "op": "like", "value": "x"}}}, mcp.CodeInvalidArguments)
	if ops := out["valid_ops"].([]any); len(ops) != 8 || !strings.Contains(out["message"].(string), "eq, ne, in, lt, lte, gt, gte, contains") {
		t.Fatalf("got %v", out)
	}
	a.fail("list_entries", map[string]any{"collection": "blog", "limit": 101}, mcp.CodeInvalidArguments)
	a.fail("list_entries", map[string]any{"collection": "blog", "status": "live"}, mcp.CodeInvalidArguments)
	a.fail("list_entries", map[string]any{"collection": "blog", "where": []map[string]any{{"field": "Bad Field", "op": "eq", "value": 1}}}, mcp.CodeInvalidQuery)

	// Deleting removes the entry.
	out = a.ok("delete_entry", map[string]any{"id": id})
	if deleted := out["deleted"].(map[string]any); deleted["id"] != id || deleted["slug"] != "hello-world" {
		t.Fatalf("got %v", out)
	}
	a.fail("get_entry", map[string]any{"id": id}, mcp.CodeEntryNotFound)
	a.fail("delete_entry", map[string]any{"id": id}, mcp.CodeEntryNotFound)

	out = a.ok("content_problems", nil)
	if out["count"] != float64(0) || len(out["problems"].([]any)) != 0 {
		t.Fatalf("got %v", out)
	}
}

func titles(out map[string]any) []string {
	var got []string
	for _, e := range out["entries"].([]any) {
		got = append(got, e.(map[string]any)["title"].(string))
	}

	return got
}

func TestASlugHeldByAnUnreadableFileNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "collections", "pages", "broken.md")
	broken := "---\ntitle: [unclosed\n---\n\nHand-written work.\n"
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	cms, ctx := newCMSIn(t, dir)
	a := connectTo(t, cms, ctx, mcp.Options{})

	check := func(out map[string]any) {
		t.Helper()
		if out["file"] != file || out["slug"] != "broken" || out["collection"] != "pages" {
			t.Fatalf("details = %v", out)
		}
		if _, ok := out["id"]; ok {
			t.Fatalf("details name an entry: %v", out)
		}
		msg, _ := out["message"].(string)
		if !strings.Contains(msg, file) || !strings.Contains(msg, "Fix or remove that file") || strings.Contains(msg, "update that entry") {
			t.Fatalf("message = %q", msg)
		}
	}
	check(a.fail("create_entry", map[string]any{"collection": "pages", "slug": "broken", "data": map[string]any{"title": "New"}}, mcp.CodeSlugTaken))

	// Renaming an entry onto the file fails the same way.
	entry := a.ok("create_entry", map[string]any{"collection": "pages", "slug": "fine", "data": map[string]any{"title": "Fine"}})["entry"].(map[string]any)
	check(a.fail("update_entry", map[string]any{"id": entry["id"], "if_version": entry["version"], "slug": "broken"}, mcp.CodeSlugTaken))

	if got, err := os.ReadFile(file); err != nil || string(got) != broken {
		t.Fatalf("broken.md = %q, %v", got, err)
	}
}

func TestArgumentErrorsNameTheArgument(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})

	out := a.fail("list_entries", map[string]any{"collection": "blog", "colour": "red"}, mcp.CodeInvalidArguments)
	if out["argument"] != "colour" {
		t.Fatalf("got %v", out)
	}
	out = a.fail("list_entries", map[string]any{"collection": 7}, mcp.CodeInvalidArguments)
	if out["argument"] != "collection" || !strings.Contains(out["message"].(string), "a string") {
		t.Fatalf("got %v", out)
	}
	out = a.fail("list_entries", map[string]any{}, mcp.CodeInvalidArguments)
	if out["argument"] != "collection" {
		t.Fatalf("got %v", out)
	}
	a.fail("list_collections", map[string]any{"x": 1}, mcp.CodeInvalidArguments)
}

func TestContentProblemsAreReported(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})
	dir := a.cms.Config().ContentPath
	if err := content.SaveCollection(filepath.Join(dir, "collections", "news.yaml"), &content.Collection{Handle: "news"}); err != nil {
		t.Fatal(err)
	}

	out := a.ok("content_problems", nil)
	problems := out["problems"].([]any)
	if out["count"] != float64(1) || !strings.Contains(problems[0].(map[string]any)["message"].(string), `blueprint "news"`) || problems[0].(map[string]any)["kind"] != "invalid" {
		t.Fatalf("got %v", out)
	}
}

// A date the tool cannot read is listed with every other problem with the
// entry, in one validation error with the usual details, for create_entry
// and update_entry alike.
func TestABadDateIsListedWithEveryOtherProblem(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})

	res, out := a.call("create_entry", map[string]any{
		"collection": "blog",
		"slug":       "bad",
		"date":       "yesterday",
		"status":     "live",
		"data":       map[string]any{"title": "line1\nline2", "views": "many"},
	})
	if !res.IsError || out["code"] != mcp.CodeValidationFailed || out["collection"] != "blog" || out["entry"] != "bad" || out["blueprint"] != "blog" {
		t.Fatalf("got %v", out)
	}
	if fe := fieldErr(t, out, "date"); fe["rule"] != "date" || !strings.Contains(fe["message"].(string), "RFC 3339") {
		t.Fatalf("date error = %v", fe)
	}
	fieldErr(t, out, "status")
	if fe := fieldErr(t, out, "title"); fe["rule"] != "single_line" {
		t.Fatalf("title error = %v", fe)
	}
	fieldErr(t, out, "views")
	if n := len(out["errors"].([]any)); n != 4 || !strings.Contains(out["message"].(string), "4 problems") {
		t.Fatalf("got %d errors, want 4: %v", n, out)
	}
	// With a slug that breaks the rule too.
	out = a.fail("create_entry", map[string]any{"collection": "blog", "slug": "Bad Slug", "date": "soon", "data": map[string]any{"title": "Fine"}}, mcp.CodeValidationFailed)
	fieldErr(t, out, "slug")
	fieldErr(t, out, "date")

	id := a.ok("create_entry", map[string]any{"collection": "blog", "data": map[string]any{"title": "Fine"}})["entry"].(map[string]any)["id"]
	out = a.fail("update_entry", map[string]any{"if_version": a.ok("get_entry", map[string]any{"id": id})["entry"].(map[string]any)["version"], "id": id, "date": "tomorrow", "status": "live", "data": map[string]any{"title": nil}}, mcp.CodeValidationFailed)
	if out["collection"] != "blog" || out["entry"] != id || out["blueprint"] != "blog" {
		t.Fatalf("got %v", out)
	}
	fieldErr(t, out, "date")
	fieldErr(t, out, "status")
	if fe := fieldErr(t, out, "title"); fe["rule"] != "required" {
		t.Fatalf("title error = %v", fe)
	}
	// Nothing was changed.
	if got := a.ok("get_entry", map[string]any{"id": id})["entry"].(map[string]any); got["status"] != "draft" || got["data"].(map[string]any)["title"] != "Fine" {
		t.Fatalf("entry = %v", got)
	}
}

// create_entry without a slug derives it from the title. When there is no
// title because the data is invalid, the error is the data's, not a
// missing slug.
func TestNoSlugAndInvalidDataIsAValidationError(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})

	res, out := a.call("create_entry", map[string]any{"collection": "blog", "data": map[string]any{"content": 42, "views": "many"}})
	if !res.IsError || out["code"] != mcp.CodeValidationFailed {
		t.Fatalf("got %v", out)
	}
	if out["collection"] != "blog" || out["blueprint"] != "blog" || out["entry"] != nil {
		t.Fatalf("got %v", out)
	}
	if _, ok := out["entry"]; !ok {
		t.Fatalf("the details have no entry key: %v", out)
	}
	if fe := fieldErr(t, out, "title"); fe["rule"] != "required" {
		t.Fatalf("title error = %v", fe)
	}
	fieldErr(t, out, "content")
	fieldErr(t, out, "views")
	for _, fe := range out["errors"].([]any) {
		if fe.(map[string]any)["field"] == "slug" {
			t.Fatalf("the missing slug is listed: %v", out)
		}
	}
	if msg := out["message"].(string); !strings.Contains(msg, "pass slug") || !strings.Contains(msg, "data.title") {
		t.Fatalf("message = %q", msg)
	}

	// A title that is the wrong type gives no slug either.
	out = a.fail("create_entry", map[string]any{"collection": "blog", "date": "never", "data": map[string]any{"title": 7}}, mcp.CodeValidationFailed)
	fieldErr(t, out, "title")
	fieldErr(t, out, "date")

	// Valid data whose title gives no slug is still an argument error.
	out = a.fail("create_entry", map[string]any{"collection": "blog", "data": map[string]any{"title": "!!!"}}, mcp.CodeInvalidArguments)
	if out["argument"] != "slug" {
		t.Fatalf("got %v", out)
	}
}

// A server whose content directory is missing says so, and creates
// nothing.
func TestAMissingContentDirectoryIsAProblem(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "nowhere")
	cms := skriveri.New()
	t.Cleanup(func() { cms.Close() })
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cms}}, laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
	}))
	a := connectTo(t, cms, client.Context(), mcp.Options{})

	res, out := a.call("list_collections", nil)
	if cols := out["collections"].([]any); res.IsError || len(cols) != 0 {
		t.Fatalf("collections = %v", cols)
	}
	if !strings.Contains(text(res), "content directory was not found") {
		t.Fatalf("list_collections does not say why there are none: %s", text(res))
	}
	out = a.ok("content_problems", nil)
	problems := out["problems"].([]any)
	if out["count"] != float64(1) {
		t.Fatalf("got %v", out)
	}
	p := problems[0].(map[string]any)
	if p["kind"] != "missing" || p["path"] != dir {
		t.Fatalf("problem = %v", p)
	}
	for _, s := range []string{"not found at " + dir, "APP_BASE_PATH", "SKRIVERI_CONTENT_PATH"} {
		if !strings.Contains(p["message"].(string), s) {
			t.Errorf("the message does not mention %q: %v", s, p["message"])
		}
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the content directory was created: %v", err)
	}
}

// An entry created without a date in a dated collection is dated now, and
// a published entry dated in the future is scheduled.
func TestEntriesAreDatedAndScheduled(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})
	before := time.Now().UTC().Truncate(time.Second)

	entry := a.ok("create_entry", map[string]any{"collection": "blog", "status": "published", "data": map[string]any{"title": "Now"}})["entry"].(map[string]any)
	date, err := time.Parse(time.RFC3339, fmt.Sprint(entry["date"]))
	if err != nil || date.Before(before) || date.After(time.Now()) || entry["scheduled"] != false {
		t.Fatalf("entry = %v (%v)", entry, err)
	}
	page := a.ok("create_entry", map[string]any{"collection": "pages", "data": map[string]any{"title": "Undated"}})["entry"].(map[string]any)
	if page["date"] != nil {
		t.Fatalf("a page was dated: %v", page)
	}
	// An update never adds a date.
	removed := a.ok("update_entry", map[string]any{"if_version": entry["version"], "id": entry["id"], "date": nil})["entry"].(map[string]any)
	if removed["date"] != nil {
		t.Fatalf("an update dated the entry: %v", removed)
	}

	later := a.ok("create_entry", map[string]any{"collection": "blog", "status": "published", "date": "2999-01-01", "data": map[string]any{"title": "Later"}})["entry"].(map[string]any)
	if later["scheduled"] != true || later["status"] != "published" {
		t.Fatalf("entry = %v", later)
	}
	list := a.ok("list_entries", map[string]any{"collection": "blog", "search": "later"})["entries"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["scheduled"] != true {
		t.Fatalf("list = %v", list)
	}
	draft := a.ok("update_entry", map[string]any{"if_version": later["version"], "id": later["id"], "status": "draft"})["entry"].(map[string]any)
	if draft["scheduled"] != false {
		t.Fatalf("a draft is scheduled: %v", draft)
	}
}

// A nested field's error names it by its dotted path, and carries the path
// as its segments too.
func TestANestedFieldErrorNamesItsPath(t *testing.T) {
	t.Parallel()
	cms, ctx := newCMS(t)
	st, err := cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	bp, err := content.ParseBlueprint("article", []byte("title: Article\nfields:\n  - {handle: title, type: text, required: true}\n  - handle: blocks\n    type: replicator\n    sets:\n      - handle: text\n        fields:\n          - {handle: body, type: text, required: true}\n      - handle: image\n        fields:\n          - {handle: caption, type: text}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := bp.Check(content.NewFieldTypes()); err != nil {
		t.Fatal(err)
	}
	if err := st.Blueprints().Save(ctx, bp); err != nil {
		t.Fatal(err)
	}
	if err := st.Collections().Save(ctx, &content.Collection{Handle: "articles", Title: "Articles", Blueprint: "article"}); err != nil {
		t.Fatal(err)
	}
	a := connectTo(t, cms, ctx, mcp.Options{})

	out := a.fail("create_entry", map[string]any{"collection": "articles", "data": map[string]any{
		"title": "Hello",
		"blocks": []any{
			map[string]any{"type": "text", "body": "Fine."},
			map[string]any{"type": "image", "caption": "two\nlines"},
		},
	}}, mcp.CodeValidationFailed)
	fe := fieldErr(t, out, "blocks.1.caption")
	if fe["rule"] != "single_line" || !reflect.DeepEqual(fe["path"], []any{"blocks", "1", "caption"}) {
		t.Fatalf("error = %v", fe)
	}
}

// A validation error's params give its rule's particulars.
func TestValidationErrorsCarryParams(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})
	out := a.fail("create_entry", map[string]any{"collection": "blog", "data": map[string]any{"title": strings.Repeat("x", 201)}}, mcp.CodeValidationFailed)
	fe := fieldErr(t, out, "title")
	if fe["rule"] != "max_length" || fe["params"].(map[string]any)["max"] != float64(200) {
		t.Fatalf("got %v", fe)
	}
}

func TestResources(t *testing.T) {
	t.Parallel()
	a := connect(t, mcp.Options{})

	res, err := a.cs.ReadResource(a.ctx, &sdk.ReadResourceParams{URI: mcp.CollectionsURI})
	if err != nil {
		t.Fatal(err)
	}
	var cols struct {
		Collections []map[string]any `json:"collections"`
	}
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &cols); err != nil || len(cols.Collections) != 2 {
		t.Fatalf("got %s (%v)", res.Contents[0].Text, err)
	}

	res, err = a.cs.ReadResource(a.ctx, &sdk.ReadResourceParams{URI: "skriveri://collections/pages/schema"})
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &schema); err != nil || schema["properties"].(map[string]any)["title"] == nil {
		t.Fatalf("got %s (%v)", res.Contents[0].Text, err)
	}

	if _, err := a.cs.ReadResource(a.ctx, &sdk.ReadResourceParams{URI: "skriveri://collections/news/schema"}); err == nil {
		t.Fatal("reading an unknown collection's schema worked")
	}
}

func TestServeStdioSpeaksOverPipes(t *testing.T) {
	t.Parallel()
	cms, ctx := newCMS(t)
	clientIn, serverOut := io.Pipe()
	serverIn, clientOut := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- mcp.ServeStdio(ctx, cms.MCPService(), mcp.Options{ReadOnly: true}, serverIn, serverOut)
		_ = serverOut.Close()
	}()

	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, &sdk.IOTransport{Reader: clientIn, Writer: clientOut}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "list_collections"})
	if err != nil || res.IsError {
		t.Fatalf("got %v, %v", res, err)
	}
	if !strings.Contains(text(res), `"handle": "blog"`) {
		t.Fatalf("got %s", text(res))
	}
	if err := cs.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("ServeStdio returned %v after the client closed", err)
	}
}

func TestSlugify(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Hello, World!":              "hello-world",
		"  Ærlig talt: blåbær & øl ": "aerlig-talt-blabaer-ol",
		"Crème brûlée":               "creme-brulee",
		"Straße 2024":                "strasse-2024",
		"!!!":                        "",
		"Go 1.27 -- released":        "go-1-27-released",
		strings.Repeat("abc ", 80):   strings.TrimSuffix(strings.Repeat("abc-", 50), "-"),
	} {
		got := mcp.Slugify(title)
		if got != want {
			t.Errorf("Slugify(%q) = %q, want %q", title, got, want)
		}
		if got != "" && !content.ValidSlug(got) {
			t.Errorf("Slugify(%q) = %q, which is not a valid slug", title, got)
		}
	}
	long := strings.Repeat("abcdefghij", 25)
	if got := mcp.Slugify(long); len(got) != 200 || !content.ValidSlug(got) {
		t.Errorf("Slugify of one long word = %q", got)
	}
}
