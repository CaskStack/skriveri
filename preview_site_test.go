package skriveri_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// previewHeaders are the headers that mark a response a preview changed.
var previewHeaders = []string{"Cache-Control", "X-Robots-Tag", "X-Skriveri-Preview", "Content-Security-Policy", "X-Frame-Options"}

// assertPreviewed fails the test unless res is marked as a preview.
func assertPreviewed(t *testing.T, what string, res *webtest.Response) {
	t.Helper()
	for header, want := range map[string]string{
		"Cache-Control":           "no-store",
		"X-Robots-Tag":            "noindex, nofollow",
		"X-Skriveri-Preview":      "1",
		"Content-Security-Policy": "frame-ancestors 'self'",
	} {
		if got := res.Header.Values(header); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %s = %q, want %q", what, header, got, want)
		}
	}
}

// assertNotPreviewed fails the test when res carries the preview's own
// headers.
func assertNotPreviewed(t *testing.T, what string, res *webtest.Response) {
	t.Helper()
	if res.Header.Get("X-Skriveri-Preview") != "" || strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors") || res.Header.Get("X-Robots-Tag") != "" {
		t.Errorf("%s: a page without a preview is marked as one: %v", what, res.Header)
	}
}

// assertSameResponse fails the test unless got is the response want is:
// the same status, body, and marking headers.
func assertSameResponse(t *testing.T, what string, got, want *webtest.Response) {
	t.Helper()
	if got.Status != want.Status {
		t.Errorf("%s: status %d, want the visitor's %d", what, got.Status, want.Status)
	}
	if got.Body != want.Body {
		t.Errorf("%s: the body differs from the visitor's:\n%s\nwant:\n%s", what, got.Body, want.Body)
	}
	for _, h := range previewHeaders {
		if g, w := got.Header.Values(h), want.Header.Values(h); !reflect.DeepEqual(g, w) {
			t.Errorf("%s: %s = %q, want the visitor's %q", what, h, g, w)
		}
	}
}

// cp returns a client signed in as the admin, with the writer role, who
// may use the control panel and save news entries.
func (s *site) cp() *laraveltest.Client {
	return s.ActingAs(admin).WithHeader("X-Roles", "writer")
}

// newsContent saves the entries the site tests read, at day: first and
// second are published and use the topic go; second is related to first;
// secret is a draft and soon is scheduled.
func newsContent(t *testing.T, s *site) (first, second, secret, soon *content.Entry) {
	t.Helper()
	s.TravelTo(day)
	first = s.news(t, "first", "First", "", day.AddDate(0, 0, -2), map[string]any{"topics": []any{"go"}, "content": "First body."})
	second = s.news(t, "second", "Second", "", day.AddDate(0, 0, -1), map[string]any{"topics": []any{"go"}, "related": []any{first.ID}})
	secret = s.news(t, "secret", "Secret", content.StatusDraft, day, nil)
	soon = s.news(t, "soon", "Soon", "", day.AddDate(0, 0, 1), nil)

	return first, second, secret, soon
}

func TestAPreviewShowsUnsavedEntriesOnTheirPages(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		_, _, secret, soon := newsContent(t, s)
		cp := s.cp()

		// A draft.
		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: secret.ID, Slug: "secret", Status: content.StatusDraft, Date: day,
			Values: map[string]any{"title": "Secret, revised", "content": "Now *with* words."}})
		res := cp.Get(p.URL).AssertOK().
			AssertSeeHTML(`<h1>Secret, revised</h1>`).
			AssertSeeHTML(`<p class="status">draft</p>`).
			AssertSeeHTML(`<em>with</em>`).
			AssertSeeHTML(`<p class="url">/news/secret</p>`)
		assertPreviewed(t, "a draft", res)
		assertNotPreviewed(t, "the visitor", s.Get(p.URL).AssertNotFound())

		// A scheduled entry.
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: soon.ID, Slug: "soon", Date: day.AddDate(0, 0, 1),
			Values: map[string]any{"title": "Soon, revised"}})
		assertPreviewed(t, "a scheduled entry", cp.Get(p.URL).AssertOK().AssertSeeHTML(`<h1>Soon, revised</h1>`))
		s.Get("/news/soon").AssertNotFound()

		// An entry that has never been saved.
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "Brand new", "content": "Fresh."}})
		if !strings.HasPrefix(p.URL, "/news/brand-new?") {
			t.Fatalf("URL = %q", p.URL)
		}
		assertPreviewed(t, "a new entry", cp.Get(p.URL).AssertOK().AssertSeeHTML(`<h1>Brand new</h1>`).AssertSeeHTML(`<p>Fresh.</p>`))
		// It is on its own page only.
		cp.Get("/news?" + skriveri.PreviewParameter + "=" + p.Token).AssertOK().AssertDontSee("brand-new")
		s.Get("/news/brand-new").AssertNotFound()
	})
}

func TestAPreviewReplacesAPublishedEntryWhereverItIsShown(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, _, _ := newsContent(t, s)
		cp := s.cp()
		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date,
			Values: map[string]any{"title": "First, revised", "summary": "New summary", "topics": []any{"go"}, "content": "First body."}})
		param := "?" + skriveri.PreviewParameter + "=" + p.Token

		// Its page.
		assertPreviewed(t, "its page", cp.Get(p.URL).AssertOK().
			AssertSeeHTML(`<h1>First, revised</h1>`).
			AssertSeeHTML(`<p class="summary">New summary</p>`))
		// An index, in its stored place.
		assertPreviewed(t, "the index", cp.Get("/news"+param).AssertOK().
			AssertSeeHTML(`<ul><li>second:Second</li><li>first:First, revised</li></ul>`))
		// As a related entry.
		assertPreviewed(t, "a related entry", cp.Get("/news/second"+param).AssertOK().
			AssertSeeHTML(`<a class="related">first:First, revised</a>`))
		// On a term page.
		assertPreviewed(t, "a term page", cp.Get("/topics/go"+param).AssertOK().
			AssertSeeHTML(`<li>second:Second</li><li>first:First, revised</li>`))
		// Through the view functions, on a route with PreviewMiddleware.
		assertPreviewed(t, "the view functions", cp.Get("/"+param).AssertOK().
			AssertSeeHTML(`<li>first:First, revised</li>`).
			AssertSeeHTML(`<p class="one">First, revised</p>`))
		// Visitors see what is stored.
		for _, path := range []string{"/news/first", "/news", "/news/second", "/topics/go", "/"} {
			res := s.Get(path + param).AssertOK().AssertSee("First").AssertDontSee("revised")
			assertNotPreviewed(t, "the visitor at "+path, res)
		}
		// Other drafts and scheduled entries stay hidden.
		cp.Get("/news" + param).AssertDontSee("secret").AssertDontSee("soon")
		cp.Get("/news/secret" + param).AssertNotFound()
		cp.Get("/news/soon" + param).AssertNotFound()

		// Its values are read from the cache on every request.
		if _, err := s.cms.UpdatePreview(s.editor(), p.Token, skriveri.PreviewInput{Slug: "first", Date: first.Date, Values: map[string]any{"title": "First, again"}}); err != nil {
			t.Fatal(err)
		}
		cp.Get("/news" + param).AssertSee("first:First, again")
	})
}

func TestAPreviewedSlugReplacesTheStoredOne(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, _, _ := newsContent(t, s)
		cp := s.cp()
		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first-renamed", Date: first.Date, Values: map[string]any{"title": "Renamed"}})
		if !strings.HasPrefix(p.URL, "/news/first-renamed?") {
			t.Fatalf("URL = %q", p.URL)
		}
		param := "?" + skriveri.PreviewParameter + "=" + p.Token

		assertPreviewed(t, "the new slug", cp.Get(p.URL).AssertOK().AssertSeeHTML(`<h1>Renamed</h1>`).AssertSeeHTML(`<p class="url">/news/first-renamed</p>`))
		assertPreviewed(t, "the stored slug", cp.Get("/news/first"+param).AssertNotFound())
		cp.Get("/news" + param).AssertSee("first-renamed:Renamed")
		s.Get("/news/first" + param).AssertOK().AssertSeeHTML(`<h1>First</h1>`)
		s.Get(p.URL).AssertNotFound()
	})
}

func TestAPreviewShowsStructuredFields(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, _, _ := newsContent(t, s)
		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date, Values: map[string]any{
			"title": "Blocks",
			"blocks": []any{
				map[string]any{"type": "text", "body": "Some **bold** text."},
				map[string]any{"type": "quote", "words": "Hidden words", "enabled": false},
				map[string]any{"type": "quote", "words": "Shown words", "rank": 2},
				map[string]any{"type": "quote", "words": "Bad rank", "rank": "high"},
				map[string]any{"type": "quote"},
			},
		}})
		if p.Problems == nil || len(p.Problems.Errors) != 1 || p.Problems.Errors[0].Field != "blocks.3.rank" {
			t.Fatalf("problems = %v, want blocks.3.rank alone", p.Problems)
		}
		res := s.cp().Get(p.URL).AssertOK().
			AssertSeeHTML(`<b class="text"><p>Some <strong>bold</strong> text.</p>`).
			AssertSeeHTML(`<b class="quote">Shown words|2</b>`).
			AssertSeeHTML(`<b class="quote">Bad rank|</b>`).
			AssertSeeHTML(`<b class="quote">|</b>`).
			AssertDontSee("Hidden words")
		assertPreviewed(t, "blocks", res)
	})
}

func TestAPreviewWritesNothing(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, second, secret, soon := newsContent(t, s)
		files := snapshot(t, s.dir)
		ctx := s.editor()
		type state struct {
			entry *content.Entry
			revs  int
		}
		read := func() map[string]state {
			out := map[string]state{}
			for _, e := range []*content.Entry{first, second, secret, soon} {
				got, err := s.cms.Entry(ctx, e.ID)
				if err != nil {
					t.Fatal(err)
				}
				_, n, err := s.cms.Revisions(ctx, content.EntrySubject("news", e.ID), skriveri.RevisionOptions{})
				if err != nil {
					t.Fatal(err)
				}
				out[e.ID] = state{got, n}
			}
			list, err := s.cms.Entries(ctx, content.NewQuery("news"))
			if err != nil {
				t.Fatal(err)
			}
			out["count"] = state{revs: len(list)}
			return out
		}
		before := read()

		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first-moved", Status: content.StatusDraft, Values: map[string]any{"title": "Changed", "views": 3}})
		s.cp().Get(p.URL).AssertOK()
		if _, err := s.cms.UpdatePreview(ctx, p.Token, skriveri.PreviewInput{Slug: "first-moved", Values: map[string]any{"title": "Changed again"}}); err != nil {
			t.Fatal(err)
		}
		fresh := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "Never saved"}})
		s.cp().Get(fresh.URL).AssertOK()
		if err := s.cms.EndPreview(ctx, p.Token); err != nil {
			t.Fatal(err)
		}

		if after := read(); !reflect.DeepEqual(after, before) {
			t.Errorf("the store changed:\nbefore %v\nafter  %v", before, after)
		}
		if after := snapshot(t, s.dir); !reflect.DeepEqual(after, files) {
			t.Errorf("the content directory changed")
		}
	})
}

// snapshot reads every file below dir.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func TestAPreviewIsTheVisitorsPageToEveryoneElse(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, secret, _ := newsContent(t, s)
	published := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date, Values: map[string]any{"title": "First, revised"}})
	draft := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: secret.ID, Slug: "secret", Status: content.StatusDraft, Date: day, Values: map[string]any{"title": "Secret, revised"}})
	param := func(token string) string { return "?" + skriveri.PreviewParameter + "=" + token }
	visitor := func(path string) *webtest.Response { return s.Get(path) }

	// The admin, as a writer, sees it: the cases below differ in one way.
	assertPreviewed(t, "a writer", s.cp().Get(published.URL).AssertSee("First, revised"))

	for _, c := range []struct {
		what   string
		client *laraveltest.Client
		path   string
		want   string
	}{
		{"a guest", s.Client, published.URL, "/news/first"},
		{"a user the panel's gate refuses", s.ActingAs(&user{ID: 8}), published.URL, "/news/first"},
		{"an actor who may only view", s.ActingAs(admin).WithHeader("X-Roles", "reader"), published.URL, "/news/first"},
		{"an actor who may not publish", s.ActingAs(admin).WithHeader("X-Roles", "drafter"), published.URL, "/news/first"},
		{"a malformed token", s.cp(), "/news/first" + param("not-a-token"), "/news/first"},
		{"an unknown token", s.cp(), "/news/first" + param(strings.Repeat("A", 43)), "/news/first"},
		{"another entry's URL", s.cp(), "/news/second" + param(draft.Token), "/news/second"},
		{"a draft's token for a visitor", s.Client, draft.URL, "/news/secret"},
		{"a draft's token for a user the gate refuses", s.ActingAs(&user{ID: 8}), draft.URL, "/news/secret"},
	} {
		assertSameResponse(t, c.what, c.client.Get(c.path), visitor(c.want))
	}

	// An expired preview.
	s.Travel(skriveri.PreviewLifetime + time.Second)
	assertSameResponse(t, "an expired preview", s.cp().Get(published.URL), visitor("/news/first"))
	assertSameResponse(t, "an expired draft", s.cp().Get(draft.URL), visitor("/news/secret"))
}

func TestAnEndedPreviewIsTheVisitorsPage(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, _, _ := newsContent(t, s)
	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date, Values: map[string]any{"title": "First, revised"}})
	s.cp().Get(p.URL).AssertSee("First, revised")
	if err := s.cms.EndPreview(s.editor(), p.Token); err != nil {
		t.Fatal(err)
	}
	assertSameResponse(t, "an ended preview", s.cp().Get(p.URL), s.Get("/news/first"))
}

func TestAPreviewOfADeletedEntryIsTheVisitorsPage(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, _, _ := newsContent(t, s)
	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date, Values: map[string]any{"title": "First, revised"}})
	if err := s.cms.DeleteEntry(s.editor(), first.ID); err != nil {
		t.Fatal(err)
	}
	assertSameResponse(t, "a deleted entry", s.cp().Get(p.URL), s.Get("/news/first"))
}

func TestAPreviewReachesInertiaPages(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil, inertiaSite)
	first, _, secret, _ := newsContent(t, s)
	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: secret.ID, Slug: "secret", Status: content.StatusDraft, Date: day,
		Values: map[string]any{"title": "Secret, revised", "content": "*New*"}})
	param := "?" + skriveri.PreviewParameter + "=" + p.Token
	res := asInertia(s.cp()).Get("/i/news/secret"+param).AssertOK().
		AssertProp("entry.title", "Secret, revised").
		AssertProp("entry.status", "draft").
		AssertProp("entry.html.content", "<p><em>New</em></p>\n")
	assertPreviewed(t, "ShowPage", res)
	asInertia(s.Client).Get("/i/news/secret" + param).AssertNotFound()

	p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date, Values: map[string]any{"title": "First, revised"}})
	param = "?" + skriveri.PreviewParameter + "=" + p.Token
	res = asInertia(s.cp()).Get("/i/news"+param).AssertOK().
		AssertProp("entries.1.title", "First, revised").
		AssertProp("entries.0.title", "Second")
	assertPreviewed(t, "IndexPage", res)
	assertNotPreviewed(t, "IndexPage for a visitor", asInertia(s.Client).Get("/i/news"+param).AssertProp("entries.1.title", "First"))
}
