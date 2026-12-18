package skriveri_test

import (
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// termViews are the views of the taxonomy site tests.
func termViews() fstest.MapFS {
	views := siteViews()
	views["blog/show.html"] = &fstest.MapFile{Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Entry.Title}}</h1>
<ul class="topics">{{range .Entry.Terms "topics"}}<li><a href="{{.URL}}">{{.Title}}</a> [{{.Slug}}]</li>{{end}}</ul>{{end}}`)}
	views["tags/show.html"] = &fstest.MapFile{Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Term.Title}}</h1>
<p class="taxonomy">{{.Taxonomy.Title}}</p>
<p class="count">{{.Term.Count}} entries</p>
<div class="summary">{{.Term.HTML "summary"}}</div>
<div class="body">{{.Term.Content}}</div>
<ul>{{range .Entries}}<li>[{{.Slug}}]</li>{{end}}</ul>
<p class="page">page {{.Paginator.CurrentPage}} of {{.Paginator.LastPage}}, {{.Paginator.Total}} in all</p>{{end}}`)}
	views["tags/index.html"] = &fstest.MapFile{Data: []byte(`{{template "layout" .}}{{define "content"}}<h1>{{.Taxonomy.Title}}</h1>
<ul>{{range .Terms}}<li><a href="{{.URL}}">{{.Title}}</a> ({{.Count}})</li>{{end}}</ul>{{end}}`)}
	views["home.html"] = &fstest.MapFile{Data: []byte(`{{template "layout" .}}{{define "content"}}<ul class="all">{{range skriveriTerms "tags"}}<li>{{.Slug}}={{.Count}}</li>{{end}}</ul>
<ul class="top">{{range skriveriTerms "tags" 1}}<li>{{.Slug}}</li>{{end}}</ul>
{{with skriveriTerm "tags" "go"}}<p class="go">{{.Title}}: {{.Count}} at {{.URL}}</p>{{end}}
{{with skriveriTerm "tags" "secret"}}<p>never</p>{{end}}{{end}}`)}
	views["one.html"] = &fstest.MapFile{Data: []byte(`{{with skriveriTerm "tags" "go"}}go:{{.Count}}{{end}}`)}
	views["many.html"] = &fstest.MapFile{Data: []byte(`{{with skriveriTerm "tags" "go"}}go:{{.Count}}{{end}}{{with skriveriTerm "tags" "cms"}} cms:{{.Count}}{{end}}{{with skriveriTerm "tags" "go"}}{{end}}{{with skriveriTerm "tags" "cms"}}{{end}}{{with skriveriTerm "tags" "go"}}{{end}}`)}

	return views
}

// termSite is a public site with the taxonomy fixture's content, the term
// views, and the routes routes adds.
func termSite(t *testing.T, routes func(route *routing.Router, cms *skriveri.CMS), with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)

	return termSiteIn(t, dir, routes, with...)
}

// termSiteIn is termSite on the content in dir.
func termSiteIn(t *testing.T, dir string, routes func(route *routing.Router, cms *skriveri.CMS), with ...laraveltest.Option) *site {
	t.Helper()
	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
		"APP_NAME":              "Acme",
	})}, with...)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    termViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.View("/", "home", nil)
			routes(route, cms)
		}},
	}, with...)

	return &site{Client: client, cms: cms, dir: dir}
}

// tagContent saves the posts and terms the term page tests read: go is
// used by two public posts, a page, a draft, and a scheduled post; secret
// only by the draft.
func tagContent(t *testing.T, s *site) {
	t.Helper()
	s.TravelTo(day)
	s.tagged(t, "blog", "first", "", day.AddDate(0, 0, -2), "go", "cms")
	s.tagged(t, "blog", "second", "", day.AddDate(0, 0, -1), "go")
	s.tagged(t, "pages", "about", "", time.Time{}, "go")
	s.tagged(t, "blog", "draft", content.StatusDraft, day, "go", "secret")
	s.tagged(t, "blog", "soon", "", day.AddDate(0, 0, 1), "go")
	if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go", Data: map[string]any{
		"summary": "A <small> language.",
		"content": "Go is *simple*.",
	}}); err != nil {
		t.Fatal(err)
	}
}

func TestTermPagesFromRoutes(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termSite(t, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route, skriveri.PerPage(2)) }, driver...)
		tagContent(t, s)

		// The term's page: only public entries, the newest first, paged.
		s.Get("/tags/go").
			AssertOK().
			AssertViewIs("tags.show").
			AssertViewHas("Term.Title", "Go").
			AssertViewHas("Term.Count", 3).
			AssertViewHas("Taxonomy.Handle", "tags").
			AssertTitle("Go · Acme").
			AssertMeta("description", "A <small> language.").
			AssertSeeHTML(`<div class="summary">A &lt;small&gt; language.</div>`).
			AssertSeeHTML(`<div class="body"><p>Go is <em>simple</em>.</p>`).
			AssertSeeHTML(`<p class="count">3 entries</p>`).
			AssertSeeHTML(`<ul><li>[second]</li><li>[first]</li></ul>`).
			AssertSeeHTML(`page 1 of 2, 3 in all`).
			AssertDontSee("[draft]").
			AssertDontSee("[soon]")
		s.Get("/tags/go?page=2").AssertOK().AssertSeeHTML(`<ul><li>[about]</li></ul>`)
		s.Get("/tags/go?page=3").AssertNotFound()
		// Used by a draft only, or not at all: no page.
		s.Get("/tags/secret").AssertNotFound()
		s.Get("/tags/nothing").AssertNotFound()
		s.Get("/tags/Not%20A%20Slug").AssertNotFound()
		// A stored term no public entry uses yet has a page, empty.
		if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "zig", Title: "Zig"}); err != nil {
			t.Fatal(err)
		}
		s.Get("/tags/zig").AssertOK().AssertViewHas("Term.Count", 0).AssertSeeHTML("page 1 of 1, 0 in all")

		// The index at the route's prefix: the terms public entries use.
		s.Get("/tags").
			AssertOK().
			AssertViewIs("tags.index").
			AssertTitle("Tags · Acme").
			AssertSeeHTML(`<ul><li><a href="/tags/cms">Cms</a> (1)</li><li><a href="/tags/go">Go</a> (3)</li></ul>`)

		// An entry's terms, with titles and URLs.
		s.Get("/blog/first").AssertOK().
			AssertSeeHTML(`<ul class="topics"><li><a href="/tags/go">Go</a> [go]</li><li><a href="/tags/cms">Cms</a> [cms]</li></ul>`)

		// The view functions.
		s.Get("/").AssertOK().
			AssertSeeHTML(`<ul class="all"><li>cms=1</li><li>go=3</li></ul>`).
			AssertSeeHTML(`<ul class="top"><li>go</li></ul>`).
			AssertSeeHTML(`<p class="go">Go: 3 at /tags/go</p>`).
			AssertDontSee("never")

		// Time passes: the scheduled post counts.
		s.TravelTo(day.AddDate(0, 0, 2))
		s.Get("/tags/go").AssertOK().AssertViewHas("Term.Count", 4).AssertSeeHTML(`<ul><li>[soon]</li><li>[second]</li></ul>`)
	})
}

// A term held only inside a disabled set is not public: no page, no
// count, and no place in the view functions, as for a term only a draft
// uses. The panel's lists still see it there.
func TestTermsInDisabledSetsAreNotPublic(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeTaxonomyConfig(t, dir)
		writeFile(t, dir, "blueprints/blog.yaml", nestedBlogYAML)
		s := termSiteIn(t, dir, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route) }, driver...)
		s.TravelTo(day)
		s.save(t, &content.Entry{Collection: "blog", Slug: "post", Date: day.AddDate(0, 0, -1), Data: obj{
			"title": "Post",
			"blocks": []any{
				obj{"type": "text", "enabled": false, "topics": []any{"secret"}, "body": "Hidden"},
				obj{"type": "text", "topics": []any{"go"}},
			},
			"rows": []any{obj{"label": "Row", "topics": []any{"go"}}},
		}})

		s.Get("/tags/secret").AssertNotFound()
		s.Get("/tags/go").AssertOK().AssertViewHas("Term.Count", 1).AssertSeeHTML(`<ul><li>[post]</li></ul>`)
		s.Get("/tags").AssertOK().AssertSeeHTML(`<ul><li><a href="/tags/go">Go</a> (1)</li></ul>`)
		s.Get("/").AssertOK().
			AssertSeeHTML(`<ul class="all"><li>go=1</li></ul>`).
			AssertSeeHTML(`<p class="go">Go: 1 at /tags/go</p>`).
			AssertDontSee("never")

		// The panel's lists see terms in disabled sets.
		ctx := s.ctx()
		list, _, err := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := summaries(list); got != "go=1 secret=1" {
			t.Errorf("Terms = %s, want go=1 secret=1", got)
		}
		entries, n, err := s.cms.TermEntries(ctx, "tags", "secret", content.EntryQuery{})
		if err != nil || n != 1 || len(entries) != 1 {
			t.Errorf("TermEntries(secret) = %d entries (%d), %v; want the post", len(entries), n, err)
		}

		// A stored term has a page, without the entries that hold it only
		// in a disabled set.
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "secret", Title: "Secret"}); err != nil {
			t.Fatal(err)
		}
		s.Get("/tags/secret").AssertOK().AssertViewHas("Term.Count", 0).
			AssertSeeHTML("page 1 of 1, 0 in all").AssertDontSee("[post]")
	})
}

func TestTermRoutesNeedTheirViews(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    siteViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			cms.Routes(route)
		}},
	}, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false"}))
	s := &site{Client: client, cms: cms, dir: dir}
	s.tagged(t, "blog", "first", "", day, "go")

	// Without tags/show.html and tags/index.html, the routes answer 404.
	s.Get("/tags/go").AssertNotFound()
	s.Get("/tags").AssertNotFound()
	if got := cms.Problems(s.ctx()); len(got) != 0 {
		t.Errorf("problems: %v", got)
	}
}

func TestStandaloneTermHandlers(t *testing.T) {
	t.Parallel()
	s := termSite(t, func(route *routing.Router, _ *skriveri.CMS) {
		route.Get("/topics", skriveri.TermIndex("tags", "tags/index", skriveri.WithData(func(_ *web.Request) (map[string]any, error) {
			return map[string]any{"note": "hi"}, nil
		})))
		route.Get("/topics/{slug}", skriveri.ShowTerm("tags", "tags.show", skriveri.IncludeFuture(), skriveri.WithQuery(func(q content.EntryQuery) content.EntryQuery {
			q.Collection = "blog"
			return q
		})))
		route.Get("/inertia/topics", skriveri.TermIndexPage("tags", "Topics/Index"))
		route.Get("/inertia/topics/{slug}", skriveri.ShowTermPage("tags", "Topics/Show"))
		route.Get("/nope/{slug}", skriveri.ShowTerm("nope", "tags.show"))
	}, inertiaSite)
	tagContent(t, s)

	s.Get("/topics").AssertOK().AssertViewHas("Extra", map[string]any{"note": "hi"}).
		AssertViewHas("Terms.1.Slug", "go")
	// IncludeFuture counts and lists the scheduled post; WithQuery keeps
	// the blog's entries.
	s.Get("/topics/go").AssertOK().
		AssertViewHas("Term.Count", 4).
		AssertSeeHTML(`<ul><li>[soon]</li><li>[second]</li><li>[first]</li></ul>`)

	asInertia(s.Client).Get("/inertia/topics/go").AssertOK().
		AssertJSONPath("component", "Topics/Show").
		AssertProp("term.slug", "go").
		AssertProp("term.title", "Go").
		AssertProp("term.url", "/tags/go").
		AssertProp("term.count", 3).
		AssertProp("term.data.summary", "A <small> language.").
		AssertProp("term.html.content", "<p>Go is <em>simple</em>.</p>\n").
		AssertProp("taxonomy", map[string]any{"handle": "tags", "title": "Tags", "route": "/tags/{slug}"}).
		AssertProp("entries.0.slug", "second").
		AssertProp("pagination.total", 3)
	asInertia(s.Client).Get("/inertia/topics").AssertOK().
		AssertJSONPath("component", "Topics/Index").
		AssertProp("terms.0.slug", "cms").
		AssertProp("terms.1.count", 3)

	// A route naming a taxonomy that doesn't exist is a server error that
	// says what to create.
	s.Get("/nope/go").AssertServerError()
}

func TestTermCountsHonorPageTreeVisibility(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeTaxonomyConfig(t, dir)
		pages := &content.Collection{Handle: "pages", Title: "Pages", Blueprint: "page", Tree: true, Route: "/p/{slug}"}
		if err := content.SaveCollection(filepath.Join(dir, "collections", "pages.yaml"), pages); err != nil {
			t.Fatal(err)
		}
		s := termSiteIn(t, dir, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route) }, driver...)
		s.TravelTo(day)
		parent := s.tagged(t, "pages", "parent", content.StatusDraft, time.Time{}, "go")
		child := s.tagged(t, "pages", "child", content.StatusPublished, time.Time{}, "go")
		open := s.tagged(t, "pages", "open", content.StatusPublished, time.Time{}, "go")
		wantAllowed(t, "save tree", s.cms.SavePageTree(s.ctx(), &content.PageTree{Collection: "pages", Items: []content.PageTreeItem{
			{Entry: parent.ID, Children: []content.PageTreeItem{{Entry: child.ID}}},
			{Entry: open.ID},
		}}))

		// The child's branch is hidden by its draft parent, so only the open
		// page is public, and the count agrees with the listing.
		s.Get("/tags/go").AssertOK().AssertViewHas("Term.Count", 1).
			AssertSeeHTML(`<ul><li>[open]</li></ul>`)
		s.Get("/tags").AssertOK().AssertSeeHTML(`<ul><li><a href="/tags/go">Go</a> (1)</li></ul>`)
	})
}

const twoFieldsBlogYAML = `title: Blog
fields:
  - {handle: title, type: text}
  - {handle: topics, type: terms, config: {taxonomy: tags}}
  - {handle: extra, type: terms, config: {taxonomy: tags}}
`

// An entry holding a slug in several top-level terms fields counts once:
// in the panel's lists, which agree with TermUsage, and on the public site,
// where a scheduled entry is not counted at all.
func TestTermCountsCountAnEntryOnceAcrossTermsFields(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeTaxonomyConfig(t, dir)
		writeFile(t, dir, "blueprints/blog.yaml", twoFieldsBlogYAML)
		s := termSiteIn(t, dir, func(route *routing.Router, cms *skriveri.CMS) { cms.Routes(route) }, driver...)
		s.TravelTo(day)
		past := day.AddDate(0, 0, -1)
		s.save(t, &content.Entry{Collection: "blog", Slug: "both", Date: past, Data: obj{
			"title": "Both", "topics": []any{"go"}, "extra": []any{"go"},
		}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "one", Date: past, Data: obj{
			"title": "One", "extra": []any{"go"},
		}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "soon", Date: day.AddDate(0, 0, 1), Data: obj{
			"title": "Soon", "topics": []any{"go"}, "extra": []any{"go"},
		}})

		// The panel counts every entry once: both, one, and soon.
		ctx := s.ctx()
		list, _, err := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := summaries(list); got != "go=3" {
			t.Errorf("Terms = %s, want go=3", got)
		}
		if n, err := s.cms.TermUsage(ctx, "tags", "go"); err != nil || n != 3 {
			t.Errorf("TermUsage(go) = %d, %v; want 3", n, err)
		}

		// The public site leaves out the scheduled entry, once per entry.
		s.Get("/tags/go").AssertOK().AssertViewHas("Term.Count", 2)
		s.Get("/tags").AssertOK().AssertSeeHTML(`<ul><li><a href="/tags/go">Go</a> (2)</li></ul>`)
	})
}
