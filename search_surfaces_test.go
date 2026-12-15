package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"
)

func TestFullTextEntrySurfaces(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		searchDocs(t, s)
		asInertia(s.with("all")).Get("/cp/collections/docs?search=SUNSET+shown&full_text=1&status=published").AssertOK().
			AssertProp("filters.full_text", true).AssertProp("pagination.total", 1).AssertProp("entries.0.slug", "shown")
		asInertia(s.with("all")).Get("/cp/collections/docs?search=SUNSET+shown").AssertOK().AssertProp("filters.full_text", false).AssertProp("pagination.total", 0)
		asInertia(s.with("all")).Get("/cp/collections/docs?search=sun&full_text=1").AssertOK().AssertProp("pagination.total", 0)
		list := decode[[]map[string]any](t, s.Command("skriveri:entries docs --json --full-text --search=SUNSET-shown").AssertSuccessful())
		if len(list) != 1 || list[0]["slug"] != "shown" {
			t.Fatalf("console full-text result %v", list)
		}
		out, isErr := mcpCall(t, s, "list_entries", map[string]any{"collection": "docs", "search": "Quetzalcoatl secret", "full_text": true})
		rows, _ := out["entries"].([]any)
		if isErr || len(rows) != 1 || rows[0].(map[string]any)["slug"] != "secret" || out["total"] != float64(1) {
			t.Fatalf("MCP full-text result %v (error %v)", out, isErr)
		}
	})
}
