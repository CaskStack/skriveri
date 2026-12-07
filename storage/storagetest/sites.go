package storagetest

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Sites: an entry and a global set's values belong to one site. Stores
// keep the default site as an empty Site and any other site by its handle,
// and do not need to know which sites exist.

// saveIn saves a new entry with validated data in a site, with an origin,
// and returns it.
func (s *suite) saveIn(t *testing.T, collection, site, origin, slug string, status content.Status, data map[string]any) *content.Entry {
	t.Helper()
	e := &content.Entry{Collection: collection, Site: site, Origin: origin, Slug: slug, Status: status, Data: s.valid(t, collection, data)}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatalf("saving %s/%s in site %q: %v", collection, slug, site, err)
	}
	return e
}

// testSiteEntries checks that slugs are unique per collection and site,
// that an entry keeps its site and origin, that slug lookups and queries
// see one site (or every site with AllSites), and that an entry can move
// between sites.
func testSiteEntries(t *testing.T, s *suite) {
	en := s.save(t, "blog", "hello", content.StatusPublished, map[string]any{"title": "Hello"})
	no := s.saveIn(t, "blog", "no", en.ID, "hello", content.StatusDraft, map[string]any{"title": "Hei"})
	sv := s.saveIn(t, "blog", "sv", en.ID, "hej", content.StatusPublished, map[string]any{"title": "Hej"})
	s.saveIn(t, "pages", "no", "", "om", "", map[string]any{"title": "Om oss"})

	got := s.find(t, no.ID)
	if got.Site != "no" || got.Origin != en.ID || got.Slug != "hello" || got.Data["title"] != "Hei" {
		t.Errorf("localisation read back as site %q origin %q slug %q data %v", got.Site, got.Origin, got.Slug, got.Data)
	}
	if got := s.find(t, en.ID); got.Site != "" || got.Origin != "" {
		t.Errorf("original read back with site %q, origin %q; want both empty", got.Site, got.Origin)
	}

	// The same slug in another site is free; in the same site it is taken.
	dup := &content.Entry{Collection: "blog", Site: "no", Slug: "hello", Data: s.valid(t, "blog", map[string]any{"title": "Dup"})}
	err := s.entries().Save(s.ctx, dup)
	var taken *storage.SlugTakenError
	if !errors.As(err, &taken) || taken.Collection != "blog" || taken.Site != "no" || taken.Slug != "hello" || taken.ID != no.ID {
		t.Fatalf("duplicate slug in site no: %v (%+v), want a *SlugTakenError naming the site and %s", err, taken, no.ID)
	}
	if !strings.Contains(err.Error(), `site "no"`) {
		t.Errorf("SlugTakenError %q does not name the site", err)
	}

	// Slug lookups see one site.
	if e, err := s.entries().FindBySlug(s.ctx, "blog", "hello"); err != nil || e.ID != en.ID {
		t.Errorf("FindBySlug(blog, hello) = %v, %v; want the default site's %s", e, err, en.ID)
	}
	if e, err := s.entries().FindBySlugInSite(s.ctx, "blog", "", "hello"); err != nil || e.ID != en.ID {
		t.Errorf("FindBySlugInSite(blog, \"\", hello) = %v, %v; want %s", e, err, en.ID)
	}
	if e, err := s.entries().FindBySlugInSite(s.ctx, "blog", "no", "hello"); err != nil || e.ID != no.ID {
		t.Errorf("FindBySlugInSite(blog, no, hello) = %v, %v; want %s", e, err, no.ID)
	}
	_, err = s.entries().FindBySlugInSite(s.ctx, "blog", "no", "hej")
	var nf *storage.NotFoundError
	if !errors.As(err, &nf) || nf.Key != "blog/no/hej" {
		t.Errorf("FindBySlugInSite(blog, no, hej) = %v, want a *NotFoundError with key blog/no/hej", err)
	}
	if _, err := s.entries().FindBySlug(s.ctx, "blog", "hej"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("FindBySlug(blog, hej) found sv's entry in the default site: %v", err)
	}

	// Queries see one site, or every site.
	for _, tc := range []struct {
		site string
		want []string
	}{
		{"", []string{en.ID}},
		{"no", []string{no.ID}},
		{"sv", []string{sv.ID}},
		{"de", nil},
		{content.AllSites, sortedIDs(en.ID, no.ID, sv.ID)},
	} {
		q := content.NewQuery("blog").WithSite(tc.site)
		found, err := s.entries().Query(s.ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if got := entryIDs(found); !slices.Equal(got, tc.want) {
			t.Errorf("Query in site %q = %v, want %v", tc.site, got, tc.want)
		}
		if n, err := s.entries().Count(s.ctx, q); err != nil || n != len(tc.want) {
			t.Errorf("Count in site %q = %d, %v; want %d", tc.site, n, err, len(tc.want))
		}
	}
	// Origin is an attribute: the localisations of an entry, in any site.
	q := content.NewQuery("blog").WithSite(content.AllSites).Where(content.AttrOrigin, content.Eq, en.ID)
	if found, err := s.entries().Query(s.ctx, q); err != nil || !slices.Equal(entryIDs(found), sortedIDs(no.ID, sv.ID)) {
		t.Errorf("Query origin = %s: %v, %v", en.ID, entryIDs(found), err)
	}
	q = content.NewQuery("blog").WithSite(content.AllSites).Where(content.AttrOrigin, content.Ne, en.ID)
	if found, err := s.entries().Query(s.ctx, q); err != nil || !slices.Equal(entryIDs(found), []string{en.ID}) {
		t.Errorf("Query origin ne %s: %v, %v; want only the original, whose origin is missing", en.ID, entryIDs(found), err)
	}
	if _, err := s.entries().Query(s.ctx, content.NewQuery("blog").WithSite("No Site")); err == nil {
		t.Error("a query with an invalid site handle was accepted")
	}

	// An unchanged save writes nothing, whatever the site.
	again := s.find(t, no.ID)
	before := again.UpdatedAt
	if err := s.entries().Save(s.ctx, again); err != nil || !again.UpdatedAt.Equal(before) {
		t.Errorf("unchanged save of a localisation: %v, updated_at %v → %v", err, before, again.UpdatedAt)
	}
	// Changing only the origin is a change.
	again.Origin = ""
	if err := s.entries().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if got := s.find(t, no.ID); got.Origin != "" {
		t.Errorf("origin after clearing it: %q", got.Origin)
	}

	// Moving an entry to another site frees its slug in the old one.
	moved := s.find(t, sv.ID)
	moved.Site = "no"
	if err := s.entries().Save(s.ctx, moved); err != nil {
		t.Fatal(err)
	}
	if e, err := s.entries().FindBySlugInSite(s.ctx, "blog", "no", "hej"); err != nil || e.ID != sv.ID {
		t.Errorf("after moving to site no: %v, %v", e, err)
	}
	if _, err := s.entries().FindBySlugInSite(s.ctx, "blog", "sv", "hej"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("the moved entry is still in site sv: %v", err)
	}

	// An invalid site or origin is refused.
	for _, bad := range []*content.Entry{
		{Collection: "blog", Site: "No Site", Slug: "x"},
		{Collection: "blog", Site: "values", Slug: "x"},
		{Collection: "blog", Origin: "not-an-id", Slug: "x"},
	} {
		var verr *content.ValidationError
		if err := s.entries().Save(s.ctx, bad); !errors.As(err, &verr) {
			t.Errorf("Save(site %q, origin %q) = %v, want a *content.ValidationError", bad.Site, bad.Origin, err)
		}
	}

	// Deleting a collection counts the entries of every site.
	if err := s.store.Collections().Delete(s.ctx, "pages"); !errors.Is(err, storage.ErrCollectionNotEmpty) {
		t.Errorf("deleting pages, whose only entry is in site no: %v, want ErrCollectionNotEmpty", err)
	}
}

// testSiteCountItems checks that CountItems counts one site's entries, or
// every site's.
func testSiteCountItems(t *testing.T, s *suite) {
	s.saveMatrix(t)
	for _, row := range matrixRows()[:4] {
		e := &content.Entry{Collection: "matrix", Site: "no", Slug: row.slug, Status: row.status, Data: row.data}
		if err := s.entries().Save(s.ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.entries().Query(s.ctx, content.NewQuery("matrix").WithSite(content.AllSites))
	if err != nil {
		t.Fatal(err)
	}
	for _, site := range []string{"", "no", "de", content.AllSites} {
		q := content.NewQuery("matrix").WithSite(site)
		got, err := s.entries().CountItems(s.ctx, q, "topics")
		if err != nil {
			t.Fatal(err)
		}
		want := content.CountItems(q.Apply(all), "topics")
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("CountItems(topics) in site %q = %v, want %v", site, got, want)
		}
	}
}

// testSiteQueryMatrix runs conditions, searches, and orders with a site
// in play over the matrix's entries saved in two sites, and compares each
// answer with the evaluator's: SQL must scope by site as Match does.
func testSiteQueryMatrix(t *testing.T, s *suite) {
	s.saveMatrix(t)
	originals, err := s.entries().Query(s.ctx, content.NewQuery("matrix"))
	if err != nil {
		t.Fatal(err)
	}
	bySlug := map[string]string{}
	for _, e := range originals {
		bySlug[e.Slug] = e.ID
	}
	for i, row := range matrixRows() {
		if i%4 == 3 {
			continue // Not every entry is translated.
		}
		origin := bySlug[row.slug]
		if i%5 == 4 {
			origin = "" // An entry only in site no.
		}
		data := content.CloneData(row.data)
		if title, ok := data["title"].(string); ok {
			data["title"] = title + " (no)"
		}
		e := &content.Entry{Collection: "matrix", Site: "no", Origin: origin, Slug: row.slug, Status: row.status, Date: row.date, Data: data}
		if err := s.entries().Save(s.ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.entries().Query(s.ctx, content.NewQuery("matrix").WithSite(content.AllSites))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) <= len(originals) {
		t.Fatalf("AllSites read %d entries, want more than the default site's %d", len(all), len(originals))
	}
	values := []any{"", "a", "Alpha", "Alpha (no)", "%", "2024-01-10", 5, 12, true, []string{"go"}, []any{"a", 12}, matrixDay(1, 10, 0)}
	fields := []string{"title", "flag", "kind", "tags", "day", "at", "count", "topics", "extra", "slug", "date", "origin", "id"}
	ops := []content.Op{content.Eq, content.Ne, content.In, content.Lt, content.Gte, content.Contains}
	for _, site := range []string{"", "no", content.AllSites} {
		t.Run(fmt.Sprintf("site %q", site), func(t *testing.T) {
			base := content.NewQuery("matrix").WithSite(site)
			for _, field := range fields {
				for _, op := range ops {
					for _, v := range values {
						s.checkQuery(t, all, base.Where(field, op, v))
					}
				}
			}
			for _, id := range []string{bySlug["alpha"], bySlug["beta"]} {
				s.checkQuery(t, all, base.Where("origin", content.Eq, id))
				s.checkQuery(t, all, base.Where("origin", content.In, []string{id, "x"}))
				s.checkQuery(t, all, base.Where("origin", content.Ne, id))
			}
			for _, text := range []string{"a", "(no)", "ALPHA", "æ", "%", "01"} {
				s.checkQuery(t, all, base.WithSearch(text))
				s.checkQuery(t, all, base.WithSearch(text, "title", "notes", "body", "origin"))
			}
			for i, o := range matrixOrders() {
				q := base.WithLimit(i % 4).WithOffset(i % 3)
				q.Orders = o
				s.checkQuery(t, all, q)
			}
			for _, o := range [][]content.Order{{{Field: "origin"}}, {{Field: "origin", Dir: content.Desc}, {Field: "title"}}} {
				q := base
				q.Orders = o
				s.checkQuery(t, all, q)
				s.checkQuery(t, all, q.WithStatus(content.StatusPublished).WithLimit(3).WithOffset(1))
			}
		})
	}
}

// testSiteGlobals checks that a global set has values per site, stored
// and read apart, with no fallback in storage.
func testSiteGlobals(t *testing.T, s *suite) {
	s.setupGlobals(t)
	g := s.store.Globals()
	def := &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": "Example", "tagline": "Hello"}}
	if err := g.Save(s.ctx, def); err != nil {
		t.Fatal(err)
	}
	no := &content.GlobalValues{Handle: "site", Site: "no", Data: map[string]any{"tagline": "Hei"}}
	if err := g.Save(s.ctx, no); err != nil {
		t.Fatal(err)
	}
	if no.UpdatedAt.IsZero() {
		t.Error("Save in site no did not set UpdatedAt")
	}
	got, err := g.FindInSite(s.ctx, "site", "no")
	if err != nil {
		t.Fatal(err)
	}
	if got.Site != "no" || got.Data["tagline"] != "Hei" || len(got.Data) != 1 {
		t.Errorf("FindInSite(site, no) = site %q data %v; want only its own tagline, with no fallback", got.Site, got.Data)
	}
	if got, err := g.Find(s.ctx, "site"); err != nil || got.Site != "" || got.Data["tagline"] != "Hello" || got.Data["site_name"] != "Example" {
		t.Errorf("Find(site) = %+v, %v; want the default site's values", got, err)
	}
	if got, err := g.FindInSite(s.ctx, "site", ""); err != nil || got.Data["tagline"] != "Hello" {
		t.Errorf("FindInSite(site, \"\") = %+v, %v", got, err)
	}
	empty, err := g.FindInSite(s.ctx, "site", "sv")
	if err != nil || len(empty.Data) != 0 || !empty.UpdatedAt.IsZero() || empty.Site != "sv" {
		t.Errorf("FindInSite(site, sv) with nothing stored = %+v, %v; want empty values for sv", empty, err)
	}
	if _, err := g.FindInSite(s.ctx, "nope", "no"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("FindInSite of an undefined set: %v", err)
	}
	all, err := g.All(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, v := range all {
		keys = append(keys, v.Handle+"/"+v.Site)
	}
	if !slices.Equal(keys, []string{"site/", "site/no"}) {
		t.Errorf("All = %v, want the default site's values, then no's", keys)
	}
	// Saving no's values again unchanged keeps its time; changing them
	// leaves the default site's alone.
	again := &content.GlobalValues{Handle: "site", Site: "no", Data: map[string]any{"tagline": "Hei"}}
	if err := g.Save(s.ctx, again); err != nil || !again.UpdatedAt.Equal(no.UpdatedAt) {
		t.Errorf("unchanged save in site no: %v, updated_at %v, want %v", err, again.UpdatedAt, no.UpdatedAt)
	}
	changed := &content.GlobalValues{Handle: "site", Site: "no", Data: map[string]any{"site_name": "Eksempel"}}
	if err := g.Save(s.ctx, changed); err != nil {
		t.Fatal(err)
	}
	if got, _ := g.Find(s.ctx, "site"); got.Data["site_name"] != "Example" || got.Data["tagline"] != "Hello" {
		t.Errorf("the default site's values changed with no's: %v", got.Data)
	}
	if got, _ := g.FindInSite(s.ctx, "site", "no"); got.Data["site_name"] != "Eksempel" || got.Data["tagline"] != nil {
		t.Errorf("site no's values after replacing them: %v", got.Data)
	}
	var verr *content.ValidationError
	if err := g.Save(s.ctx, &content.GlobalValues{Handle: "site", Site: "Bad Site"}); !errors.As(err, &verr) {
		t.Errorf("Save in an invalid site: %v, want a *content.ValidationError", err)
	}
}

func entryIDs(entries []*content.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

func sortedIDs(ids ...string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}
