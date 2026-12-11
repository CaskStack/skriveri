package skriveri_test

import (
	"fmt"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// spied wraps the site's store in a spy.
func spied(t *testing.T, s *site) *spyStore {
	t.Helper()
	spy := &spyStore{}
	if err := skriveri.WrapStore(s.cms, func(st storage.Store) storage.Store {
		spy.Store = st
		return spy
	}); err != nil {
		t.Fatal(err)
	}

	return spy
}

// nestedTermSite is a term site whose blog collection nests its terms
// field, so a term's page scans it.
func nestedTermSite(t *testing.T, driver ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	writeFile(t, dir, "blueprints/blog.yaml", nestedBlogYAML)

	return termSiteIn(t, dir, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route) }, driver...)
}

// fillBlog stores n public blog entries that hold "go" inside a block.
func fillBlog(t *testing.T, s *site, n int) {
	t.Helper()
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		e := &content.Entry{ID: content.NewID(), Collection: "blog", Slug: fmt.Sprintf("p%04d", i), Status: content.StatusPublished, Date: day.AddDate(0, 0, -1), CreatedAt: day, UpdatedAt: day,
			Data: obj{"title": "P", "blocks": []any{obj{"type": "text", "topics": []any{"go"}}}}}
		if err := st.Entries().Save(s.ctx(), e); err != nil {
			t.Fatal(err)
		}
	}
}

// A term's page reads a collection that nests the terms field once, however
// many pages the collection has, and a scheduled entry changes neither
// that nor what the page shows.
func TestTermPageReadsTheCollectionOnce(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedTermSite(t, driver...)
		s.TravelTo(day)
		fillBlog(t, s, 450)
		spy := spied(t, s)
		s.Get("/tags/go").AssertOK().AssertSeeHTML(`450 in all`)

		// A scheduled entry, a draft, and a disabled block that hold the term.
		s.save(t, &content.Entry{Collection: "blog", Slug: "future", Date: day.AddDate(0, 0, 5), Data: obj{"title": "F", "blocks": []any{obj{"type": "text", "topics": []any{"go"}}}}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "draft", Status: content.StatusDraft, Data: obj{"title": "D", "topics": []any{"go"}}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "off", Date: day.AddDate(0, 0, -1), Data: obj{"title": "O", "blocks": []any{obj{"type": "text", "enabled": false, "topics": []any{"go"}}}}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "top", Date: day.AddDate(0, 0, -1), Data: obj{"title": "T", "topics": []any{"go"}}})

		spy.reset()
		s.Get("/tags/go").AssertOK().
			AssertSeeHTML(`451 in all`).
			AssertDontSee("[future]").
			AssertDontSee("[draft]").
			AssertDontSee("[off]")
		if n := spy.fullLoads("blog"); n > 1 {
			t.Errorf("the page loaded the whole blog collection %d times, want at most 1", n)
		}
	})
}

// A view that asks for several terms counts the public entries once.
func TestSkriveriTermCountsOncePerRender(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeTaxonomyConfig(t, dir)
		s := termSiteIn(t, dir, func(route *routing.Router, cms *skriveri.CMS) {
			route.View("/one", "one", nil)
			route.View("/many", "many", nil)
		}, driver...)
		s.TravelTo(day)
		tagContent(t, s)
		spy := spied(t, s)

		s.Get("/one").AssertOK().AssertSee("go:3")
		one := spy.reads()
		spy.reset()
		s.Get("/many").AssertOK().AssertSee("go:3").AssertSee("cms:1")
		if many := spy.reads(); many != one {
			t.Errorf("a view with five skriveriTerm calls made %d store reads, one call made %d", many, one)
		}
	})
}
