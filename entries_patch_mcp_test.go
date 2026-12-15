package skriveri_test

import (
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// patchSite is a structured site whose MCP route is on, acting with role.
func patchSite(t *testing.T, role string, driver ...laraveltest.Option) *site {
	t.Helper()
	env := map[string]string{}
	if role != "" {
		env["FAKE_MCP_ROLE"] = role
	}

	return structuredSite(t, append([]laraveltest.Option{mcpOn, laraveltest.Env(env)}, driver...)...)
}

func TestThePatchEntryTool(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		doc, _, _ := structuredDoc(t, s)
		revs := len(s.revisions(t, content.EntrySubject("docs", doc.ID)))

		// Change one caption, and add a block after another, each guarded.
		out, isErr := mcpCall(t, s, "patch_entry", map[string]any{
			"if_version": skriveri.EntryVersion(doc),
			"id":         doc.ID,
			"operations": []any{
				map[string]any{"op": "set", "path": "blocks.1.caption", "value": "From an agent", "test": map[string]any{"path": "blocks.1.type", "value": "image"}},
				map[string]any{"op": "remove", "path": "blocks.0"},
				map[string]any{"op": "insert", "path": "blocks", "index": 1, "value": map[string]any{"type": "text", "body": "After the image"}, "test": map[string]any{"path": "blocks.0.caption", "value": "From an agent"}},
				map[string]any{"op": "set", "path": "address.visits.0.count", "value": 9},
			},
			"message": "Reworded the first image's caption",
		})
		if isErr {
			t.Fatalf("patch_entry = %v", out)
		}
		entry := out["entry"].(map[string]any)
		data := entry["data"].(map[string]any)
		blocks := data["blocks"].([]any)
		if entry["id"] != doc.ID || len(blocks) != 4 ||
			blocks[0].(map[string]any)["caption"] != "From an agent" || blocks[1].(map[string]any)["body"] != "After the image" {
			t.Errorf("entry = %v", entry)
		}
		if got := data["address"].(map[string]any)["visits"].([]any)[0].(map[string]any)["count"]; got != float64(9) {
			t.Errorf("count = %v", got)
		}
		got, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil || got.Data["title"] != "Hello" {
			t.Errorf("stored entry = %v, %v", got, err)
		}
		list := s.revisions(t, content.EntrySubject("docs", doc.ID))
		if len(list) != revs+1 || list[0].Message != "Reworded the first image's caption" {
			t.Errorf("revisions: %d (was %d), newest %+v", len(list), revs, list[0])
		}

		// A failed operation names itself and what is valid; nothing is saved.
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "operations": []any{
			map[string]any{"op": "set", "path": "title", "value": "Never saved"},
			map[string]any{"op": "insert", "path": "blocks", "value": map[string]any{"type": "video"}},
		}})
		if !isErr || out["code"] != "invalid_patch" || out["operation"] != float64(1) || out["op"] != "insert" || out["field"] != "blocks" ||
			!reflect.DeepEqual(out["path"], []any{"blocks"}) || out["rule"] != "unknown_set" || out["collection"] != "docs" || out["entry"] != doc.ID ||
			!reflect.DeepEqual(out["params"], map[string]any{"sets": []any{"text", "image", "quote"}}) ||
			!strings.Contains(out["message"].(string), `use one of "text", "image", "quote"`) {
			t.Errorf("a failed operation = %v", out)
		}
		if got := s.dataAt(t, doc.ID, "title"); got != "Hello" {
			t.Errorf("title = %v after a failed patch", got)
		}

		// A failed test.
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "operations": []any{
			map[string]any{"op": "test", "path": "blocks.1.type", "value": "image"},
		}})
		if !isErr || out["code"] != "invalid_patch" || out["rule"] != "test_failed" || out["params"].(map[string]any)["actual"] != "text" {
			t.Errorf("a failed test = %v", out)
		}

		// A result that is invalid fails as update_entry's does, with paths.
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "operations": []any{
			map[string]any{"op": "set", "path": "blocks.0.caption", "value": ""},
		}})
		errs, _ := out["errors"].([]any)
		if !isErr || out["code"] != "validation_failed" || len(errs) != 1 || errs[0].(map[string]any)["field"] != "blocks.0.caption" ||
			!reflect.DeepEqual(errs[0].(map[string]any)["path"], []any{"blocks", "0", "caption"}) {
			t.Errorf("an invalid result = %v", out)
		}

		// A stale update.
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "if_updated_at": "2001-01-01T00:00:00Z", "operations": []any{
			map[string]any{"op": "set", "path": "title", "value": "Stale"},
		}})
		if !isErr || out["code"] != "stale_update" || out["rule"] != "stale" || out["params"].(map[string]any)["updated_at"] == nil {
			t.Errorf("a stale patch = %v", out)
		}
		current, _ := s.cms.Entry(s.ctx(), doc.ID)
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "if_updated_at": current.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"), "operations": []any{
			map[string]any{"op": "set", "path": "title", "value": "Fresh"},
		}})
		if isErr || out["entry"].(map[string]any)["data"].(map[string]any)["title"] != "Fresh" {
			t.Errorf("a patch with the current updated_at = %v", out)
		}

		// The arguments.
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID})
		if !isErr || out["code"] != "invalid_arguments" || out["argument"] != "operations" {
			t.Errorf("no operations = %v", out)
		}
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "operations": []any{map[string]any{"op": "set", "path": "title", "valu": "x"}}})
		if !isErr || out["code"] != "invalid_patch" || out["operation"] != float64(0) || !strings.Contains(out["message"].(string), `unknown field "valu"`) {
			t.Errorf("a misspelled key = %v", out)
		}
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "operations": []any{map[string]any{"op": "set", "path": "slug", "value": "x"}}})
		if !isErr || out["rule"] != "attribute" || !strings.Contains(out["message"].(string), "update_entry") {
			t.Errorf("an attribute = %v", out)
		}
		out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": "irrelevant", "id": "01HZY3N7Q8V9W0X1Y2Z3A4B5C6", "operations": []any{map[string]any{"op": "remove", "path": "title"}}})
		if !isErr || out["code"] != "entry_not_found" {
			t.Errorf("an unknown entry = %v", out)
		}
	})
}

func TestThePatchGlobalTool(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		if _, err := s.cms.SaveGlobal(s.ctx(), "settings", map[string]any{
			"social": map[string]any{"handle": "@skriveri"},
			"links":  []any{map[string]any{"label": "Home"}, map[string]any{"label": "About"}},
		}); err != nil {
			t.Fatal(err)
		}

		out, isErr := mcpCall(t, s, "patch_global", map[string]any{"if_version": globalToken(t, s, "settings"), "handle": "settings", "operations": []any{
			map[string]any{"op": "set", "path": "links.1.label", "value": "Contact us"},
			map[string]any{"op": "insert", "path": "links", "index": 0, "value": map[string]any{"label": "News"}},
			map[string]any{"op": "set", "path": "social.handle", "value": "@cms", "test": map[string]any{"value": "@skriveri"}},
		}})
		if isErr {
			t.Fatalf("patch_global = %v", out)
		}
		data := out["global"].(map[string]any)["data"].(map[string]any)
		links := data["links"].([]any)
		if len(links) != 3 || links[0].(map[string]any)["label"] != "News" || links[2].(map[string]any)["label"] != "Contact us" ||
			data["social"].(map[string]any)["handle"] != "@cms" {
			t.Errorf("data = %v", data)
		}

		out, isErr = mcpCall(t, s, "patch_global", map[string]any{"if_version": globalToken(t, s, "settings"), "handle": "settings", "operations": []any{
			map[string]any{"op": "set", "path": "links.1.label", "value": "x"},
			map[string]any{"op": "move", "path": "links", "from": 0, "to": 5},
		}})
		if !isErr || out["code"] != "invalid_patch" || out["global"] != "settings" || out["operation"] != float64(1) || out["collection"] != nil && out["collection"] != "" {
			t.Errorf("a failed global patch = %v", out)
		}
		g, _ := s.cms.Global(s.ctx(), "settings")
		if g.Data["links"].([]any)[1].(map[string]any)["label"] != "Home" {
			t.Errorf("a failed patch saved: %v", g.Data)
		}

		// An invalid result names the set.
		out, isErr = mcpCall(t, s, "patch_global", map[string]any{"if_version": globalToken(t, s, "settings"), "handle": "settings", "operations": []any{
			map[string]any{"op": "insert", "path": "links", "value": map[string]any{"page": []any{"01HZY3N7Q8V9W0X1Y2Z3A4B5C6"}}},
		}})
		if !isErr || out["code"] != "validation_failed" || out["global"] != "settings" {
			t.Errorf("an invalid global = %v", out)
		}
		out, isErr = mcpCall(t, s, "patch_global", map[string]any{"if_version": "irrelevant", "handle": "nope", "operations": []any{map[string]any{"op": "remove", "path": "x"}}})
		if !isErr || out["code"] != "global_not_found" {
			t.Errorf("an unknown set = %v", out)
		}
		// A set that was never saved has no updated_at to match.
		out, isErr = mcpCall(t, s, "patch_global", map[string]any{"if_version": globalToken(t, s, "settings"), "handle": "settings", "if_updated_at": "2001-01-01T00:00:00Z", "operations": []any{
			map[string]any{"op": "remove", "path": "social"},
		}})
		if !isErr || out["code"] != "stale_update" || out["global"] != "settings" {
			t.Errorf("a stale global patch = %v", out)
		}
	})
}

func TestThePatchToolsAskTheAuthorizer(t *testing.T) {
	t.Parallel()
	s := patchSite(t, "editor")
	doc, _, _ := structuredDoc(t, s)
	draft := s.save(t, &content.Entry{Collection: "docs", Slug: "draft", Status: content.StatusDraft, Data: map[string]any{"title": "Draft"}})
	ops := []any{map[string]any{"op": "set", "path": "title", "value": "Changed"}}

	// editor may edit docs and the settings set, but not publish: a draft
	// can be patched, a published entry not.
	out, isErr := mcpCall(t, s, "patch_entry", map[string]any{"if_version": skriveri.EntryVersion(draft), "id": draft.ID, "operations": ops})
	if isErr {
		t.Fatalf("editor patching a draft = %v", out)
	}
	out, isErr = mcpCall(t, s, "patch_entry", map[string]any{"if_version": entryToken(t, s, doc.ID), "id": doc.ID, "operations": ops})
	if !isErr || out["code"] != "forbidden" || out["permission"] != "publish docs entries" {
		t.Fatalf("editor patching a published entry = %v", out)
	}
	if _, err := s.cms.SaveGlobal(s.ctx(), "settings", map[string]any{"social": map[string]any{"handle": "@a"}}); err != nil {
		t.Fatal(err)
	}
	out, isErr = mcpCall(t, s, "patch_global", map[string]any{"if_version": globalToken(t, s, "settings"), "handle": "settings", "operations": []any{map[string]any{"op": "set", "path": "social.handle", "value": "@b"}}})
	if isErr {
		t.Fatalf("editor patching settings = %v", out)
	}

	// Another role may do neither, and is told so before the operations run.
	nobody := patchSite(t, "nobody")
	other, _, _ := structuredDoc(t, nobody)
	out, isErr = mcpCall(t, nobody, "patch_entry", map[string]any{"if_version": "irrelevant", "id": other.ID, "operations": ops})
	if !isErr || out["code"] != "forbidden" || out["permission"] != "view docs entries" {
		t.Errorf("nobody patching docs = %v", out)
	}
	out, isErr = mcpCall(t, nobody, "patch_global", map[string]any{"if_version": "irrelevant", "handle": "settings", "operations": ops})
	if !isErr || out["code"] != "forbidden" {
		t.Errorf("nobody patching settings = %v", out)
	}
	if got := nobody.dataAt(t, other.ID, "title"); got != "Hello" {
		t.Errorf("a refused patch saved: %v", got)
	}
}

func TestAReadOnlyServerHasNoPatchTools(t *testing.T) {
	t.Parallel()
	s := patchSite(t, "", laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))
	body := rpc(s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`).AssertOK().Body
	if strings.Contains(body, "patch_entry") || strings.Contains(body, "patch_global") {
		t.Errorf("a read-only server lists the patch tools")
	}
	rw := patchSite(t, "")
	body = rpc(rw.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`).AssertOK().Body
	if !strings.Contains(body, "patch_entry") || !strings.Contains(body, "patch_global") {
		t.Errorf("the tools are missing: %s", body)
	}
	init := rpc(rw.Client, mcpToken, initialize).AssertOK().Body
	if !strings.Contains(init, "patch_entry") {
		t.Errorf("the instructions do not mention patch_entry")
	}
}

func TestThePatchCommands(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc, _, _ := structuredDoc(t, s)
		revs := len(s.revisions(t, content.EntrySubject("docs", doc.ID)))

		got := decode[map[string]any](t, s.CommandArgs([]string{
			"skriveri:entry:patch", "--force", doc.ID, "--json",
			"--op", `{"op": "set", "path": "blocks.1.caption", "value": "From the console", "test": {"path": "blocks.1.type", "value": "image"}}`,
			"--op", `[{"op": "remove", "path": "blocks.0"}, {"op": "insert", "path": "blocks", "value": {"type": "text", "body": "Last"}}]`,
			"--message", "Console patch",
		}).AssertSuccessful())
		blocks := got["data"].(map[string]any)["blocks"].([]any)
		if got["id"] != doc.ID || len(blocks) != 4 || blocks[0].(map[string]any)["caption"] != "From the console" || blocks[3].(map[string]any)["body"] != "Last" {
			t.Errorf("skriveri:entry:patch --json = %v", got)
		}
		list := s.revisions(t, content.EntrySubject("docs", doc.ID))
		if len(list) != revs+1 || list[0].Message != "Console patch" {
			t.Errorf("revisions: %d (was %d), newest %+v", len(list), revs, list[0])
		}

		// By collection and slug, and in words.
		s.CommandArgs([]string{"skriveri:entry:patch", "--force", "docs", "hello", "--op", `{"op": "set", "path": "title", "value": "By slug"}`}).
			AssertSuccessful().AssertErrorOutputContains("Patched entry " + doc.ID).AssertErrorOutputContains("1 operation applied")
		if got := s.dataAt(t, doc.ID, "title"); got != "By slug" {
			t.Errorf("title = %v", got)
		}

		// Errors are JSON with --json, and say what to fix.
		res := s.CommandArgs([]string{"skriveri:entry:patch", "--force", doc.ID, "--json",
			"--op", `{"op": "set", "path": "title", "value": "Never"}`,
			"--op", `{"op": "remove", "path": "cast.7"}`}).AssertExitCode(1)
		failure := decode[map[string]map[string]any](t, res)["error"]
		if failure["code"] != "invalid_patch" || failure["operation"] != float64(1) || failure["rule"] != "index_out_of_range" ||
			failure["field"] != "cast.7" || failure["params"].(map[string]any)["length"] != float64(2) || failure["entry"] != doc.ID {
			t.Errorf("a failed operation = %v", failure)
		}
		s.CommandArgs([]string{"skriveri:entry:patch", "--force", doc.ID, "--op", `{"op": "remove", "path": "cast.7"}`}).
			AssertExitCode(1).AssertErrorOutputContains("skriveri: operation 0 (remove cast.7): position 7 is out of range")
		if got := s.dataAt(t, doc.ID, "title"); got != "By slug" {
			t.Errorf("a failed patch saved: title = %v", got)
		}
		failure = decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:patch", "--force", doc.ID, "--json", "--op", `{"op": "set", "path": "title", "value": "x"`}).AssertExitCode(1))["error"]
		if failure["code"] != "invalid_patch" {
			t.Errorf("bad JSON = %v", failure)
		}
		failure = decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:patch", "--force", doc.ID, "--json", "--if-updated-at", "2001-01-01T00:00:00Z", "--op", `{"op": "remove", "path": "title"}`}).AssertExitCode(1))["error"]
		if failure["code"] != "stale_update" {
			t.Errorf("a stale patch = %v", failure)
		}
		s.CommandArgs([]string{"skriveri:entry:patch", "--force", doc.ID}).AssertExitCode(2).AssertErrorOutputContains("give at least one --op")
		s.CommandArgs([]string{"skriveri:entry:patch"}).AssertExitCode(2)
		s.CommandArgs([]string{"skriveri:entry:patch", "--force", "nope", "--op", `{"op": "remove", "path": "title"}`}).AssertExitCode(1)

		// Global sets.
		if _, err := s.cms.SaveGlobal(s.ctx(), "settings", map[string]any{"links": []any{map[string]any{"label": "Home"}, map[string]any{"label": "About"}}}); err != nil {
			t.Fatal(err)
		}
		g := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:global:patch", "--force", "settings", "--json",
			"--op", `{"op": "move", "path": "links", "from": 1, "to": 0}`,
			"--op", `{"op": "set", "path": "links.1.label", "value": "Start"}`}).AssertSuccessful())
		links := g["data"].(map[string]any)["links"].([]any)
		if g["handle"] != "settings" || links[0].(map[string]any)["label"] != "About" || links[1].(map[string]any)["label"] != "Start" {
			t.Errorf("skriveri:global:patch --json = %v", g)
		}
		failure = decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:global:patch", "--force", "settings", "--json", "--op", `{"op": "remove", "path": "links.4"}`}).AssertExitCode(1))["error"]
		if failure["code"] != "invalid_patch" || failure["global"] != "settings" || failure["rule"] != "index_out_of_range" {
			t.Errorf("a failed global patch = %v", failure)
		}
		s.CommandArgs([]string{"skriveri:global:patch", "--force", "settings", "--op", `{"op": "remove", "path": "links.1"}`}).AssertSuccessful().AssertErrorOutputContains("Patched global set")
		failure = decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:global:patch", "--force", "nope", "--json", "--op", `{"op": "remove", "path": "x"}`}).AssertExitCode(1))["error"]
		if failure["code"] != "global_not_found" {
			t.Errorf("an unknown set = %v", failure)
		}
	})
}

func TestPatchGlobalDirectly(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	if _, err := s.cms.SaveGlobal(s.ctx(), "settings", map[string]any{"links": []any{map[string]any{"label": "Home"}}}); err != nil {
		t.Fatal(err)
	}
	g, err := s.cms.PatchGlobal(s.ctx(), "settings", skriveri.Patch{Operations: ops(t, `[{"op": "insert", "path": "links", "value": {"label": "More"}}]`)})
	if err != nil || len(g.Data["links"].([]any)) != 2 {
		t.Fatalf("PatchGlobal = %v, %v", g, err)
	}
	_, err = s.cms.PatchGlobal(s.ctx(), "settings", skriveri.Patch{Operations: ops(t, `[{"op": "set", "path": "nope", "value": 1}]`)})
	perr := wantPatchError(t, err, 0, skriveri.PatchRuleUnknownField, `"social", "links"`)
	if perr.Global != "settings" {
		t.Errorf("Global = %q", perr.Global)
	}
	if _, err := s.cms.PatchGlobal(s.as("nobody"), "settings", skriveri.Patch{Operations: ops(t, `[{"op": "remove", "path": "links"}]`)}); err == nil {
		t.Error("nobody patched the set")
	}
}
