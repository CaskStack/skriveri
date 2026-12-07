package skriveri_test

import (
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/urls"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// sitesViews are the views of the multi-site public tests: a layout with
// the site's language and a language switcher, and a blog post page that
// links to the post's versions.
func sitesViews() fstest.MapFS {
	return fstest.MapFS{
		"layout.html": {Data: []byte(`<!DOCTYPE html><html lang="{{skriveriLang}}"><head>{{head}}</head><body>{{block "content" .}}{{end}}</body></html>`)},
		"blog/show.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Entry.Title}}</h1><p class="site">{{.Entry.Site}}</p>
<nav>{{range .Entry.Localizations}}<a class="lang{{if .Current}} current{{end}}" hreflang="{{.Locale}}" href="{{.URL}}">{{.Title}}</a>{{end}}</nav>
{{range .Entry.Terms "topics"}}<a class="term" href="{{.URL}}">{{.Title}}</a>{{end}}{{end}}`)},
		"blog/index.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<ul>{{range .Entries}}<li>[{{.Slug}}] {{.URL}}</li>{{end}}</ul>{{end}}`)},
		"home.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<p class="site">{{skriveriSite.Title}}</p><nav>{{range skriveriSites}}<a{{if .Current}} class="current"{{end}} href="{{.URL}}">{{.Title}}</a>{{end}}</nav>
<ul>{{range skriveriEntries "blog"}}<li>[{{.Slug}}]</li>{{end}}</ul><p class="tagline">{{with skriveriGlobal "site"}}{{.Get "tagline"}}{{end}}</p>{{end}}`)},
		"tags/show.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Term.Title}}</h1><ul>{{range .Entries}}<li>[{{.Slug}}]</li>{{end}}</ul>{{end}}`)},
	}
}

// sitesApp builds an application with twoSites, the blog in both and the
// pages in English, the tags taxonomy, and the routes that routes adds.
func sitesApp(t *testing.T, sitesYAML string, routes func(route *routing.Router, cms *skriveri.CMS), with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	writeFile(t, dir, "sites.yaml", sitesYAML)
	writeFile(t, dir, "collections/blog.yaml", "title: Blog\ndated: true\nroute: /blog/{slug}\nsites: [en, \"no\"]\n")
	writeFile(t, dir, "globals/site.yaml", "title: Site\nblueprint: page\nsites: [en, \"no\"]\n")
	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
		"APP_NAME":              "Acme",
	})}, with...)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    sitesViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			routes(route, cms)
		}},
	}, with...)

	return &site{Client: client, cms: cms, dir: dir}
}

// siteBlogRoutes mounts a home page, the blog, and the tags in every site.
func siteBlogRoutes(route *routing.Router, cms *skriveri.CMS) {
	cms.SiteRoutes(route, func(route *routing.Router, site *content.Site) {
		route.View("/", "home", nil).Name("home")
		route.Get("/blog", skriveri.Index("blog", "blog.index")).Name("blog.index")
		route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show")).Name("blog.show")
		route.Get("/tags/{slug}", skriveri.ShowTerm("tags", "tags.show")).Name("tags.show")
	})
}

// translated saves a published post in English and its published
// Norwegian localisation, and returns both.
func translated(t *testing.T, s *site, slug, title, tittel string) (*content.Entry, *content.Entry) {
	t.Helper()
	en := s.save(t, &content.Entry{Collection: "blog", Slug: slug, Date: day, Data: map[string]any{"title": title, "topics": []any{"go"}}})
	no, err := s.cms.LocalizeEntry(s.ctx(), en.ID, "no")
	if err != nil {
		t.Fatal(err)
	}
	no.Status, no.Data["title"] = content.StatusPublished, tittel

	return en, s.save(t, no)
}

func TestEachSiteHasItsRoutesUnderItsPrefix(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := sitesApp(t, twoSites, siteBlogRoutes, driver...)
		translated(t, s, "hello", "Hello", "Hei")
		s.save(t, &content.Entry{Collection: "blog", Slug: "only-en", Date: day, Data: map[string]any{"title": "Only English"}})
		draft, _ := translated(t, s, "draft", "Draft", "Utkast")
		loc, _ := s.cms.Localizations(s.ctx(), draft.ID)
		loc[1].Entry.Status = content.StatusDraft
		s.save(t, loc[1].Entry)

		s.Get("/blog/hello").
			AssertOK().
			AssertSeeHTML(`<html lang="en-GB">`).
			AssertSeeHTML(`<p class="site">en</p>`).
			AssertSeeHTML(`<link rel="alternate" href="http://example.com/blog/hello" hreflang="en-GB">`).
			AssertSeeHTML(`<link rel="alternate" href="http://example.com/blog/hello" hreflang="x-default">`).
			AssertSeeHTML(`<link rel="alternate" href="http://example.com/no/blog/hello" hreflang="nb-NO">`).
			AssertSeeHTML(`<meta property="og:locale" content="en_GB">`).
			AssertSeeHTML(`<a class="lang current" hreflang="en-GB" href="/blog/hello">English</a><a class="lang" hreflang="nb-NO" href="/no/blog/hello">Norsk</a>`).
			AssertSeeHTML(`<a class="term" href="/tags/go">Go</a>`)
		s.Get("/no/blog/hello").
			AssertOK().
			AssertSeeHTML(`<html lang="nb-NO">`).
			AssertSee("Hei").
			AssertSeeHTML(`<p class="site">no</p>`).
			AssertSeeHTML(`<a class="lang" hreflang="en-GB" href="/blog/hello">English</a><a class="lang current" hreflang="nb-NO" href="/no/blog/hello">Norsk</a>`).
			AssertSeeHTML(`<a class="term" href="/no/tags/go">Go</a>`)

		// An untranslated post, and a draft translation, are not in no.
		s.Get("/no/blog/only-en").AssertNotFound()
		s.Get("/no/blog/draft").AssertNotFound()
		s.Get("/blog/draft").AssertOK().AssertDontSee(`hreflang="nb-NO"`).AssertDontSee(`class="lang`)
		s.Get("/blog/only-en").AssertOK().AssertDontSee("hreflang")

		s.Get("/no/blog").AssertOK().AssertSeeHTML(`<li>[hello] /no/blog/hello</li>`).AssertDontSee("only-en")
		s.Get("/no").AssertOK().
			AssertSeeHTML(`<p class="site">Norsk</p>`).
			AssertSeeHTML(`<a href="/">English</a><a class="current" href="/no">Norsk</a>`).
			AssertSee("[hello]").AssertDontSee("[only-en]")
		s.Get("/").AssertOK().AssertSee("[only-en]")
		// The term page counts and lists the site's entries only.
		s.Get("/no/tags/go").AssertOK().AssertSee("[hello]").AssertDontSee("[draft]")
		s.Get("/tags/go").AssertOK().AssertSee("[hello]").AssertSee("[draft]")

		if u := s.Route("no.blog.show", "slug", "hello"); u != "http://localhost/no/blog/hello" {
			t.Errorf("the route no.blog.show: %q", u)
		}
	})
}

func TestGlobalsOnThePublicSiteFallBack(t *testing.T) {
	t.Parallel()
	s := sitesApp(t, twoSites, siteBlogRoutes)
	if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"title": "Acme", "content": "x"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, s.dir, "blueprints/page.yaml", "title: Page\nfields:\n  - handle: title\n    type: text\n    required: true\n  - handle: content\n    type: markdown\n  - handle: tagline\n    type: text\n")
	st, _ := s.cms.Store()
	if r, ok := st.(interface{ Reload() error }); ok {
		if err := r.Reload(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.cms.UpdateGlobal(s.ctx(), "site", map[string]any{"tagline": "Hello"}); err != nil {
		t.Fatal(err)
	}
	s.Get("/no").AssertOK().AssertSeeHTML(`<p class="tagline">Hello</p>`)
	no := s.in(t, s.ctx(), "no")
	if _, err := s.cms.UpdateGlobal(no, "site", map[string]any{"tagline": "Hei"}); err != nil {
		t.Fatal(err)
	}
	s.Get("/no").AssertOK().AssertSeeHTML(`<p class="tagline">Hei</p>`)
	s.Get("/").AssertOK().AssertSeeHTML(`<p class="tagline">Hello</p>`)
}

func TestRoutesAddsEachSitesRoutes(t *testing.T) {
	t.Parallel()
	s := sitesApp(t, twoSites, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route) })
	translated(t, s, "hello", "Hello", "Hei")
	s.Get("/no/blog/hello").AssertOK().AssertSee("Hei").AssertSeeHTML(`<html lang="nb-NO">`)
	s.Get("/blog/hello").AssertOK().AssertSee("Hello")
	s.Get("/no/tags/go").AssertOK()
	for _, name := range []string{"skriveri.site.blog.show", "skriveri.site.no.blog.show", "skriveri.site.no.taxonomies.tags.show"} {
		if !urls.Has(s.Context(), name) {
			t.Errorf("no route %s", name)
		}
	}
	// The pages are in English only, so site no has no pages route.
	if urls.Has(s.Context(), "skriveri.site.no.pages.show") {
		t.Error("site no has a pages route")
	}
}

func TestHostSitesAnswerForTheirHost(t *testing.T) {
	t.Parallel()
	hosts := "en:\n  title: English\n  locale: en\n  url: https://example.com\nno:\n  title: Norsk\n  locale: nb\n  url: https://example.no\n"
	s := sitesApp(t, hosts, siteBlogRoutes)
	translated(t, s, "hello", "Hello", "Hei")
	s.save(t, &content.Entry{Collection: "blog", Slug: "only-en", Date: day, Data: map[string]any{"title": "Only English"}})

	s.Get("http://example.no/blog/hello").AssertOK().AssertSee("Hei").
		AssertSeeHTML(`<html lang="nb">`).
		AssertSeeHTML(`<link rel="alternate" href="https://example.com/blog/hello" hreflang="en">`).
		AssertSeeHTML(`<a class="lang" hreflang="en" href="https://example.com/blog/hello">English</a>`)
	s.Get("http://example.com/blog/hello").AssertOK().AssertSee("Hello")
	s.Get("http://example.no/blog/only-en").AssertNotFound()
	s.Get("http://example.com/blog/only-en").AssertOK()
}
