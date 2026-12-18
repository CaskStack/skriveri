package skriveri_test

import (
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

const staticHeader = "X-Skriveri-Cache"

// Each fresh browser is an independent visitor. A hit should serve the
// completed HTML without even building another entry query.
func TestStaticCachePublicHTML(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		var queries atomic.Int32
		s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Minute),
			skriveri.WithQuery(func(q content.EntryQuery) content.EntryQuery {
				queries.Add(1)
				return q
			})), driver...)
		e := dated(s, t, "ridge", "Ridge walk", "", day, nil)
		const path = "/blog/ridge"
		for _, url := range []string{path, "/blog"} {
			first := s.NewBrowser().Get(url).AssertOK().AssertHeader(staticHeader, "MISS")
			before := queries.Load()
			second := s.NewBrowser().Get(url).AssertOK().AssertHeader(staticHeader, "HIT")
			if second.Body != first.Body || queries.Load() != before || before == 0 {
				t.Fatalf("%s was not served from cached HTML", url)
			}
		}

		s.cms.ClearStaticCache()
		s.NewBrowser().Get(path).AssertOK().AssertHeader(staticHeader, "MISS").AssertSee("Ridge walk")
		s.NewBrowser().Get(path).AssertOK().AssertHeader(staticHeader, "HIT")

		e.Data["title"] = "Ridge trail"
		s.save(t, e)
		s.NewBrowser().Get(path).AssertOK().AssertHeader(staticHeader, "MISS").
			AssertSee("Ridge trail").AssertDontSee("Ridge walk")
		s.NewBrowser().Get("/blog").AssertOK().AssertSee("[ridge]")
		if err := s.cms.DeleteEntry(s.ctx(), e.ID); err != nil {
			t.Fatal(err)
		}
		s.NewBrowser().Get("/blog").AssertOK().AssertHeader(staticHeader, "MISS").AssertDontSee("[ridge]")
		for range 2 {
			s.NewBrowser().Get(path).AssertNotFound().AssertHeaderMissing(staticHeader)
		}
	})
}

func TestStaticCacheBypassesPrivateRequestsAndPreviews(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, func(route *routing.Router, cms *skriveri.CMS) {
			cms.Routes(route, skriveri.StaticCache(time.Minute))
		}, append(driver, local)...)
		e := dated(s, t, "trail", "Public title", "", day, nil)
		const path = "/blog/trail"
		s.NewBrowser().Get(path).AssertOK().AssertHeader(staticHeader, "MISS")
		s.NewBrowser().WithCookie("theme", "dark").Get(path).AssertOK().AssertHeaderMissing(staticHeader)
		s.NewBrowser().WithContext(skriveri.WithoutStaticCache).Get(path).AssertOK().AssertHeaderMissing(staticHeader)
		s.NewBrowser().WithHeader("Cache-Control", "no-cache").Get(path).AssertOK().AssertHeaderMissing(staticHeader)
		s.NewBrowser().WithToken("private").Get(path).AssertOK().AssertHeaderMissing(staticHeader)
		s.NewBrowser().ActingAs(admin).Get(path).AssertOK().AssertHeaderMissing(staticHeader)
		s.NewBrowser().WithHeader("X-Inertia", "true").Get(path).AssertOK().AssertHeaderMissing(staticHeader)
		for _, query := range []string{"?filter=unrelated", "?skriveri_preview=", "?skriveri_preview=invalid"} {
			s.NewBrowser().Get(path + query).AssertOK().AssertHeaderMissing(staticHeader)
		}

		p, err := s.cms.StartPreview(s.ctx(), skriveri.PreviewInput{
			Collection: "blog", Entry: e.ID, Slug: e.Slug, Date: day,
			Values: map[string]any{"title": "Private title"},
		})
		if err != nil {
			t.Fatal(err)
		}
		res := s.NewBrowser().Get(p.URL).AssertOK().AssertHeaderMissing(staticHeader).AssertSee("Private title")
		assertPreviewed(t, "live preview", res)
		s.NewBrowser().Get(path).AssertOK().AssertHeader(staticHeader, "HIT").
			AssertSee("Public title").AssertDontSee("Private title")
	})
}

func TestStaticCacheNeverSharesCSRFOrInertiaProps(t *testing.T) {
	t.Parallel()
	views := siteViews()
	views["pages/show.html"] = &fstest.MapFile{Data: []byte(`<form method="post">{{csrfField}}</form>`)}
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		cache := skriveri.StaticCache(time.Minute)
		route.Get("/pages/{slug}", skriveri.Show("pages", "pages.show", cache))
		route.Get("/app/{slug}", skriveri.ShowPage("pages", "Pages/Show", cache))
	}, inertiaSite, laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) { o.Views = views }))
	s.save(t, &content.Entry{Collection: "pages", Slug: "contact", Data: map[string]any{"title": "Contact"}})
	var previous string
	for range 2 {
		res := s.NewBrowser().Get("/pages/contact").AssertOK().AssertHeaderMissing(staticHeader).
			AssertSeeHTML(`name="_token"`)
		if res.Body == previous {
			t.Fatal("two visitors received the same CSRF token")
		}
		previous = res.Body
		asInertia(s.NewBrowser()).Get("/app/contact").AssertOK().AssertHeaderMissing(staticHeader).
			AssertProp("entry.title", "Contact")
	}
}

func TestStaticCacheIsOptIn(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes())
	dated(s, t, "visit", "Welcome", "", day, nil)
	for range 2 {
		s.NewBrowser().Get("/blog/visit").AssertOK().AssertHeaderMissing(staticHeader)
		s.NewBrowser().Get("/blog").AssertOK().AssertHeaderMissing(staticHeader)
	}
}

func TestStaticCacheSeparatesIndexPagesAndExpires(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Minute), skriveri.PerPage(1)))
	s.TravelTo(day)
	dated(s, t, "first", "First", "", day.Add(-2*time.Hour), nil)
	dated(s, t, "second", "Second", "", day.Add(-time.Hour), nil)
	for _, status := range []string{"MISS", "HIT"} {
		s.NewBrowser().Get("/blog").AssertOK().AssertHeader(staticHeader, status).
			AssertSee("[second]").AssertDontSee("[first]")
		s.NewBrowser().Get("/blog?page=2").AssertOK().AssertHeader(staticHeader, status).
			AssertSee("[first]").AssertDontSee("[second]")
	}
	s.NewBrowser().Get("/blog?page=2&filter=extra").AssertOK().AssertHeaderMissing(staticHeader)
	s.TravelTo(day.Add(2 * time.Minute))
	s.NewBrowser().Get("/blog?page=2").AssertOK().AssertHeader(staticHeader, "MISS").AssertSee("[first]")
}

func TestStaticCacheSkipsRenderErrors(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/blog/{slug}", skriveri.Show("blog", "bad-asset", skriveri.StaticCache(time.Minute)))
	})
	dated(s, t, "visit", "Welcome", "", day, nil)
	for range 2 {
		s.NewBrowser().Get("/blog/visit").AssertInternalServerError().AssertHeaderMissing(staticHeader)
	}
}

// Equivalent Accept-Language spellings must share one cached page; a
// different preference must not.
func TestStaticCacheNormalizesAcceptLanguage(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Minute)))
	dated(s, t, "ridge", "Ridge walk", "", day, nil)
	get := func(lang, want string) {
		s.NewBrowser().WithHeader("Accept-Language", lang).Get("/blog/ridge").AssertOK().AssertHeader(staticHeader, want)
	}
	get("en-GB,en;q=0.9", "MISS")
	for _, lang := range []string{"EN-gb, en;q=0.90", "en-GB;q=1.0,en;q=0.9", "en;q=0.9, en-GB"} {
		get(lang, "HIT")
	}
	get("de", "MISS")
}
