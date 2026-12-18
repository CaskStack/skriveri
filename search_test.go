package skriveri_test

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// searchDocs saves three docs: one whose text sits in a nested, visible
// block, one in a hidden block, and one with neither.
func searchDocs(t *testing.T, s *site) {
	t.Helper()
	s.save(t, &content.Entry{Collection: "docs", Slug: "shown", Data: map[string]any{"title": "Shown", "blocks": []any{
		map[string]any{"type": "text", "body": "Intro"},
		map[string]any{"type": "image", "caption": "Zanzibar sunset"},
	}}})
	s.save(t, &content.Entry{Collection: "docs", Slug: "secret", Data: map[string]any{"title": "Secret", "blocks": []any{
		map[string]any{"type": "quote", "enabled": false, "cite": "Quetzalcoatl"},
	}}})
	s.save(t, &content.Entry{Collection: "docs", Slug: "plain", Data: map[string]any{"title": "Plain", "address": map[string]any{"city": "Oslo"}}})
}

func TestSearchFindsTextInsideStructuredFieldsOnEverySurface(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		searchDocs(t, s)

		for _, tc := range []struct{ text, want string }{
			{"zanzibar", "shown"},
			{"SUNSET", "shown"},
			{"quetzalcoatl", "secret"},
			{"oslo", "plain"},
			{"nothing-like-this", ""},
		} {
			// The service layer.
			got, total, err := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), tc.text)
			if err != nil || strings.Join(slugsOf(got), " ") != tc.want || total != len(got) {
				t.Errorf("SearchEntries(%q) = %v of %d, %v; want [%s]", tc.text, slugsOf(got), total, err, tc.want)
			}

			// The panel's list.
			page := asInertia(s.with("all")).Get("/cp/collections/docs?search=" + tc.text).AssertOK()
			if tc.want == "" {
				page.AssertProp("pagination.total", 0)
			} else {
				page.AssertProp("pagination.total", 1).AssertProp("entries.0.slug", tc.want)
			}

			// The console.
			list := decode[[]map[string]any](t, s.Command("skriveri:entries docs --json --search="+tc.text).AssertSuccessful())
			if tc.want == "" && len(list) != 0 || tc.want != "" && (len(list) != 1 || list[0]["slug"] != tc.want) {
				t.Errorf("skriveri:entries --search=%q = %v; want [%s]", tc.text, list, tc.want)
			}

			// The MCP tool.
			out, isErr := mcpCall(t, s, "list_entries", map[string]any{"collection": "docs", "search": tc.text})
			entries, _ := out["entries"].([]any)
			if isErr || (tc.want == "") != (len(entries) == 0) || len(entries) > 1 || out["total"] != float64(len(entries)) {
				t.Errorf("list_entries search(%q) = %v (error %v); want [%s]", tc.text, out, isErr, tc.want)
			} else if len(entries) == 1 && entries[0].(map[string]any)["slug"] != tc.want {
				t.Errorf("list_entries search(%q) = %v; want [%s]", tc.text, out, tc.want)
			}
		}

		// Still the slug and the title, with a text that is blank or in
		// neither.
		got, _, err := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "  SEC ")
		if err != nil || len(got) != 1 || got[0].Slug != "secret" {
			t.Errorf("a slug and title search found %v, %v", slugsOf(got), err)
		}
		all, total, err := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "")
		if err != nil || len(all) != 3 || total != 3 {
			t.Errorf("a blank search found %d of %d, %v", len(all), total, err)
		}

		// Text in a hidden block is found by those, and not by a query
		// that leaves SearchHidden off, which is what the public site
		// runs.
		q := content.NewQuery("docs").WithSearch("quetzalcoatl", "blocks")
		got, err = s.cms.Entries(s.ctx(), q)
		if err != nil || len(got) != 0 {
			t.Errorf("a search without SearchHidden found %v, %v", slugsOf(got), err)
		}
		got, err = s.cms.Entries(s.ctx(), q.WithSearchHidden(true))
		if err != nil || len(got) != 1 || got[0].Slug != "secret" {
			t.Errorf("a search with SearchHidden found %v, %v", slugsOf(got), err)
		}
	})
}

func slugsOf(entries []*content.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Slug
	}

	return out
}

func TestSearchIgnoresTheUnknownSetOfAKeptEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		doc := keptDoc(t, s)

		// The known blocks are found, the unknown video's text is not:
		// the blueprint no longer describes it and the site never shows it.
		for text, want := range map[string]int{"before": 1, "after": 1, "example.com": 0, "video": 0} {
			got, total, err := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), text)
			if err != nil || len(got) != want || total != want || want == 1 && got[0].ID != doc.ID {
				t.Errorf("SearchEntries(%q) = %v of %d, %v; want %d", text, slugsOf(got), total, err, want)
			}
		}
		out, isErr := mcpCall(t, s, "list_entries", map[string]any{"collection": "docs", "search": "example.com"})
		if isErr || out["total"] != float64(0) {
			t.Errorf("list_entries search for the unknown set's text = %v (error %v)", out, isErr)
		}

		// A save that keeps the set does not start indexing it.
		doc.Data["title"] = "Retitled"
		if _, err := s.cms.SaveEntry(s.ctx(), doc); err != nil {
			t.Fatal(err)
		}
		if got, _, _ := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "example.com"); len(got) != 0 {
			t.Errorf("after a save, the unknown set's text is found in %v", slugsOf(got))
		}
		if got, _, _ := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "retitled"); len(got) != 1 {
			t.Errorf("after a save, the new title is found in %v", slugsOf(got))
		}
		if n, err := s.cms.ReindexSearch(s.ctx(), "docs"); err != nil || n != 0 {
			t.Errorf("ReindexSearch = %d, %v; want nothing to change", n, err)
		}
	})
}

func TestTheSearchReindexCommand(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		searchDocs(t, s)

		// Entries saved through the service are indexed already, and the
		// flat-file driver has no index: nothing changes either way.
		out := decode[map[string]any](t, s.Command("skriveri:search:reindex docs --json").AssertSuccessful())
		if out["collection"] != "docs" || out["reindexed"] != float64(0) {
			t.Errorf("reindex docs = %v", out)
		}
		out = decode[map[string]any](t, s.Command("skriveri:search:reindex --json").AssertSuccessful())
		if out["collection"] != "" || out["reindexed"] != float64(0) {
			t.Errorf("reindex all = %v", out)
		}
		s.Command("skriveri:search:reindex docs").AssertSuccessful().AssertErrorOutputContains("Reindexed 0 entries")

		// An unknown collection says what to do.
		bad := decode[map[string]any](t, s.Command("skriveri:search:reindex nowhere --json").AssertExitCode(1))
		if e, _ := bad["error"].(map[string]any); e["code"] != "collection_not_found" {
			t.Errorf("reindex nowhere = %v", bad)
		}

		// Searches give the same answers after.
		if got, _, _ := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "zanzibar"); len(got) != 1 {
			t.Errorf("after a reindex, a search found %v", slugsOf(got))
		}
		if _, err := s.cms.ReindexSearch(s.ctx(), "nowhere"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("ReindexSearch(nowhere) = %v, want not found", err)
		}
	})
}

func TestTheSearchReindexCommandRebuildsStaleRows(t *testing.T) {
	t.Parallel()
	s := patchSite(t, "", onDatabase()...)
	searchDocs(t, s)

	// Rows indexed before the search column held nested text: searches
	// are still right, and the command brings the rows up to date.
	if _, err := db.Exec(s.ctx(), "update "+database.Table+" set search = null"); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "zanzibar"); err != nil || len(got) != 1 {
		t.Fatalf("a search of stale rows found %v, %v", slugsOf(got), err)
	}
	out := decode[map[string]any](t, s.Command("skriveri:search:reindex docs --json").AssertSuccessful())
	if out["reindexed"] != float64(3) {
		t.Errorf("reindex = %v, want the 3 docs", out)
	}
	out = decode[map[string]any](t, s.Command("skriveri:search:reindex --json").AssertSuccessful())
	if out["reindexed"] != float64(0) {
		t.Errorf("a second reindex = %v", out)
	}
	if got, _, err := s.cms.SearchEntries(s.ctx(), content.NewQuery("docs"), "quetzalcoatl"); err != nil || len(got) != 1 {
		t.Errorf("a search after the reindex found %v, %v", slugsOf(got), err)
	}
}

// A search naming a field that was a replicator when the docs were saved,
// and is now a text field, gone, a field of an application's own type, or
// an application's own grid, answers as the evaluator does on both
// drivers: the stored value is a list of blocks, which only a compound
// field of the current definition searches inside.
func TestSearchAFieldWhoseShapeChangedAfterSaving(t *testing.T) {
	t.Parallel()
	links := []content.Field{{Handle: "caption", Type: "text"}}
	for name, tc := range map[string]struct {
		f    *content.Field
		want string
	}{
		"now text":                  {&content.Field{Handle: "blocks", Type: "text"}, ""},
		"removed":                   {nil, ""},
		"now an application's":      {&content.Field{Handle: "blocks", Type: "color"}, ""},
		"now an application's grid": {&content.Field{Handle: "blocks", Type: "links", Fields: links}, "shown"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
				s := structuredSiteWith(t, []content.FieldType{colorType{}, linksType{}}, driver...)
				searchDocs(t, s)
				st, err := s.cms.Store()
				if err != nil {
					t.Fatal(err)
				}
				bp := docsBlueprint()
				var fields []content.Field
				for _, f := range bp.Fields {
					switch {
					case f.Handle != "blocks":
						fields = append(fields, f)
					case tc.f != nil:
						fields = append(fields, *tc.f)
					}
				}
				bp.Fields = fields
				if err := st.Blueprints().Save(s.ctx(), bp); err != nil {
					t.Fatal(err)
				}
				got, err := s.cms.Entries(s.ctx(), content.NewQuery("docs").WithSearch("zanzibar", "title", "blocks"))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Join(slugsOf(got), " ") != tc.want {
					t.Errorf("a search for text a block held = %v; want [%s], as the evaluator finds", slugsOf(got), tc.want)
				}
			})
		})
	}
}

func TestListEntriesRejectsFiltersThatCannotMatch(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		searchDocs(t, s)

		for name, where := range map[string]map[string]any{
			"unknown field":  {"field": "titel", "op": "eq", "value": "Shown"},
			"number on text": {"field": "title", "op": "eq", "value": 5},
			"list element":   {"field": "title", "op": "in", "value": []any{"Shown", true}},
			"number on slug": {"field": "slug", "op": "eq", "value": 5},
		} {
			out, isErr := mcpCall(t, s, "list_entries", map[string]any{"collection": "docs", "where": []any{where}})
			if !isErr || out["code"] != "invalid_query" {
				t.Errorf("%s: list_entries = %v (error %v); want invalid_query", name, out, isErr)
			}
		}

		out, isErr := mcpCall(t, s, "list_entries", map[string]any{"collection": "docs", "where": []any{
			map[string]any{"field": "title", "op": "eq", "value": "Shown"},
		}})
		if isErr || out["total"] != float64(1) {
			t.Errorf("list_entries by title = %v (error %v); want one entry", out, isErr)
		}
	})
}
