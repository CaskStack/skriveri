package storagetest

import (
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// testFullText exercises whole words across different fields and repeated
// rows. The same query must still work while a changed blueprint leaves
// an index stale and after the collection has been reindexed.
func testFullText(t *testing.T, s *suite) {
	bp := SearchBlueprint()
	if err := s.store.Blueprints().Save(s.ctx, bp); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Collections().Save(s.ctx, &content.Collection{Handle: bp.Handle, Blueprint: bp.Handle}); err != nil {
		t.Fatal(err)
	}
	for slug, data := range searchRows() {
		if err := s.entries().Save(s.ctx, &content.Entry{Collection: bp.Handle, Slug: slug, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	fields := []string{"slug", "title", "hero", "cast", "blocks"}
	base := content.NewQuery(bp.Handle).WithFullText(true).OrderBy("slug", content.Asc)
	check := func(q content.EntryQuery, want string) {
		t.Helper()
		if got := strings.Join(s.query(t, q), " "); got != want {
			t.Errorf("%s: got [%s], want [%s]", describeQuery(q), got, want)
		}
	}
	for _, tc := range []struct {
		text   string
		hidden bool
		want   string
	}{
		{"  ", false, "blocks dated grid hero hidden none"},
		{"* / %_", true, ""},
		{"kicker ÆRØSKØBING plain kicker", false, "hero"},
		{"straße Ingrid", false, "grid"},
		{"Words—SØREN **body**", false, "blocks"},
		{"level søre", false, ""},
		{"missing body", false, ""},
		{"news secret", false, ""},
		{"news secret", true, "hidden"},
		{"deep", true, "hero hidden"},
		{"2024", true, ""},
		{"picture", true, ""},
		{"columns", true, ""},
		{"true", true, ""},
		{"lead", true, ""},
		{"zebra", true, ""},
	} {
		check(base.WithSearch(tc.text, fields...).WithSearchHidden(tc.hidden), tc.want)
	}
	check(base.WithSearch("level", "hero"), "")
	check(base.WithSearch("level", "blocks"), "blocks")
	check(base.WithSearch("søren", "blocks").WithFullText(false), "blocks")
	check(base.WithSearch("søren", "blocks").WithSearchHidden(true), "blocks")
	// Drop the quote attribution field. Its text must immediately disappear
	// from searches even when a driver still holds the old index.
	bp.Fields[3].Sets[1].Fields = bp.Fields[3].Sets[1].Fields[1:]
	if err := s.store.Blueprints().Save(s.ctx, bp); err != nil {
		t.Fatal(err)
	}
	check(base.WithSearch("søren", "blocks"), "")
	check(base.WithSearch("level", "blocks"), "blocks")
	if re, ok := s.entries().(storage.EntryReindexer); ok {
		if _, err := re.Reindex(s.ctx, bp.Handle); err != nil {
			t.Fatal(err)
		}
		check(base.WithSearch("søren", "blocks"), "")
		check(base.WithSearch("level", "blocks"), "blocks")
	}

	// Counts are unpaged and scoped, even when sites share a slug.
	data := map[string]any{"title": "The 海 42"}
	en := s.save(t, "blog", "go-one", content.StatusPublished, data)
	s.saveIn(t, "blog", "no", en.ID, "go-one", content.StatusPublished, data)
	s.save(t, "blog", "go-two", content.StatusDraft, data)
	s.save(t, "blog", "go-three", content.StatusPublished, data)
	s.save(t, "pages", "go-four", content.StatusPublished, data)
	q := content.NewQuery("blog").WithFullText(true).WithSearch("42 Go 海 the").OrderBy("slug", content.Desc)
	check(q, "go-two go-three go-one")
	check(q.WithSite("no"), "go-one")
	page := q.WithStatus(content.StatusPublished).WithLimit(1).WithOffset(1)
	check(page, "go-one")
	for site, want := range map[string]int{"": 2, "no": 1, content.AllSites: 3} {
		if n, err := s.entries().Count(s.ctx, page.WithSite(site)); err != nil || n != want {
			t.Errorf("site %q: Count = %d, %v, want %d", site, n, err, want)
		}
	}
}
