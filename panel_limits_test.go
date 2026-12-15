package skriveri_test

import (
	"fmt"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// A replicator or grid may hold content.MaxListItems items, and the panel
// counts every member of its JSON body against the framework's field
// limit, so the routes that save content take limits sized for a full
// list: the framework's default of 1000 fields refused a page of about 170
// sets with a 413.
func TestThePanelSavesAFullListOfSetsAndRows(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		bp := docsBlueprint()
		bp.Fields[4].Config = nil // no max_sets: only the hard cap of 500 applies
		if err := saveBlueprint(s, bp); err != nil {
			t.Fatal(err)
		}
		blocks := make([]any, content.MaxListItems)
		for i := range blocks {
			blocks[i] = map[string]any{"type": "image", "caption": fmt.Sprintf("c%d", i), "photo": []any{"a.png"}, "taken": "2024-01-01"}
		}

		// Creating an entry.
		body := payload("big", "published", nil, map[string]any{"title": "Big", "blocks": blocks})
		res := asInertia(s.with("all")).WithoutRedirects().From("/cp/collections/docs/create").
			PostBody("/cp/collections/docs", "application/json", jsonBody(t, body))
		if res.Status != 302 && res.Status != 303 {
			t.Fatalf("create: status %d, want a redirect: %s", res.Status, res.Body)
		}
		created, err := s.cms.EntryBySlug(s.ctx(), "docs", "big")
		if err != nil {
			t.Fatal(err)
		}
		id := created.ID
		if got := s.entryData(t, id)["blocks"].([]any); len(got) != content.MaxListItems {
			t.Fatalf("created entry holds %d sets, want %d", len(got), content.MaxListItems)
		}

		// Updating it, with the data the edit page itself sends.
		edit := "/cp/collections/docs/" + id
		page := asInertia(s.with("all")).Get(edit).AssertOK()
		data := page.Prop[map[string]any]("entry.data")
		data["title"] = "Bigger"
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("big", "published", nil, data)))).
			AssertRedirect(edit)
		got := s.entryData(t, id)
		if got["title"] != "Bigger" || len(got["blocks"].([]any)) != content.MaxListItems {
			t.Errorf("updated entry: title %v, %d sets", got["title"], len(got["blocks"].([]any)))
		}

		// A global set's grid.
		rows := make([]any, content.MaxListItems)
		for i := range rows {
			rows[i] = map[string]any{"label": fmt.Sprintf("l%d", i), "page": []any{id}}
		}
		token := asInertia(s.with("all")).Get("/cp/globals/settings").AssertOK().Prop[string]("live_version")
		asInertia(s.with("all")).WithoutRedirects().From("/cp/globals/settings").
			PutBody("/cp/globals/settings", "application/json", jsonBody(t, map[string]any{"version": token, "data": map[string]any{"links": rows}})).
			AssertRedirect("/cp/globals/settings")
	})
}

// The raised limits belong to the routes that save content only.
func TestTheLimitsForContentDoNotReachOtherPanelRoutes(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	var items []any
	for range 1100 {
		items = append(items, "x")
	}
	// A route that takes no content data keeps the framework's limit of
	// 1000 fields.
	res := asInertia(s.with("all")).WithoutRedirects().
		PostBody("/cp/taxonomies/tags/anything/rename", "application/json", jsonBody(t, map[string]any{"title": "x", "pad": items}))
	if res.Status != 413 {
		t.Errorf("status %d, want 413: %s", res.Status, res.Body)
	}
}
