package skriveri_test

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestFullTextPublication(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		ctx := s.ctx()
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "oslo-fjord", Status: content.StatusPublished, Data: map[string]any{"title": "Northern Lights", "summary": "A winter trip", "content": "**Bergen** by rail."}})
		search := func(words string, full bool, want int) {
			t.Helper()
			list, total, err := s.cms.SearchEntries(ctx, content.NewQuery("blog").WithFullText(full), words)
			if err != nil || total != want || len(list) != want {
				t.Fatalf("search %q full %t: got %d/%d, %v", words, full, len(list), total, err)
			}
		}
		search("BERGEN winter fjord lights", true, 1)
		search("berg", true, 0)
		search("orth", false, 1)
		search("Bergen", false, 0)
		e.Data["content"] = "Visit Ålesund."
		w, err := s.cms.SaveWorkingCopy(ctx, e, "", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		search("Ålesund", true, 0)
		search("Bergen", true, 1)
		if _, err = s.cms.PublishWorkingCopy(ctx, e.ID, w.Version); err != nil {
			t.Fatal(err)
		}
		search("ålesund", true, 1)
		search("Bergen", true, 0)
	})
}

func TestFullTextVisibility(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		searchDocs(t, s)
		ctx := s.ctx()
		q := content.NewQuery("docs").WithFullText(true)
		for _, pair := range [][2]string{{"Intro sunset", "shown"}, {"plain Oslo", "plain"}, {"Secret Quetzalcoatl", "secret"}} {
			got, n, err := s.cms.SearchEntries(ctx, q, pair[0])
			if err != nil || n != 1 || len(got) != 1 || got[0].Slug != pair[1] {
				t.Fatalf("%s: %v %v %v", pair[0], got, n, err)
			}
		}
		got, n, err := s.cms.Published(ctx, q.WithSearch("Quetzalcoatl", "blocks"))
		if err != nil || n != 0 || len(got) != 0 {
			t.Fatalf("hidden text matched publicly: %v %d %v", got, n, err)
		}
	})
}
