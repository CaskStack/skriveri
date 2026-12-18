package skriveri_test

import (
	"fmt"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// A scheduled entry does not make a page of the public listing read the
// whole collection: the store pages the query, the scheduled entry is left
// out, and the total counts only what is shown.
func TestPublishedPagesInTheStoreWithAScheduledEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(), driver...)
		s.TravelTo(day)
		for i := range 30 {
			dated(s, t, fmt.Sprintf("p-%02d", i), "P", "", day.AddDate(0, 0, -30+i), nil)
		}
		dated(s, t, "soon", "Soon", "", day.AddDate(0, 0, 2), nil)
		dated(s, t, "later", "Later", content.StatusPublished, day.AddDate(0, 1, 0), nil)
		spy := spied(t, s)

		q := content.NewQuery("blog").OrderBy(content.AttrDate, content.Desc).WithLimit(5).WithOffset(5)
		got, total, err := s.cms.Published(s.ctx(), q)
		if err != nil {
			t.Fatal(err)
		}
		if total != 30 {
			t.Errorf("total = %d, want 30", total)
		}
		var slugs []string
		for _, e := range got {
			slugs = append(slugs, e.Slug)
		}
		if fmt.Sprint(slugs) != "[p-24 p-23 p-22 p-21 p-20]" {
			t.Errorf("page = %v, want [p-24 p-23 p-22 p-21 p-20]", slugs)
		}
		if n := spy.fullLoads("blog"); n != 0 {
			t.Errorf("the listing read the whole collection %d times; want the store to page it", n)
		}

		// Once the dates pass, the entries are shown.
		s.TravelTo(day.AddDate(0, 0, 3))
		got, total, err = s.cms.Published(s.ctx(), q.WithOffset(0).WithLimit(1))
		if err != nil {
			t.Fatal(err)
		}
		if total != 31 || len(got) != 1 || got[0].Slug != "soon" {
			t.Errorf("after the date: total %d, page %v; want 31 and [soon]", total, got)
		}
	})
}
