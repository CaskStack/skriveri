package skriveri_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
)

// mcpTaxonomySite is taxonomySite with the MCP route on, acting with role
// when it isn't "".
func mcpTaxonomySite(t *testing.T, role string, with ...laraveltest.Option) *site {
	t.Helper()
	env := map[string]string{}
	if role != "" {
		env["FAKE_MCP_ROLE"] = role
	}

	return taxonomySite(t, append([]laraveltest.Option{mcpOn, laraveltest.Env(env)}, with...)...)
}

func TestTheTaxonomyTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := mcpTaxonomySite(t, "", driver...)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		first := s.tagged(t, "blog", "first", "", day, "golang", "cms")
		s.tagged(t, "pages", "about", "", time.Time{}, "golang", "go")

		// list_taxonomies, with the schema of a term.
		got, isErr := mcpCall(t, s, "list_taxonomies", map[string]any{})
		if isErr {
			t.Fatalf("list_taxonomies: %v", got)
		}
		taxes := got["taxonomies"].([]any)
		tags := taxes[0].(map[string]any)
		if len(taxes) != 1 || tags["handle"] != "tags" || tags["terms"] != float64(3) || tags["route"] != "/tags/{slug}" {
			t.Fatalf("list_taxonomies = %v", got)
		}
		props := tags["schema"].(map[string]any)["properties"].(map[string]any)
		if _, ok := props["title"]; !ok {
			t.Errorf("the term schema has no title: %v", props)
		}
		if _, ok := props["summary"]; !ok {
			t.Errorf("the term schema has no summary: %v", props)
		}

		// The entry schema tells agents to reuse terms.
		got, _ = mcpCall(t, s, "get_collection", map[string]any{"collection": "blog"})
		topics := got["schema"].(map[string]any)["properties"].(map[string]any)["topics"].(map[string]any)
		if !strings.Contains(topics["description"].(string), "list_terms") {
			t.Errorf("the topics field's schema doesn't mention list_terms: %v", topics)
		}

		// list_terms: the most used first.
		got, isErr = mcpCall(t, s, "list_terms", map[string]any{"taxonomy": "tags"})
		if isErr || got["total"] != float64(3) {
			t.Fatalf("list_terms = %v", got)
		}
		terms := got["terms"].([]any)
		if terms[0].(map[string]any)["slug"] != "golang" || terms[0].(map[string]any)["count"] != float64(2) {
			t.Errorf("list_terms order = %v", terms)
		}
		got, _ = mcpCall(t, s, "list_terms", map[string]any{"taxonomy": "tags", "search": "cm", "limit": 1})
		if len(got["terms"].([]any)) != 1 || got["total"] != float64(1) {
			t.Errorf("search = %v", got)
		}
		got, isErr = mcpCall(t, s, "list_terms", map[string]any{"taxonomy": "nope"})
		if !isErr || got["code"] != "taxonomy_not_found" || !reflect.DeepEqual(got["taxonomies"], []any{"tags"}) {
			t.Errorf("unknown taxonomy = %v", got)
		}
		got, isErr = mcpCall(t, s, "list_terms", map[string]any{"taxonomy": "tags", "limit": 0})
		if !isErr || got["code"] != "invalid_arguments" || got["argument"] != "limit" {
			t.Errorf("limit 0 = %v", got)
		}

		// save_term: created, then changed in part.
		got, isErr = mcpCall(t, s, "save_term", map[string]any{"taxonomy": "tags", "title": "Go language", "data": map[string]any{"summary": "Simple."}})
		if isErr {
			t.Fatalf("save_term: %v", got)
		}
		term := got["term"].(map[string]any)
		if term["slug"] != "go-language" || term["title"] != "Go language" || term["count"] != float64(0) {
			t.Errorf("save_term derived = %v", term)
		}
		got, _ = mcpCall(t, s, "save_term", map[string]any{"taxonomy": "tags", "slug": "go", "title": "Go"})
		got, _ = mcpCall(t, s, "save_term", map[string]any{"taxonomy": "tags", "slug": "go", "data": map[string]any{"summary": "Small."}})
		term = got["term"].(map[string]any)
		if term["title"] != "Go" || term["count"] != float64(1) || !reflect.DeepEqual(term["data"], map[string]any{"summary": "Small."}) {
			t.Errorf("a partial save_term = %v", term)
		}
		got, isErr = mcpCall(t, s, "save_term", map[string]any{"taxonomy": "tags", "slug": "Bad Slug", "title": "x\ny", "data": map[string]any{"summary": strings.Repeat("x", 51)}})
		if !isErr || got["code"] != "validation_failed" || len(got["errors"].([]any)) != 3 || got["taxonomy"] != "tags" {
			t.Errorf("an invalid save_term = %v", got)
		}

		// rename_term: taken, merged.
		got, isErr = mcpCall(t, s, "rename_term", map[string]any{"taxonomy": "tags", "from": "golang", "to": "go"})
		if !isErr || got["code"] != "term_exists" || got["to"] != "go" {
			t.Errorf("rename onto a term = %v", got)
		}
		got, isErr = mcpCall(t, s, "rename_term", map[string]any{"taxonomy": "tags", "from": "golang", "to": "go", "merge": true})
		if isErr || got["merged"] != true || got["entries"] != float64(2) {
			t.Errorf("merge = %v", got)
		}
		if e, _ := s.cms.Entry(s.ctx(), first.ID); !reflect.DeepEqual(e.Data["topics"], []string{"go", "cms"}) {
			t.Errorf("first's topics = %#v", e.Data["topics"])
		}
		got, isErr = mcpCall(t, s, "rename_term", map[string]any{"taxonomy": "tags", "from": "nothing", "to": "else"})
		if !isErr || got["code"] != "term_not_found" {
			t.Errorf("rename of a missing term = %v", got)
		}

		// delete_term: from the entries too, unless told not to.
		got, isErr = mcpCall(t, s, "delete_term", map[string]any{"taxonomy": "tags", "slug": "cms", "remove_from_entries": false})
		if isErr || got["entries"] != float64(0) {
			t.Errorf("delete_term kept in the entries = %v", got)
		}
		if n, _ := s.cms.TermUsage(s.ctx(), "tags", "cms"); n != 1 {
			t.Errorf("remove_from_entries false changed the entries")
		}
		got, isErr = mcpCall(t, s, "delete_term", map[string]any{"taxonomy": "tags", "slug": "never-used"})
		if !isErr || got["code"] != "term_not_found" {
			t.Errorf("deleting a missing term = %v", got)
		}
		got, isErr = mcpCall(t, s, "delete_term", map[string]any{"taxonomy": "tags", "slug": "go"})
		if isErr || got["entries"] != float64(2) {
			t.Errorf("delete_term = %v", got)
		}
		if e, _ := s.cms.Entry(s.ctx(), first.ID); !reflect.DeepEqual(e.Data["topics"], []string{"cms"}) {
			t.Errorf("first's topics after the delete = %#v", e.Data["topics"])
		}
	})
}

// The MCP role limits the term tools, and read-only removes the ones that
// write.
func TestTheTaxonomyToolsFollowTheRoleAndReadOnly(t *testing.T) {
	t.Parallel()
	s := mcpTaxonomySite(t, "reader")
	s.tagged(t, "blog", "first", "", time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "go")

	if got, isErr := mcpCall(t, s, "list_terms", map[string]any{"taxonomy": "tags"}); isErr {
		t.Errorf("reader list_terms: %v", got)
	}
	for _, tc := range []struct {
		tool       string
		args       map[string]any
		permission string
	}{
		{"save_term", map[string]any{"taxonomy": "tags", "slug": "go", "title": "Go"}, "edit tags terms"},
		{"rename_term", map[string]any{"taxonomy": "tags", "from": "go", "to": "golang"}, "edit tags terms"},
		{"delete_term", map[string]any{"taxonomy": "tags", "slug": "go"}, "delete tags terms"},
	} {
		got, isErr := mcpCall(t, s, tc.tool, tc.args)
		if !isErr || got["code"] != "forbidden" || got["permission"] != tc.permission || got["taxonomy"] != "tags" {
			t.Errorf("%s as reader = %v, want forbidden %q", tc.tool, got, tc.permission)
		}
	}
	if n, _ := s.cms.TermUsage(s.ctx(), "tags", "go"); n != 1 {
		t.Errorf("a refused call changed the entries")
	}

	// writer may not even view the terms: list_taxonomies is empty.
	w := mcpTaxonomySite(t, "writer")
	got, _ := mcpCall(t, w, "list_taxonomies", map[string]any{})
	if len(got["taxonomies"].([]any)) != 0 {
		t.Errorf("writer list_taxonomies = %v", got)
	}
	got, isErr := mcpCall(t, w, "list_terms", map[string]any{"taxonomy": "tags"})
	if !isErr || got["code"] != "forbidden" || got["permission"] != "view tags terms" {
		t.Errorf("writer list_terms = %v", got)
	}

	ro := mcpTaxonomySite(t, "", laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))
	res := rpc(ro.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`).AssertOK()
	for _, name := range []string{"save_term", "rename_term", "delete_term"} {
		if strings.Contains(res.Body, `"name":"`+name+`"`) {
			t.Errorf("read-only serves %s", name)
		}
	}
	if !strings.Contains(res.Body, `"name":"list_terms"`) || !strings.Contains(res.Body, `"name":"list_taxonomies"`) {
		t.Errorf("read-only lacks the read tools: %s", res.Body)
	}
}

// get_term reads one term without saving it: a stored one with its data
// and version, an implicit one with its count, and none as an error.
func TestGetTermReadsATermWithoutSavingIt(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := mcpTaxonomySite(t, "", append([]laraveltest.Option{laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"})}, driver...)...)
		s.tagged(t, "blog", "first", "", time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "golang")

		got, isErr := mcpCall(t, s, "get_term", map[string]any{"taxonomy": "tags", "slug": "golang"})
		term, _ := got["term"].(map[string]any)
		if isErr || term["slug"] != "golang" || term["count"] != float64(1) || term["version"] == nil {
			t.Fatalf("get_term = %v", got)
		}
		list, _ := mcpCall(t, s, "list_terms", map[string]any{"taxonomy": "tags"})
		listed := list["terms"].([]any)[0].(map[string]any)
		if listed["stored"] != false || listed["version"] != term["version"] {
			t.Errorf("get_term stored the term or gave another version: %v, %v", listed, term)
		}
		got, isErr = mcpCall(t, s, "get_term", map[string]any{"taxonomy": "tags", "slug": "never-used"})
		if !isErr || got["code"] != "term_not_found" {
			t.Errorf("get_term of a missing term = %v", got)
		}
	})
}
