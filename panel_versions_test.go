package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// TestMenusPageTreesAndTermsRequireTheOriginalVersion: a save from the
// panel names the version its page was read at, so a stale page cannot
// overwrite a newer save.
func TestMenusPageTreesAndTermsRequireTheOriginalVersion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyPanelSite(t, driver...)
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		col, err := st.Collections().Find(s.ctx(), "blog")
		if err != nil {
			t.Fatal(err)
		}
		col.Tree = true
		if err := st.Collections().Save(s.ctx(), col); err != nil {
			t.Fatal(err)
		}
		a := s.post(t, "alpha", "Alpha", content.StatusPublished)
		b := s.post(t, "beta", "Beta", content.StatusPublished)
		super := s.with("super")
		asInertia(super).WithoutRedirects().PostBody("/cp/navigation", "application/json", jsonBody(t, map[string]any{"handle": "main", "title": "Main", "items": []any{}})).
			AssertRedirect("/cp/navigation/main/edit")
		asInertia(super).WithoutRedirects().PostBody("/cp/taxonomies/tags", "application/json", jsonBody(t, map[string]any{"slug": "go", "title": "Go", "data": map[string]any{}})).
			AssertRedirect("/cp/taxonomies/tags/go")

		titles := []string{"Missing", "First", "Second", "Combined"}
		order := [][]string{{a.ID, b.ID}, {b.ID, a.ID}, {a.ID, b.ID}, {a.ID, b.ID}}
		for _, tc := range []struct {
			name, page, put, prop string
			body                  func(i int) map[string]any
			want                  func(i int) any
		}{
			{"menu", "/cp/navigation/main/edit", "/cp/navigation/main", "menu.title",
				func(i int) map[string]any {
					return map[string]any{"handle": "main", "title": titles[i], "items": []any{}}
				},
				func(i int) any { return titles[i] }},
			{"page tree", "/cp/collections/blog/tree", "/cp/collections/blog/tree", "items.0.entry",
				func(i int) map[string]any {
					return map[string]any{"items": []any{map[string]any{"entry": order[i][0]}, map[string]any{"entry": order[i][1]}}}
				},
				func(i int) any { return order[i][0] }},
			{"term", "/cp/taxonomies/tags/go", "/cp/taxonomies/tags/go", "term.title",
				func(i int) map[string]any { return map[string]any{"title": titles[i], "data": map[string]any{}} },
				func(i int) any { return titles[i] }},
		} {
			read := func() string { return asInertia(super).Get(tc.page).AssertOK().Prop[string]("live_version") }
			original := read()
			if original == "" {
				t.Fatalf("the %s page has no live_version", tc.name)
			}
			asJSON(super).PutJSON(tc.put, tc.body(0)).AssertStatus(409).AssertJSONPath("code", "version_conflict")
			asInertia(super).WithoutRedirects().From(tc.page).PutBody(tc.put, "application/json", jsonBody(t, versioned(original, tc.body(1)))).AssertRedirect(tc.page)
			current := read()
			if current == original || current == "" {
				t.Fatalf("the %s's live_version after a save = %q, was %q", tc.name, current, original)
			}
			asInertia(super).WithoutRedirects().From(tc.page).PutBody(tc.put, "application/json", jsonBody(t, versioned(original, tc.body(2)))).AssertRedirectBackWithErrors("version_conflict")
			asInertia(super).Get(tc.page).AssertProp(tc.prop, tc.want(1)).AssertProp("live_version", current)
			asInertia(super).WithoutRedirects().From(tc.page).PutBody(tc.put, "application/json", jsonBody(t, versioned(current, tc.body(3)))).AssertRedirect(tc.page)
			asInertia(super).Get(tc.page).AssertProp(tc.prop, tc.want(3))
		}
	})
}
