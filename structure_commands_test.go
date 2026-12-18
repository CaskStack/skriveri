package skriveri_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

// Exercise both transports against the same store. The structure tools
// edit source definitions. Entry tools should see the expanded blueprint.
func TestStructureCommandsAndTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn)...)
		read := func() map[string]any {
			t.Helper()
			return decode[map[string]any](t, s.Command("skriveri:structure --json").AssertSuccessful())
		}
		var catalog map[string]any
		check := func() {
			t.Helper()
			got, failed := mcpCall(t, s, "get_structure", nil)
			if failed || !reflect.DeepEqual(got, catalog) || !reflect.DeepEqual(read(), catalog) {
				t.Fatalf("catalog mismatch after save: %v, want %v", got, catalog)
			}
		}
		catalog = read()
		check()
		old := catalog["version"].(string)
		if old == "" || len(catalog["field_types"].([]any)) == 0 {
			t.Fatalf("missing version or field types: %v", catalog)
		}
		const fieldset = `{"kind":"fieldset","handle":"seo","title":"SEO","fields":[{"handle":"summary","type":"text","config":{"max_length":150}}]}`
		saveArgs := []string{"skriveri:structure:save", "--json", "--definition=" + fieldset, "--version=" + old}
		s.CommandArgs(saveArgs).AssertFailed() // creation must be explicit
		catalog = decode[map[string]any](t, s.CommandArgs(append(saveArgs, "--create")).AssertSuccessful())
		check()
		s.CommandArgs(saveArgs).AssertFailed().AssertOutputContains("structure_conflict")

		save := func(def map[string]any) {
			t.Helper()
			args := map[string]any{"version": catalog["version"], "definition": def, "create": true}
			out, failed := mcpCall(t, s, "save_structure", args)
			if failed || out["version"] == catalog["version"] {
				t.Fatalf("saving %v: %v", def, out)
			}
			catalog = out
			check()
		}
		save(map[string]any{"kind": "blueprint", "handle": "article", "title": "Article", "imports": []string{"seo"}, "fields": []any{map[string]any{"handle": "heading", "type": "text"}}})
		save(map[string]any{"kind": "collection", "handle": "articles", "title": "Articles", "blueprint": "article"})
		save(map[string]any{"kind": "global", "handle": "featured", "title": "Featured", "blueprint": "article"})
		out, failed := mcpCall(t, s, "get_collection", map[string]any{"collection": "articles"})
		if failed {
			t.Fatal(out)
		}
		fields := out["blueprint"].(map[string]any)["fields"].([]any)
		if len(fields) != 2 || fields[0].(map[string]any)["handle"] != "summary" || fields[1].(map[string]any)["handle"] != "heading" {
			t.Fatalf("expanded fields: %v", fields)
		}
		var updated map[string]any
		if err := json.Unmarshal([]byte(fieldset), &updated); err != nil {
			t.Fatal(err)
		}
		updated["title"] = "Search"
		if out, failed := mcpCall(t, s, "save_structure", map[string]any{"version": old, "definition": updated}); !failed || out["code"] != "structure_conflict" {
			t.Fatalf("stale save: %v", out)
		} else if out["kind"] != updated["kind"] || out["handle"] != updated["handle"] {
			t.Fatalf("stale save details: %v", out)
		}
		out, failed = mcpCall(t, s, "save_structure", map[string]any{"version": catalog["version"], "definition": updated})
		if failed || out["version"] == catalog["version"] {
			t.Fatalf("update: %v", out)
		}
		catalog = out
		check()
		s.Command("skriveri:structure").AssertSuccessful().AssertOutputContains("Search")
	})
}

func TestStructureRejectsMalformedChanges(t *testing.T) {
	t.Parallel()
	s := newSite(t, mcpOn)
	before := decode[map[string]any](t, s.Command("skriveri:structure --json").AssertSuccessful())
	version := before["version"].(string)
	const typo = `{"kind":"fieldset","handle":"newset","title":"New","fields":[{"handle":"title","type":"text","requried":true}]}`
	for _, raw := range []string{"", "null", "[]", "{} {}", typo} {
		s.CommandArgs([]string{"skriveri:structure:save", "--json", "--create", "--version=" + version, "--definition=" + raw}).AssertFailed().AssertOutputContains("invalid_arguments")
	}
	for _, args := range []map[string]any{
		{"version": version, "definition": json.RawMessage(typo), "create": true},
		{"definition": map[string]any{"kind": "fieldset", "handle": "newset"}},
		{"version": version, "definition": nil},
		{"version": version, "definition": map[string]any{}, "unexpected": true},
	} {
		if out, failed := mcpCall(t, s, "save_structure", args); !failed || out["code"] != "invalid_arguments" {
			t.Fatalf("save_structure %v: %v", args, out)
		}
	}
	if after, failed := mcpCall(t, s, "get_structure", nil); failed || !reflect.DeepEqual(before, after) {
		t.Fatal("invalid changes altered the catalog")
	}
}

func TestStructureToolsRespectPermissions(t *testing.T) {
	t.Parallel()
	s := newSiteWith(t, []skriveri.Extension{testRoles}, mcpOn, laraveltest.Env(map[string]string{"FAKE_MCP_ROLE": "editor"}))
	version := decode[map[string]any](t, s.Command("skriveri:structure --json").AssertSuccessful())["version"]
	for name, args := range map[string]map[string]any{
		"get_structure":  nil,
		"save_structure": {"version": version, "create": true, "definition": map[string]any{"kind": "fieldset", "handle": "seo", "title": "SEO"}},
	} {
		if out, failed := mcpCall(t, s, name, args); !failed || out["code"] != "forbidden" || out["permission"] != "manage blueprints" {
			t.Fatalf("%s permission check: %v", name, out)
		}
	}
}
