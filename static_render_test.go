package skriveri_test

import (
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestStaticRenderExpiresOnPublication(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Hour)), driver...)
		s.TravelTo(day)
		soon := dated(s, t, "soon", "Coming soon", "", day.Add(time.Minute), nil)
		dated(s, t, "later", "Later", "", day.Add(5*time.Minute), nil)
		dated(s, t, "main", "Main", "", day, map[string]any{"related": []any{soon.ID}})
		for _, status := range []string{"MISS", "HIT"} {
			s.NewBrowser().Get("/blog").AssertOK().AssertHeader("X-Skriveri-Cache", status).AssertDontSee("[soon]")
			s.NewBrowser().Get("/blog/main").AssertOK().AssertHeader("X-Skriveri-Cache", status).AssertDontSee("Coming soon")
		}

		// No save occurs at publication. The entry page learned of the
		// upcoming change only when the view resolved its related links.
		s.TravelTo(day.Add(time.Minute))
		s.NewBrowser().Get("/blog").AssertOK().AssertSee("[soon]").AssertDontSee("[later]")
		s.NewBrowser().Get("/blog/main").AssertOK().AssertSee("Coming soon")
		s.TravelTo(day.Add(5 * time.Minute))
		s.NewBrowser().Get("/blog").AssertOK().AssertSee("[later]")
	})
}

func TestStaticRenderTermCounts(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termSite(t, func(route *routing.Router, cms *skriveri.CMS) {
			cms.Routes(route, skriveri.StaticCache(time.Hour))
		}, driver...)
		s.TravelTo(day)
		s.tagged(t, "blog", "first", "", day, "go")
		s.tagged(t, "blog", "second", "", day.Add(time.Minute), "go")
		s.NewBrowser().Get("/tags").AssertOK().AssertSee("(1)")
		s.NewBrowser().Get("/tags/go").AssertOK().AssertDontSee("[second]")
		s.TravelTo(day.Add(time.Minute))
		for _, status := range []string{"MISS", "HIT"} {
			s.NewBrowser().Get("/tags").AssertOK().AssertHeader("X-Skriveri-Cache", status).AssertSee("(2)")
			s.NewBrowser().Get("/tags/go").AssertOK().AssertHeader("X-Skriveri-Cache", status).AssertSee("[second]")
		}
	})
}

func TestStaticRenderFormHelpersBypass(t *testing.T) {
	t.Parallel()
	views := siteViews()
	views["pages/show.html"] = &fstest.MapFile{Data: []byte(`{{with skriveriForm "contact"}}Contact{{end}}`)}
	views["blog/index.html"] = &fstest.MapFile{Data: []byte(`{{range skriveriSubmissions "contact" 1}}Received{{else}}Empty{{end}}`)}
	s := publicSite(t, blogRoutes(skriveri.StaticCache(time.Minute)),
		laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) { o.Views = views }),
		laraveltest.Env(map[string]string{"SKRIVERI_SUBMISSIONS_PATH": t.TempDir()}))
	(&formSite{site: s}).saveForm(t, "contact", "title: Contact\nfields:\n  - {handle: message, type: text}\n")
	s.save(t, &content.Entry{Collection: "pages", Slug: "contact", Data: map[string]any{"title": "Contact"}})
	for range 2 {
		s.NewBrowser().Get("/pages/contact").AssertOK().AssertSee("Contact").AssertHeaderMissing("X-Skriveri-Cache")
		s.NewBrowser().Get("/blog").AssertOK().AssertSee("Empty").AssertHeaderMissing("X-Skriveri-Cache")
	}
}
