package skriveri_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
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
	"github.com/caskstack/skriveri/storage"
)

// The live preview tests' content: a dated "news" collection with
// revisions on, whose blueprint has a required summary, a relationship, a
// terms field, and a replicator; the "topics" taxonomy; a "pages"
// collection without a route; and an "archive" collection whose route
// needs a date.

const newsBlueprintYAML = `title: News
fields:
  - {handle: title, type: text, required: true}
  - {handle: summary, type: textarea, required: true}
  - {handle: content, type: markdown}
  - {handle: views, type: integer}
  - {handle: related, type: entries, config: {collection: news}}
  - {handle: topics, type: terms, config: {taxonomy: topics}}
  - handle: blocks
    type: replicator
    sets:
      - handle: text
        fields:
          - {handle: body, type: markdown}
      - handle: quote
        fields:
          - {handle: words, type: text, required: true}
          - {handle: rank, type: integer}
`

const pageBlueprintYAML = `title: Page
fields:
  - {handle: title, type: text, required: true}
  - {handle: content, type: markdown}
`

// writePreviewConfig writes the preview tests' configuration to dir.
func writePreviewConfig(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, dir, "blueprints/news.yaml", newsBlueprintYAML)
	writeFile(t, dir, "blueprints/page.yaml", pageBlueprintYAML)
	writeFile(t, dir, "collections/news.yaml", "title: News\nroute: /news/{slug}\ndated: true\nrevisions: true\n")
	writeFile(t, dir, "collections/pages.yaml", "title: Pages\nblueprint: page\n")
	writeFile(t, dir, "collections/archive.yaml", "title: Archive\nblueprint: page\nroute: /archive/{year}/{slug}\n")
	writeFile(t, dir, "taxonomies/topics.yaml", "title: Topics\nroute: /topics/{slug}\n")
}

// previewViews are the preview tests' views.
func previewViews() fstest.MapFS {
	return fstest.MapFS{
		"news/show.html": {Data: []byte(`<h1>{{.Entry.Title}}</h1>
<p class="status">{{.Entry.Status}}</p>
<p class="url">{{.Entry.URL}}</p>
<div class="body">{{.Entry.Content}}</div>
<p class="summary">{{.Entry.Get "summary"}}</p>
{{range .Entry.Related "related"}}<a class="related">{{.Slug}}:{{.Title}}</a>{{end}}
{{range .Entry.Blocks "blocks"}}<b class="{{.Type}}">{{if eq .Type "text"}}{{.HTML "body"}}{{else}}{{.Get "words"}}|{{.Get "rank"}}{{end}}</b>{{end}}
`)},
		"news/index.html":   {Data: []byte(`<ul>{{range .Entries}}<li>{{.Slug}}:{{.Title}}</li>{{end}}</ul>`)},
		"topics/show.html":  {Data: []byte(`<h1>{{.Term.Title}}</h1><ul>{{range .Entries}}<li>{{.Slug}}:{{.Title}}</li>{{end}}</ul>`)},
		"archive/show.html": {Data: []byte(`<h1>{{.Entry.Title}}</h1>`)},
		"home.html":         {Data: []byte(`<ul>{{range skriveriEntries "news"}}<li>{{.Slug}}:{{.Title}}</li>{{end}}</ul>{{with skriveriEntry "news" "first"}}<p class="one">{{.Title}}</p>{{end}}`)},
	}
}

// previewRoles are the fake roles of the preview tests.
var previewRoles = fakeRoles{
	"writer":  {"create news entries", "edit news entries", "publish news entries", "create archive entries"},
	"drafter": {"create news entries", "edit news entries"},
	"reader":  {"view news entries"},
}

// admin may use the control panel; other users may not.
var admin = &user{ID: 7, IsAdmin: true}

// previewSite builds an application with the preview tests' content and
// views, CMS.Routes, a home page behind PreviewMiddleware, and Inertia
// pages at /i/news (which need the inertiaSite option). Only
// admins may use the control panel; Config.User makes the panel's user
// the actor, and fake roles from the X-Roles header limit it.
func previewSite(t *testing.T, configure func(cfg *skriveri.Config), with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writePreviewConfig(t, dir)
	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.Authorize = func(r *web.Request) (bool, error) { return r.User[user]().IsAdmin, nil }
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: fmt.Sprint(r.User[user]().ID)}, nil
		}
		if configure != nil {
			configure(cfg)
		}
	})
	fx := &fakeExtension{roles: previewRoles}
	cms.Extend(fx)
	t.Cleanup(func() { _ = cms.Close() })
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH":   dir,
		"SKRIVERI_REVISIONS_PATH": filepath.Join(dir, "revisions"),
		"SKRIVERI_WATCH":          "false",
		// A cache the commands may start previews in: the failover store
		// hides what it holds, and here holds one memory store, which the
		// web server of the test shares.
		"CACHE_STORE":           "failover",
		"CACHE_FAILOVER_STORES": "memory",
	})}, with...)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms, fx},
		Views:    previewViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/", func(*web.Request) *web.Response { return web.View("home", nil) }).Middleware(skriveri.PreviewMiddleware{})
			// Pages of the application's own that say something about
			// framing, inside the preview middleware, as a handler or an
			// inner middleware says it.
			for path, headers := range map[string]http.Header{
				"/framing/deny":       {"X-Frame-Options": {"DENY"}},
				"/framing/sameorigin": {"X-Frame-Options": {"SAMEORIGIN"}},
				"/framing/none":       {"Content-Security-Policy": {"frame-ancestors 'none'"}},
			} {
				route.Get(path, func(*web.Request) *web.Response {
					res := web.View("home", nil)
					for k, v := range headers {
						res = res.WithHeader(k, v[0])
					}
					return res
				}).Middleware(skriveri.PreviewMiddleware{})
			}
			route.Get("/i/news", skriveri.IndexPage("news", "News/Index"))
			route.Get("/i/news/{slug}", skriveri.ShowPage("news", "News/Show"))
			cms.Routes(route)
		}},
	}, with...)

	return &site{Client: client, cms: cms, dir: dir}
}

// editor is a context acting for the control panel's admin, as the panel
// gives one, with roles.
func (s *site) editor(roles ...string) context.Context {
	ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "7"})
	if roles != nil {
		ctx = withRoles(ctx, roles...)
	}

	return ctx
}

// news saves a news entry.
func (s *site) news(t *testing.T, slug, title string, st content.Status, d time.Time, data map[string]any) *content.Entry {
	t.Helper()
	if data == nil {
		data = map[string]any{}
	}
	data["title"], data["summary"] = title, "About "+title

	return s.save(t, &content.Entry{Collection: "news", Slug: slug, Status: st, Date: d, Data: data})
}

// startPreview starts a preview as the admin and fails the test on error.
func (s *site) startPreview(t *testing.T, in skriveri.PreviewInput) *skriveri.Preview {
	t.Helper()
	p, err := s.cms.StartPreview(s.editor(), in)
	if err != nil {
		t.Fatalf("StartPreview(%+v): %v", in, err)
	}

	return p
}

func TestAPreviewIsKeptUnderANewToken(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	s.TravelTo(day)
	e := s.news(t, "hello", "Hello", content.StatusDraft, day, nil)

	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: e.ID, Values: map[string]any{"title": "Hello again"}, Slug: "hello", Status: content.StatusDraft})
	if len(p.Token) != 43 || strings.ContainsAny(p.Token, "+/=") {
		t.Errorf("token %q: want 43 characters of base64url", p.Token)
	}
	if want := "/news/hello?" + skriveri.PreviewParameter + "=" + p.Token; p.URL != want {
		t.Errorf("URL = %q, want %q", p.URL, want)
	}
	if want := day.Add(skriveri.PreviewLifetime); !p.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", p.ExpiresAt, want)
	}
	if p.Problems != nil {
		t.Errorf("Problems = %v, want none", p.Problems)
	}
	other := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: e.ID, Values: map[string]any{"title": "Hello again"}})
	if other.Token == p.Token {
		t.Error("two previews have one token")
	}
	// The slug is derived from the title as saving derives one.
	derived := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "Ça va, World!"}})
	if !strings.HasPrefix(derived.URL, "/news/ca-va-world?") {
		t.Errorf("a new entry's URL is %q, want its slug from the title", derived.URL)
	}
}

func TestAPreviewLeavesOutWhatItsFieldsRefuse(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Values: map[string]any{
		"title":   "Draft",
		"views":   "many",
		"unknown": "x",
		"blocks": []any{
			map[string]any{"type": "text", "body": "Hi"},
			map[string]any{"type": "quote", "rank": "high"},
			map[string]any{"type": "nope"},
			map[string]any{"type": "quote"},
		},
	}})
	if p.Problems == nil {
		t.Fatal("no problems, want the refused values")
	}
	var got []string
	for _, fe := range p.Problems.Errors {
		got = append(got, fe.Field+"/"+fe.Rule)
	}
	want := []string{"views/type", "blocks.1.rank/type", "blocks.2.type/set_type", "unknown/unknown"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("problems = %v, want %v (required fields such as summary and blocks.1.words are not enforced)", got, want)
	}
	if p.Problems.Collection != "news" || p.Problems.Blueprint != "news" || p.Problems.Entry != "draft" {
		t.Errorf("problems name %q, %q, %q", p.Problems.Collection, p.Problems.Blueprint, p.Problems.Entry)
	}
}

func TestAPreviewIsRefusedWhenItCannotBeShown(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)

	_, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "pages", Values: map[string]any{"title": "About"}})
	var unavailable *skriveri.PreviewUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Code() != skriveri.CodePreviewNoRoute || !strings.Contains(err.Error(), "route: /pages/{slug}") {
		t.Errorf("a collection without a route: got %v, want %s naming the route to add", err, skriveri.CodePreviewNoRoute)
	}
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "archive", Values: map[string]any{"title": "Old"}})
	if !errors.As(err, &unavailable) || unavailable.Code() != skriveri.CodePreviewNoURL || !strings.Contains(err.Error(), "/archive/{year}/{slug}") {
		t.Errorf("an entry the route gives no URL: got %v, want %s", err, skriveri.CodePreviewNoURL)
	}
	p, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "archive", Values: map[string]any{"title": "Old"}, Date: day})
	if err != nil || !strings.HasPrefix(p.URL, "/archive/2024/old?") {
		t.Errorf("with a date: %v, %v", p, err)
	}

	var verr *content.ValidationError
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Values: map[string]any{"summary": "No title"}})
	if !errors.As(err, &verr) || verr.For(content.AttrSlug) == nil || verr.For(content.AttrSlug).Rule != skriveri.RulePreviewNeedsSlug {
		t.Errorf("no slug and no title: got %v, want a slug error with rule %s", err, skriveri.RulePreviewNeedsSlug)
	}
	if err != nil && !strings.Contains(err.Error(), "title or a slug") && !strings.Contains(err.Error(), "slug, or a title") {
		t.Errorf("error = %v, want it to say a title or a slug is needed", err)
	}
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "!!!"}})
	if !errors.As(err, &verr) || verr.For(content.AttrSlug) == nil || verr.For(content.AttrSlug).Rule != skriveri.RulePreviewNeedsSlug {
		t.Errorf("a title with no letter or digit: got %v, want the same error", err)
	}
	if _, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Slug: "by-hand", Values: map[string]any{"title": ""}}); err != nil {
		t.Errorf("a slug typed by hand with an empty title: %v, want a preview (required is not enforced)", err)
	}
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Slug: "Not A Slug", Values: map[string]any{"title": "x"}})
	if !errors.As(err, &verr) || verr.For(content.AttrSlug) == nil {
		t.Errorf("an invalid slug: got %v, want a slug error", err)
	}
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Status: "live", Values: map[string]any{"title": "x"}})
	if !errors.As(err, &verr) || verr.For(content.AttrStatus) == nil {
		t.Errorf("an invalid status: got %v, want a status error", err)
	}
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Entry: "01HZY3N7Q8V9W0X1Y2Z3A4B5C6", Values: map[string]any{"title": "x"}})
	if !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("an unknown entry: got %v, want not found", err)
	}
	_, err = s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "nope", Values: map[string]any{"title": "x"}})
	if !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("an unknown collection: got %v, want not found", err)
	}
	// The ability saving needs: a drafter may preview a draft, not a
	// published entry.
	_, err = s.cms.StartPreview(s.editor("drafter"), skriveri.PreviewInput{Collection: "news", Status: content.StatusPublished, Values: map[string]any{"title": "x"}})
	wantForbidden(t, "a drafter previewing a published entry", err, "publish news entries")
	_, err = s.cms.StartPreview(s.editor("reader"), skriveri.PreviewInput{Collection: "news", Status: content.StatusDraft, Values: map[string]any{"title": "x"}})
	wantForbidden(t, "a reader", err, "create news entries")
	if _, err = s.cms.StartPreview(s.editor("drafter"), skriveri.PreviewInput{Collection: "news", Status: content.StatusDraft, Values: map[string]any{"title": "x"}}); err != nil {
		t.Errorf("a drafter previewing a draft: %v", err)
	}
}

func TestPreviewsNeedTheControlPanel(t *testing.T) {
	t.Parallel()
	s := previewSite(t, func(cfg *skriveri.Config) { cfg.ControlPanel = false })
	_, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "x"}})
	var unavailable *skriveri.PreviewUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Code() != skriveri.CodePreviewPanelOff {
		t.Errorf("got %v, want %s", err, skriveri.CodePreviewPanelOff)
	}
}

func TestUpdatingAndEndingAPreview(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	s.TravelTo(day)
	e := s.news(t, "hello", "Hello", content.StatusDraft, day, nil)
	in := skriveri.PreviewInput{Collection: "news", Entry: e.ID, Values: map[string]any{"title": "One"}, Status: content.StatusDraft}
	p, err := s.cms.StartPreview(s.editor("drafter"), in)
	if err != nil {
		t.Fatal(err)
	}

	// Its owner updates it, which keeps it for its lifetime again.
	s.Travel(20 * time.Minute)
	in.Values = map[string]any{"title": "Two"}
	in.Collection, in.Entry = "", ""
	updated, err := s.cms.UpdatePreview(s.editor("drafter"), p.Token, in)
	if err != nil {
		t.Fatalf("the owner's update: %v", err)
	}
	if updated.Token != p.Token || !updated.ExpiresAt.Equal(s.Now().Add(skriveri.PreviewLifetime)) {
		t.Errorf("updated = %+v", updated)
	}
	s.Travel(20 * time.Minute)
	if _, err := s.cms.UpdatePreview(s.editor("drafter"), p.Token, in); err != nil {
		t.Errorf("40 minutes after it started, 20 after its update: %v", err)
	}
	// Another actor needs the ability to save the entry.
	other := skriveri.WithActor(withRoles(s.ctx(), "reader"), skriveri.Actor{ID: "8"})
	_, err = s.cms.UpdatePreview(other, p.Token, in)
	wantForbidden(t, "a reader's update", err, "edit news entries")
	wantForbidden(t, "a reader ending it", s.cms.EndPreview(other, p.Token), "edit news entries")
	writer := skriveri.WithActor(withRoles(s.ctx(), "writer"), skriveri.Actor{ID: "9"})
	if _, err := s.cms.UpdatePreview(writer, p.Token, in); err != nil {
		t.Errorf("a writer's update: %v", err)
	}
	// Even its owner needs publish to preview it published.
	in.Status = content.StatusPublished
	_, err = s.cms.UpdatePreview(s.editor("drafter"), p.Token, in)
	wantForbidden(t, "publishing in a preview without publish", err, "publish news entries")
	// It shows one entry for good.
	in.Status, in.Collection = content.StatusDraft, "pages"
	var verr *content.ValidationError
	if _, err := s.cms.UpdatePreview(s.editor(), p.Token, in); !errors.As(err, &verr) || verr.For(content.AttrCollection) == nil {
		t.Errorf("moving it to another collection: %v", err)
	}

	if err := s.cms.EndPreview(s.editor("drafter"), p.Token); err != nil {
		t.Fatal(err)
	}
	in.Collection = ""
	_, err = s.cms.UpdatePreview(s.editor(), p.Token, in)
	var missing *skriveri.PreviewNotFoundError
	if !errors.As(err, &missing) || !errors.Is(err, storage.ErrNotFound) || missing.Code() != skriveri.CodePreviewNotFound {
		t.Errorf("updating an ended preview: got %v, want not found", err)
	}
	if err := s.cms.EndPreview(s.editor(), "malformed"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("ending a malformed token: %v", err)
	}

	// A preview expires 30 minutes after its last update.
	in.Collection, in.Entry = "news", e.ID
	p = s.startPreview(t, in)
	s.Travel(skriveri.PreviewLifetime + time.Second)
	if _, err := s.cms.UpdatePreview(s.editor(), p.Token, in); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("updating an expired preview: %v", err)
	}
}

// Laravel may call Register more than once on the same value: each
// application keeps its own previews, in its own cache.
func TestRegisterIsRepeatableWithPreviews(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writePreviewConfig(t, dir)
	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	env := laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false", "APP_ENV": "local"})
	var clients []*laraveltest.Client
	for range 3 {
		clients = append(clients, laraveltest.New(t, laravel.Options{
			Packages: []laravel.Package{cms},
			Views:    previewViews(),
			Routes:   laravel.Routes{Web: func(route *routing.Router, _ *config.Config) { cms.Routes(route) }},
		}, env))
	}
	for i, client := range clients {
		title := fmt.Sprintf("Preview %d", i)
		p, err := cms.StartPreview(client.Context(), skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": title}, Slug: "new"})
		if err != nil {
			t.Fatal(err)
		}
		client.Get(p.URL).AssertOK().AssertSee(title).AssertHeader("X-Skriveri-Preview", "1")
		for j, other := range clients {
			if j != i {
				other.Get(p.URL).AssertNotFound()
			}
		}
	}
}
