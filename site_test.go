package skriveri_test

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// siteViews are the host application's views for the public site tests.
func siteViews() fstest.MapFS {
	return fstest.MapFS{
		"layout.html": {Data: []byte(`<!DOCTYPE html><html><head>{{head}}</head><body>{{block "content" .}}{{end}}</body></html>`)},
		"blog/show.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<article>
<h1>{{.Entry.Title}}</h1>
<p class="collection">{{.Collection.Title}}</p>
<p class="url">{{.Entry.URL}}</p>
<div class="body">{{.Entry.Content}}</div>
<p class="summary">{{.Entry.HTML "summary"}}</p>
{{range .Entry.Related "related"}}<a class="related" href="{{.URL}}">{{.Title}}</a>{{end}}
{{with .Extra}}<p class="extra">{{.note}}</p>{{end}}
{{with .Entry.Asset "images"}}<img class="cover" src="{{.URL}}" alt="">{{end}}
{{range .Entry.Assets "images"}}<a class="asset {{.Kind}}" data-image="{{.IsImage}}" href="{{.URL}}">{{.Name}}</a>{{end}}
</article>{{end}}`)},
		"blog/index.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Collection.Title}}</h1>
<ul>{{range .Entries}}<li>[{{.Slug}}]</li>{{end}}</ul>
<p class="page">page {{.Paginator.CurrentPage}} of {{.Paginator.LastPage}}, {{.Paginator.Total}} in all</p>
{{template "pagination::links" .Paginator}}{{end}}`)},
		"pages/show.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Entry.Title}}</h1>{{.Entry.Content}}{{end}}`)},
		"home.html": {Data: []byte(`{{template "layout" .}}{{define "content"}}<ul>{{range skriveriEntries "blog" 2}}<li>[{{.Slug}}] {{.Title}}</li>{{end}}</ul>
{{with skriveriEntry "pages" "about"}}<section>{{.Content}}</section>{{end}}
{{with skriveriEntry "pages" "missing"}}<p>never</p>{{end}}
<div class="md">{{skriveriMarkdown "*hi* <b>raw</b>"}}</div>
<img class="logo" src="{{skriveriAssetURL "brand/logo.png"}}" alt="">{{end}}`)},
		"bad-asset.html": {Data: []byte(`{{skriveriAssetURL "../secret.txt"}}`)},
	}
}

// publicSite builds an application with the blog and pages collections, the
// site views, and the routes that routes adds.
func publicSite(t *testing.T, routes func(route *routing.Router, cms *skriveri.CMS), with ...laraveltest.Option) *site {
	t.Helper()

	return publicSiteWith(t, nil, routes, with...)
}

func publicSiteWith(t *testing.T, configure func(cfg *skriveri.Config), routes func(route *routing.Router, cms *skriveri.CMS), with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	var cms *skriveri.CMS
	if configure == nil {
		cms = skriveri.New()
	} else {
		cms = skriveri.New(configure)
	}
	t.Cleanup(func() { _ = cms.Close() })
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
		"APP_NAME":              "Acme",
	})}, with...)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    siteViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			if routes != nil {
				routes(route, cms)
			}
		}},
	}, with...)

	return &site{Client: client, cms: cms, dir: dir}
}

// blogRoutes mounts the blog's index and show routes and a home page.
func blogRoutes(opts ...skriveri.SiteOption) func(route *routing.Router, _ *skriveri.CMS) {
	return func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/blog", skriveri.Index("blog", "blog.index", opts...))
		route.Get("/blog/{slug}", skriveri.Show("blog", "blog/show", opts...))
		route.Get("/pages/{slug}", skriveri.Show("pages", "pages.show", opts...))
		route.View("/", "home", nil)
	}
}

func dated(s *site, t *testing.T, slug, title string, st content.Status, d time.Time, data map[string]any) *content.Entry {
	t.Helper()
	if data == nil {
		data = map[string]any{}
	}
	data["title"] = title

	return s.save(t, &content.Entry{Collection: "blog", Slug: slug, Status: st, Date: d, Data: data})
}

var day = time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)

func TestShowRendersAPublishedEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(), driver...)
		other := dated(s, t, "other", "Other post", "", day, nil)
		dated(s, t, "hello", "Hello & welcome", content.StatusPublished, day.Add(time.Hour), map[string]any{
			"content": "# Heading\n\nSome *emphasis* and a | b\n\n| a | b |\n|---|---|\n| 1 | 2 |\n",
			"summary": "A <short> summary",
			"related": []any{other.ID},
		})

		s.Get("/blog/hello").
			AssertOK().
			AssertViewIs("blog.show").
			AssertViewHas("Entry.Title", "Hello & welcome").
			AssertViewHas("Entry.Slug", "hello").
			AssertViewHas("Collection.Handle", "blog").
			AssertTitle("Hello & welcome · Acme").
			AssertMeta("description", "A <short> summary").
			AssertSeeHTML(`<p class="collection">Blog</p>`).
			AssertSeeHTML(`<p class="url">/blog/hello</p>`).
			AssertSeeHTML(`<h1>Heading</h1>`).
			AssertSeeHTML(`<em>emphasis</em>`).
			AssertSeeHTML(`<table>`).
			AssertSeeHTML(`<p class="summary">A &lt;short&gt; summary</p>`).
			AssertSeeHTML(`<a class="related" href="/blog/other">Other post</a>`)
	})
}

func TestShowAnswers404ForWhatIsNotPublic(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes())
	dated(s, t, "draft", "Secret draft", content.StatusDraft, day, nil)
	dated(s, t, "later", "Scheduled", "", time.Now().Add(48*time.Hour), nil)

	s.Get("/blog/draft").AssertNotFound().AssertDontSee("Secret draft")
	s.Get("/blog/later").AssertNotFound().AssertDontSee("Scheduled")
	s.Get("/blog/missing").AssertNotFound()
	s.Get("/blog/Not_A_Slug").AssertNotFound()
	// A page's slug does not show under the blog's route.
	s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
	s.Get("/blog/about").AssertNotFound()
	s.Get("/pages/about").AssertOK().AssertSee("About")
}

// A scheduled entry appears once the application's clock passes its date.
func TestScheduledEntriesAppearOnTheirDate(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes())
	s.TravelTo(day)
	dated(s, t, "now", "Now", "", day.Add(-time.Hour), nil)
	dated(s, t, "soon", "Soon", "", day.Add(time.Hour), nil)

	s.Get("/blog/soon").AssertNotFound()
	s.Get("/blog").AssertOK().AssertSee("[now]").AssertDontSee("[soon]").AssertViewHas("Paginator.Total", 1)

	s.TravelTo(day.Add(2 * time.Hour))
	s.Get("/blog/soon").AssertOK()
	s.Get("/blog").AssertOK().AssertSeeInOrder("[soon]", "[now]")
}

func TestIncludeFutureShowsScheduledEntriesButNotDrafts(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes(skriveri.IncludeFuture()))
	dated(s, t, "later", "Later", "", time.Now().Add(48*time.Hour), nil)
	dated(s, t, "draft", "Draft", content.StatusDraft, day, nil)

	s.Get("/blog/later").AssertOK()
	s.Get("/blog/draft").AssertNotFound()
	s.Get("/blog").AssertOK().AssertSee("[later]").AssertDontSee("[draft]")
}

func TestIndexListsPublicEntriesInOrderAndPages(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(), driver...)
		for i := range 25 {
			st := content.StatusPublished
			if i%5 == 0 {
				st = content.StatusDraft
			}
			dated(s, t, fmt.Sprintf("post-%02d", i), fmt.Sprintf("Post %02d", i), st, day.AddDate(0, 0, i), nil)
		}
		// 20 public posts, newest first: post-24 ... post-01, skipping drafts.
		s.Get("/blog").
			AssertOK().
			AssertViewIs("blog.index").
			AssertTitle("Blog · Acme").
			AssertViewHas("Paginator.Total", 20).
			AssertViewWhere("Entries", func(entries []*skriveri.SiteEntry) bool {
				return len(entries) == 20 && entries[0].Slug == "post-24" && entries[19].Slug == "post-01"
			}).
			AssertSee("page 1 of 1, 20 in all").
			AssertDontSee("post-00").
			AssertDontSee("post-05")

		s2 := publicSite(t, blogRoutes(skriveri.PerPage(7)))
		for i := range 10 {
			dated(s2, t, fmt.Sprintf("p-%02d", i), "P", "", day.AddDate(0, 0, i), nil)
		}
		dated(s2, t, "future", "F", "", time.Now().AddDate(1, 0, 0), nil)
		s2.Get("/blog?page=2").
			AssertOK().
			AssertSee("page 2 of 2, 10 in all").
			AssertSeeInOrder("[p-02]", "[p-01]", "[p-00]").
			AssertDontSee("[p-03]").
			AssertDontSee("[future]").
			AssertSee(`?page=1`)
		// Past the last page is not found; page 1 of an empty list is a page.
		s2.Get("/blog?page=3").AssertNotFound()
		s2.Get("/blog?page=9").AssertNotFound()
		s3 := publicSite(t, blogRoutes())
		s3.Get("/blog").AssertOK().AssertViewWhere("Entries", func(e []*skriveri.SiteEntry) bool { return len(e) == 0 })
		s3.Get("/blog?page=1").AssertOK()
		s3.Get("/blog?page=2").AssertNotFound()
	})
}

func TestTheCollectionsSortOrdersTheIndex(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/pages", skriveri.Index("pages", "blog.index"))
	})
	writeFile(t, s.dir, "collections/pages.yaml", "title: Pages\nblueprint: page\nsort:\n  - field: title\n")
	for _, title := range []string{"Charlie", "Alpha", "Bravo"} {
		s.save(t, &content.Entry{Collection: "pages", Slug: strings.ToLower(title), Data: map[string]any{"title": title}})
	}
	reloadStore(t, s)

	s.Get("/pages").AssertOK().AssertSeeInOrder("[alpha]", "[bravo]", "[charlie]")
}

func TestWithQueryNarrowsTheEntries(t *testing.T) {
	t.Parallel()
	featured := skriveri.WithQuery(func(q content.EntryQuery) content.EntryQuery {
		return q.Where("featured", content.Eq, true)
	})
	s := publicSite(t, blogRoutes(featured))
	dated(s, t, "yes", "Yes", "", day, map[string]any{"featured": true})
	dated(s, t, "no", "No", "", day, nil)

	s.Get("/blog").AssertOK().AssertSee("[yes]").AssertDontSee("[no]")
	s.Get("/blog/yes").AssertOK()
	s.Get("/blog/no").AssertNotFound()
}

func TestWithDataAndWithHead(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes(
		skriveri.WithData(func(r *web.Request) (map[string]any, error) { return map[string]any{"note": "from the app"}, nil }),
		skriveri.WithHead(func(r *web.Request, e *skriveri.SiteEntry) head.Head {
			return head.Head{Title: "Read: " + e.Title, Description: "custom"}
		}),
	))
	dated(s, t, "hello", "Hello", "", day, map[string]any{"summary": "ignored"})

	s.Get("/blog/hello").AssertOK().
		AssertSeeHTML(`<p class="extra">from the app</p>`).
		AssertTitle("Read: Hello · Acme").
		AssertMeta("description", "custom")

	plain := publicSite(t, blogRoutes(skriveri.WithoutHead()))
	dated(plain, t, "hello", "Hello", "", day, map[string]any{"summary": "a summary"})
	plain.Get("/blog/hello").AssertOK().AssertTitle("Acme").AssertMetaMissing("description")
}

func TestMarkdownRawHTMLIsLeftOutByDefault(t *testing.T) {
	t.Parallel()
	body := "Hello <script>alert(1)</script> <b>bold</b>\n\n<div onclick=\"x()\">block</div>\n\n[link](javascript:alert(1))\n"
	s := publicSite(t, blogRoutes())
	dated(s, t, "x", "X", "", day, map[string]any{"content": body})

	s.Get("/blog/x").AssertOK().
		AssertDontSeeHTML("<script>").
		AssertDontSeeHTML("<b>bold</b>").
		AssertDontSeeHTML(`onclick`).
		AssertDontSeeHTML(`javascript:`).
		AssertSeeHTML("raw HTML omitted")

	unsafe := publicSiteWith(t, nil, blogRoutes(), laraveltest.Env(map[string]string{"SKRIVERI_MARKDOWN_UNSAFE_HTML": "true"}))
	if !unsafe.cms.Config().UnsafeMarkdownHTML {
		t.Fatal("SKRIVERI_MARKDOWN_UNSAFE_HTML=true did not turn UnsafeMarkdownHTML on")
	}
	dated(unsafe, t, "x", "X", "", day, map[string]any{"content": body})
	unsafe.Get("/blog/x").AssertOK().AssertSeeHTML("<b>bold</b>").AssertSeeHTML(`<div onclick="x()">block</div>`)
}

func TestRenderedMarkdownFollowsAnUpdate(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes())
	e := dated(s, t, "x", "X", "", day, map[string]any{"content": "first *version*"})

	s.Get("/blog/x").AssertOK().AssertSeeHTML("first <em>version</em>")
	s.Get("/blog/x").AssertOK().AssertSeeHTML("first <em>version</em>")

	e.Data["content"] = "second **version**"
	s.save(t, e)
	s.Get("/blog/x").AssertOK().AssertSeeHTML("second <strong>version</strong>").AssertDontSee("first")
}

func TestViewFunctionsReadContent(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, blogRoutes(), driver...)
		dated(s, t, "one", "One", "", day, nil)
		dated(s, t, "two", "Two", "", day.Add(time.Hour), nil)
		dated(s, t, "three", "Three", "", day.Add(2*time.Hour), nil)
		dated(s, t, "draft", "Draft", content.StatusDraft, day.Add(3*time.Hour), nil)
		s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About", "content": "About **us**"}})

		s.Get("/").AssertOK().
			AssertSeeInOrder("[three] Three", "[two] Two").
			AssertDontSee("[one]").
			AssertDontSee("[draft]").
			AssertSeeHTML("<section><p>About <strong>us</strong></p>").
			AssertDontSee("never").
			AssertSeeHTML("<em>hi</em>").
			AssertDontSeeHTML("<b>raw</b>")
	})
}

func TestPublicHelpersNeverShowDrafts(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes())
	dated(s, t, "draft", "Draft", content.StatusDraft, day, nil)
	dated(s, t, "pub", "Pub", "", day, nil)
	s.save(t, &content.Entry{Collection: "pages", Slug: "about", Status: content.StatusDraft, Data: map[string]any{"title": "About"}})

	s.Get("/blog/draft").AssertNotFound()
	s.Get("/blog").AssertOK().AssertDontSee("[draft]")
	s.Get("/").AssertOK().AssertDontSee("[draft]").AssertDontSee("<section>")
	if _, err := s.cms.PublishedBySlug(s.ctx(), "blog", "draft"); err == nil {
		t.Error("PublishedBySlug found a draft")
	}
	entries, total, err := s.cms.Published(s.ctx(), content.NewQuery("blog"))
	if err != nil || total != 1 || len(entries) != 1 || entries[0].Slug != "pub" {
		t.Errorf("Published = %d entries, total %d, %v; want only pub", len(entries), total, err)
	}
}

func TestRelatedKeepsOrderAndSkipsWhatIsNotPublic(t *testing.T) {
	t.Parallel()
	s := publicSite(t, blogRoutes())
	a := dated(s, t, "a", "A", "", day, nil)
	b := dated(s, t, "b", "B", "", day, nil)
	draft := dated(s, t, "c", "C", content.StatusDraft, day, nil)
	gone := dated(s, t, "d", "D", "", day, nil)
	if err := s.cms.DeleteEntry(s.ctx(), gone.ID); err != nil {
		t.Fatal(err)
	}
	dated(s, t, "main", "Main", "", day, map[string]any{"related": []any{b.ID, draft.ID, gone.ID, a.ID}})

	s.Get("/blog/main").AssertOK().
		AssertSeeInOrder(`href="/blog/b"`, `href="/blog/a"`).
		AssertDontSee(`href="/blog/c"`).
		AssertDontSee(`href="/blog/d"`)
}

func TestEntryURLsFollowTheRoutePattern(t *testing.T) {
	t.Parallel()
	s := publicSite(t, nil)
	e := dated(s, t, "hello", "Hello", "", time.Date(2024, 3, 9, 23, 0, 0, 0, time.UTC), map[string]any{"category": "news", "views": 7})
	for pattern, want := range map[string]string{
		"/blog/{slug}":                      "/blog/hello",
		"/blog/{year}/{month}/{day}/{slug}": "/blog/2024/03/09/hello",
		"/{category}/{slug?}":               "/news/hello",
		"/b/{views}/{id}":                   "/b/7/" + e.ID,
		"/blog/{tags}/{slug}":               "",
		"/blog/{missing}":                   "",
		"/static":                           "/static",
	} {
		writeFile(t, s.dir, "collections/blog.yaml", "title: Blog\ndated: true\nroute: "+pattern+"\n")
		reloadStore(t, s)
		got, err := s.cms.EntryURL(s.ctx(), e)
		if err != nil || got != want {
			t.Errorf("EntryURL with route %q = %q, %v; want %q", pattern, got, err, want)
		}
	}
	writeFile(t, s.dir, "collections/blog.yaml", "title: Blog\ndated: true\n")
	reloadStore(t, s)
	if got, _ := s.cms.EntryURL(s.ctx(), e); got != "" {
		t.Errorf("EntryURL without a route = %q, want empty", got)
	}
}

func TestShowChecksTheDateInTheRoute(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/blog/{year}/{slug}", skriveri.Show("blog", "blog.show"))
	})
	dated(s, t, "hello", "Hello", "", day, nil)

	s.Get("/blog/2024/hello").AssertOK()
	s.Get("/blog/2023/hello").AssertNotFound()
}

func TestShowChecksEveryFieldParameterInTheRoute(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/blog/{category}/{slug}", skriveri.Show("blog", "blog.show"))
	})
	dated(s, t, "hello", "Hello", "", day, map[string]any{"category": "news"})

	s.Get("/blog/news/hello").AssertOK()
	s.Get("/blog/other/hello").AssertNotFound()
}

// A wildcard that names nothing on the entry, such as a router prefix's
// {lang}, is not checked.
func TestShowIgnoresUnrelatedWildcards(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Prefix("/s/{lang}").Get("/blog/{slug}", skriveri.Show("blog", "blog.show"))
	})
	dated(s, t, "hello", "Hello", "", day, nil)

	s.Get("/s/en/blog/hello").AssertOK()
	s.Get("/s/en/blog/missing").AssertNotFound()
}

func TestRoutesMountsEveryRoutedCollection(t *testing.T) {
	t.Parallel()
	// Routes reads the collections at startup, without a request.
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := publicSite(t, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route, skriveri.PerPage(1)) }, driver...)
		dated(s, t, "hello", "Hello", "", day, nil)
		dated(s, t, "older", "Older", "", day.Add(-time.Hour), nil)
		dated(s, t, "draft", "Draft", content.StatusDraft, day, nil)

		s.Get("/blog/hello").AssertOK().AssertViewIs("blog.show")
		s.Get("/blog/draft").AssertNotFound()
		s.Get("/blog/Bad_Slug").AssertNotFound()
		s.Get("/blog").AssertOK().AssertViewIs("blog.index").AssertSee("[hello]").AssertDontSee("[older]")
		s.Get("/blog?page=2").AssertOK().AssertSee("[older]")
		// pages has no route, so it gets none.
		s.Get("/pages/about").AssertNotFound()

		if link := s.Route("skriveri.site.blog.show", "slug", "hello"); !strings.HasSuffix(link, "/blog/hello") {
			t.Errorf("the show route's URL = %q", link)
		}
		if link := s.Route("skriveri.site.blog.index"); !strings.HasSuffix(link, "/blog") {
			t.Errorf("the index route's URL = %q", link)
		}
	})
}

// The index Routes adds answers 404 until the application has its view.
func TestRoutesIndexNeedsItsView(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route) })
	writeFile(t, s.dir, "collections/pages.yaml", "title: Pages\nblueprint: page\nroute: /pages/{slug}\n")
	reloadStore(t, s)
	// The routes were added when the application started, before pages had a
	// route, so it has none until a restart.
	s.Get("/pages/about").AssertNotFound()

	s2 := publicSite(t, func(route *routing.Router, cms *skriveri.CMS) {
		writeFile(t, cms.Config().ContentPath, "collections/pages.yaml", "title: Pages\nblueprint: page\nroute: /pages/{slug}\n")
		cms.Routes(route)
	})
	s2.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About us"}})
	s2.Get("/pages/about").AssertOK().AssertSee("About us")
	s2.Get("/pages").AssertNotFound()
}

// A catch-all route such as /{slug} doesn't hide the files at the root of
// the application's public directory: Show serves them when no entry
// answers, with Routes's routes and explicit ones alike.
func TestShowServesPublicFilesItsRouteWouldHide(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	writeFile(t, base, "public/robots.txt", "User-agent: *\nDisallow: /cp\n")
	writeFile(t, base, "public/blog/feed.xml", "<rss/>")
	writeFile(t, base, "public/docs/index.html", "<h1>Docs</h1>")
	for name, routes := range map[string]func(route *routing.Router, cms *skriveri.CMS){
		"Routes": func(route *routing.Router, cms *skriveri.CMS) {
			writeFile(t, cms.Config().ContentPath, "collections/pages.yaml", "title: Pages\nblueprint: page\nroute: /{slug}\n")
			cms.Routes(route)
		},
		"explicit": func(route *routing.Router, _ *skriveri.CMS) {
			route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show"))
			route.Get("/{slug}", skriveri.Show("pages", "pages.show"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := publicSite(t, routes, laraveltest.Env(map[string]string{"APP_BASE_PATH": base}))
			s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About us"}})
			s.save(t, &content.Entry{Collection: "pages", Slug: "robots", Data: map[string]any{"title": "Robots page"}})

			s.Get("/about").AssertOK().AssertSee("About us")
			s.Get("/robots.txt").AssertOK().AssertHeader("Content-Type", "text/plain; charset=utf-8").AssertSee("Disallow: /cp")
			s.Get("/robots").AssertOK().AssertSee("Robots page")
			s.Get("/blog/feed.xml").AssertOK().AssertSee("<rss/>")
			s.WithoutRedirects().Get("/docs").AssertStatus(http.StatusMovedPermanently).AssertRedirect("/docs/")
			s.Get("/docs").AssertOK().AssertSee("<h1>Docs</h1>")
			s.Get("/nothing.txt").AssertNotFound()
			s.Get("/no-such-page").AssertNotFound()
			s.PostJSON("/robots.txt", nil).AssertStatus(http.StatusMethodNotAllowed)
		})
	}
}

func TestRoutesPanicsWithoutTheCMSRegistered(t *testing.T) {
	t.Parallel()
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(fmt.Sprint(r), "skriveri.New()") {
			t.Errorf("recovered %v, want a panic naming skriveri.New()", r)
		}
	}()
	skriveri.New().Routes(routing.New())
}

// inertiaSite is a public site whose web middleware has inertia.Middleware.
var inertiaSite = laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
	options.Middleware = func(m *laravel.Middleware, _ *config.Config) {
		m.Web.Append(inertia.Middleware{})
	}
})

func TestShowPageSendsTheEntryAsProps(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/blog/{slug}", skriveri.ShowPage("blog", "Blog/Show",
			skriveri.WithData(func(r *web.Request) (map[string]any, error) {
				return map[string]any{"extra": 1, "entry": "cannot replace"}, nil
			})))
	}, inertiaSite)
	e := dated(s, t, "hello", "Hello", "", day, map[string]any{"content": "*hi* <b>x</b>", "views": 3, "summary": "Short"})
	dated(s, t, "draft", "Draft", content.StatusDraft, day, nil)

	asInertia(s.Client).Get("/blog/hello").AssertOK().
		AssertJSONPath("component", "Blog/Show").
		AssertProp("entry.id", e.ID).
		AssertProp("entry.collection", "blog").
		AssertProp("entry.slug", "hello").
		AssertProp("entry.url", "/blog/hello").
		AssertProp("entry.title", "Hello").
		AssertProp("entry.status", "published").
		AssertProp("entry.date", "2024-05-01T12:00:00Z").
		AssertProp("entry.data.views", 3).
		AssertProp("entry.data.content", "*hi* <b>x</b>").
		AssertProp("entry.html", map[string]any{"content": "<p><em>hi</em> <!-- raw HTML omitted -->x<!-- raw HTML omitted --></p>\n"}).
		AssertProp("collection.handle", "blog").
		AssertProp("collection.route", "/blog/{slug}").
		AssertProp("extra", 1).
		AssertTitle("Hello · Acme").
		AssertMeta("description", "Short")
	asInertia(s.Client).Get("/blog/draft").AssertNotFound()
}

func TestIndexPageSendsEntriesAndPagination(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/blog", skriveri.IndexPage("blog", "Blog/Index", skriveri.PerPage(2)))
	}, inertiaSite)
	for i := range 5 {
		dated(s, t, fmt.Sprintf("p-%d", i), fmt.Sprintf("P %d", i), "", day.AddDate(0, 0, i), nil)
	}
	dated(s, t, "draft", "Draft", content.StatusDraft, day.AddDate(1, 0, 0), nil)

	asInertia(s.Client).Get("/blog?page=2").AssertOK().
		AssertJSONPath("component", "Blog/Index").
		AssertProp("entries.0.slug", "p-2").
		AssertProp("entries.1.slug", "p-1").
		AssertPropMissing("entries.2").
		AssertProp("entries.0.url", "/blog/p-2").
		AssertProp("entries.0.html", map[string]any{"content": ""}).
		AssertProp("collection.title", "Blog").
		AssertProp("pagination.current_page", 2).
		AssertProp("pagination.last_page", 3).
		AssertProp("pagination.per_page", 2).
		AssertProp("pagination.total", 5).
		AssertProp("pagination.from", 3).
		AssertProp("pagination.to", 4).
		AssertPropMissing("pagination.data")
}

func TestMarkdownRendersWithTheSetting(t *testing.T) {
	t.Parallel()
	s := publicSiteWith(t, func(cfg *skriveri.Config) { cfg.UnsafeMarkdownHTML = true }, nil)
	out, err := s.cms.Markdown("a <b>b</b> ~~c~~ https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<b>b</b>", "<del>c</del>", `<a href="https://example.com">`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("Markdown = %q, want it to contain %q", out, want)
		}
	}
	if _, err := skriveri.New().Markdown("x"); err == nil {
		t.Error("Markdown on an unregistered CMS did not fail")
	}
}

// Pages render Markdown from many requests at once, through one cache.
func TestMarkdownIsSafeToRenderConcurrently(t *testing.T) {
	t.Parallel()
	s := publicSite(t, nil)
	done := make(chan error)
	for i := range 8 {
		go func() {
			var err error
			for j := range 200 {
				var out any
				out, err = s.cms.Markdown(fmt.Sprintf("**%d**", j%(i+3)))
				if err == nil && !strings.Contains(fmt.Sprint(out), "<strong>") {
					err = fmt.Errorf("got %v", out)
				}
				if err != nil {
					break
				}
			}
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// The sample views in docs/rendering.md render.
func TestTheGuidesViewsRender(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("docs/rendering.md")
	if err != nil {
		t.Fatal(err)
	}
	sample := func(file string) []byte {
		t.Helper()
		_, rest, ok := strings.Cut(string(guide), "`"+file+"`:\n\n```html\n")
		if !ok {
			t.Fatalf("docs/rendering.md has no sample of %s", file)
		}
		body, _, _ := strings.Cut(rest, "```")

		return []byte(body)
	}
	views := siteViews()
	views["blog/show.html"] = &fstest.MapFile{Data: sample("resources/views/blog/show.html")}
	views["blog/index.html"] = &fstest.MapFile{Data: sample("resources/views/blog/index.html")}
	s := publicSite(t, blogRoutes(), laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) { o.Views = views }))
	other := dated(s, t, "other", "Other", "", day, map[string]any{"summary": "Other's summary"})
	dated(s, t, "hello", "Hello", "", day.Add(time.Hour), map[string]any{
		"content": "Some *text*", "tags": []any{"go", "cms"}, "related": []any{other.ID},
	})
	s.undated(t, &content.Entry{Collection: "blog", Slug: "undated", Data: map[string]any{"title": "Undated"}})

	s.Get("/blog/hello").AssertOK().
		AssertSeeHTML(`<time datetime="2024-05-01">May 1, 2024</time>`).
		AssertSeeHTML("<em>text</em>").
		AssertSee("Tagged go, cms").
		AssertSeeHTML(`<a href="/blog/other">Other</a>`)
	s.Get("/blog/undated").AssertOK().AssertDontSee("<time")
	s.Get("/blog").AssertOK().AssertSeeInOrder("Hello", "Other", "Other&#39;s summary", "Undated")
}

func TestViewsLinkAnEntrysAssets(t *testing.T) {
	t.Parallel()
	s := publicSite(t, func(route *routing.Router, cms *skriveri.CMS) {
		blogRoutes()(route, cms)
		route.View("/bad", "bad-asset", nil)
	}, laraveltest.FakeDisk("public"), laraveltest.Env(map[string]string{"APP_URL": "http://example.com"}))
	if _, err := s.cms.StoreAsset(s.ctx(), "images", "cover.png", bytes.NewReader(webtest.FakeImage("f", "c.png", 2, 2).Content)); err != nil {
		t.Fatal(err)
	}
	// Paths need no file, and an invalid one is left out.
	dated(s, t, "hello", "Hello", "", day, map[string]any{"images": []any{"images/cover.png", "docs/menu.pdf", "images/.hidden.png"}})

	s.Get("/blog/hello").AssertOK().
		AssertSeeHTML(`<img class="cover" src="http://example.com/storage/assets/images/cover.png" alt="">`).
		AssertSeeHTML(`<a class="asset image" data-image="true" href="http://example.com/storage/assets/images/cover.png">cover.png</a>`).
		AssertSeeHTML(`<a class="asset document" data-image="false" href="http://example.com/storage/assets/docs/menu.pdf">menu.pdf</a>`).
		AssertDontSee(".hidden")
	s.Get("/storage/assets/images/cover.png").AssertOK().AssertHeader("Content-Type", "image/png")
	s.Get("/").AssertOK().AssertSeeHTML(`<img class="logo" src="http://example.com/storage/assets/brand/logo.png" alt="">`)
	s.Get("/bad").AssertInternalServerError()

	// An entry without assets has none.
	dated(s, t, "plain", "Plain", "", day, nil)
	s.Get("/blog/plain").AssertOK().AssertDontSee(`class="cover"`)
}

// collidingMarkdown are two texts of the same length with the same FNV-1a
// 64-bit hash, which the Markdown cache once keyed renders by: found with
// Pollard's rho in seconds, as anyone could.
const collidingPublic, collidingForged = "9eb6c53a048cee9e", "aa0a79c4f9ff3e5c"

// markdownPreviewSite is the live preview tests' application with a news
// page that renders its summary with skriveriMarkdown and its content as a
// markdown field.
func markdownPreviewSite(t *testing.T) *site {
	t.Helper()
	dir := t.TempDir()
	writePreviewConfig(t, dir)
	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.Authorize = func(r *web.Request) (bool, error) { return r.User[user]().IsAdmin, nil }
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: fmt.Sprint(r.User[user]().ID)}, nil
		}
	})
	fx := &fakeExtension{roles: previewRoles}
	cms.Extend(fx)
	t.Cleanup(func() { _ = cms.Close() })
	views := fstest.MapFS{
		"news/show.html": {Data: []byte(`<h1>{{.Entry.Title}}</h1><div class="summary">{{skriveriMarkdown (.Entry.Get "summary")}}</div><div class="body">{{.Entry.Content}}</div>`)},
	}
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms, fx},
		Views:    views,
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/news/{slug}", skriveri.Show("news", "news.show"))
		}},
	}, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_REVISIONS_PATH": filepath.Join(dir, "revisions"), "SKRIVERI_WATCH": "false"}))
	s := &site{Client: client, cms: cms, dir: dir}
	s.TravelTo(day)

	return s
}

// A drafter, who may not publish, previews a draft whose text collides
// with a published page's under a non-cryptographic hash: visitors of the
// published page still get its own text.
func TestAPreviewCannotPutItsMarkdownOnAPublishedPage(t *testing.T) {
	t.Parallel()
	h := func(s string) uint64 { x := fnv.New64a(); x.Write([]byte(s)); return x.Sum64() }
	if collidingPublic == collidingForged || len(collidingPublic) != len(collidingForged) || h(collidingPublic) != h(collidingForged) {
		t.Fatalf("not a collision: %x %x", h(collidingPublic), h(collidingForged))
	}
	s := markdownPreviewSite(t)
	s.save(t, &content.Entry{Collection: "news", Slug: "first", Date: day.AddDate(0, 0, -1), Data: map[string]any{"title": "First", "summary": collidingPublic, "content": collidingPublic}})
	draft := s.save(t, &content.Entry{Collection: "news", Slug: "secret", Status: content.StatusDraft, Date: day, Data: map[string]any{"title": "Secret", "summary": "x"}})

	drafter := withRoles(skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "7"}), "drafter")
	p, err := s.cms.StartPreview(drafter, skriveri.PreviewInput{Collection: "news", Entry: draft.ID, Slug: "secret", Status: content.StatusDraft, Date: day,
		Values: map[string]any{"title": "Secret", "summary": collidingForged, "content": collidingForged}})
	if err != nil {
		t.Fatal(err)
	}
	s.ActingAs(admin).WithHeader("X-Roles", "drafter").Get(p.URL).AssertOK().AssertSee(collidingForged)

	res := s.Get("/news/first").AssertOK()
	res.AssertSee(collidingPublic).AssertDontSee(collidingForged)
	// Without any preview, the same texts from two callers never share a
	// render either.
	public, err := s.cms.Markdown(collidingPublic)
	if err != nil {
		t.Fatal(err)
	}
	forged, err := s.cms.Markdown(collidingForged)
	if err != nil || !strings.Contains(string(public), collidingPublic) || !strings.Contains(string(forged), collidingForged) {
		t.Errorf("Markdown = %q and %q, %v", public, forged, err)
	}
}

// A request showing a preview renders its Markdown afresh, and neither
// reads nor fills the cache visitors' pages share.
func TestAPreviewLeavesTheMarkdownCacheAlone(t *testing.T) {
	t.Parallel()
	s := markdownPreviewSite(t)
	e := s.save(t, &content.Entry{Collection: "news", Slug: "first", Date: day.AddDate(0, 0, -1), Data: map[string]any{"title": "First", "summary": "Stored *summary*", "content": "Stored **body**"}})
	s.Get("/news/first").AssertOK().AssertSee("<em>summary</em>").AssertSee("<strong>body</strong>")
	cached, renders := skriveri.MarkdownCached(s.cms), skriveri.MarkdownRenders(s.cms)
	if cached != 2 {
		t.Fatalf("a visitor's page cached %d values, want 2", cached)
	}

	// The same values in a preview: rendered again, not read from the
	// cache; then new values: rendered, not kept.
	writer := withRoles(skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "7"}), "writer")
	for i, values := range []map[string]any{
		{"title": "First", "summary": "Stored *summary*", "content": "Stored **body**"},
		{"title": "First", "summary": "Previewed *summary*", "content": "Previewed **body**"},
	} {
		p, err := s.cms.StartPreview(writer, skriveri.PreviewInput{Collection: "news", Entry: e.ID, Slug: "first", Status: content.StatusPublished, Date: e.Date, Values: values})
		if err != nil {
			t.Fatal(err)
		}
		res := s.ActingAs(admin).WithHeader("X-Roles", "writer").Get(p.URL).AssertOK().AssertHeader("X-Skriveri-Preview", "1")
		if i == 1 {
			res.AssertSee("<em>summary</em>").AssertSee("Previewed")
		}
		if got := skriveri.MarkdownRenders(s.cms); got != renders+2 {
			t.Errorf("preview %d: %d renders, want 2", i, got-renders)
		}
		renders = skriveri.MarkdownRenders(s.cms)
		if got := skriveri.MarkdownCached(s.cms); got != cached {
			t.Errorf("preview %d: the cache holds %d values, want the %d it held before", i, got, cached)
		}
	}

	// A visitor afterwards gets the stored values, from the cache.
	s.Get("/news/first").AssertOK().AssertSee("Stored").AssertDontSee("Previewed")
	if got := skriveri.MarkdownRenders(s.cms); got != renders {
		t.Errorf("a visitor's page after the previews rendered %d values, want 0 (both cached)", got-renders)
	}
}
