package skriveri_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// recordingShelves is fakeShelves that notes each site it is asked to
// scope or allow, in the storage form the core passes it.
type recordingShelves struct {
	fakeShelves
	mu    sync.Mutex
	asked []string
}

func (r *recordingShelves) ExtensionName() string { return "recording-shelves" }

func (r *recordingShelves) note(site string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, site)
}

func (r *recordingShelves) ScopeSite(ctx context.Context, site string) (string, error) {
	scoped, err := r.fakeShelves.ScopeSite(ctx, site)
	if err == nil {
		r.note("scope:" + scoped)
	}

	return scoped, err
}

func (r *recordingShelves) AllowSite(ctx context.Context, site string) error {
	r.note("allow:" + site)

	return r.fakeShelves.AllowSite(ctx, site)
}

// forget clears what was asked, and returns it.
func (r *recordingShelves) forget() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.asked
	r.asked = nil

	return out
}

// shelvesPreviewSite is a site with the fake shelves, whose public pages
// are the main shelf's at /blog and shelf b's at /b/blog, and one blog
// post on each shelf.
func shelvesPreviewSite(t *testing.T) (s *site, rec *recordingShelves, hello, hei *content.Entry) {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	rec = &recordingShelves{}
	cms := skriveri.New()
	cms.Extend(rec)
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    siteViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			cms.Routes(route)
		}},
	}, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false", "APP_ENV": "local"}))
	s = &site{Client: client, cms: cms, dir: dir}
	s.TravelTo(day)
	hello = dated(s, t, "hello", "Hello", content.StatusPublished, day, nil)
	hei, err := cms.SaveEntry(s.onShelf("b"), &content.Entry{Collection: "blog", Slug: "hei", Status: content.StatusPublished, Date: day, Data: map[string]any{"title": "Hei"}})
	if err != nil {
		t.Fatal(err)
	}

	return s, rec, hello, hei
}

// onShelf returns the site's context working on a shelf.
func (s *site) onShelf(shelf string) context.Context {
	return context.WithValue(s.ctx(), fakeShelfKey{}, shelf)
}

func TestAPreviewIsShownOnItsOwnShelfOnly(t *testing.T) {
	t.Parallel()
	s, rec, hello, hei := shelvesPreviewSite(t)
	rec.forget()

	// A preview of the main shelf's entry: on its URL, not on shelf b's.
	p, err := s.cms.StartPreview(s.ctx(), skriveri.PreviewInput{Collection: "blog", Entry: hello.ID, Slug: "hello", Date: day, Values: map[string]any{"title": "Hello, revised"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.URL, "/blog/hello?") {
		t.Fatalf("URL = %q", p.URL)
	}
	param := "?" + skriveri.PreviewParameter + "=" + p.Token
	assertPreviewed(t, "the main shelf", s.Get(p.URL).AssertOK().AssertSeeHTML(`<h1>Hello, revised</h1>`).AssertSee("shelf-"+`"`))
	s.Get("/b/blog/hello" + param).AssertNotFound()
	assertNotPreviewed(t, "shelf b's page of another entry", s.Get("/b/blog/hei"+param).AssertOK().AssertSeeHTML(`<h1>Hei</h1>`))
	// Shelf b's own page is as it is stored, whatever token it carries.
	s.Get("/b/blog/hei" + param).AssertDontSee("revised")

	// A preview of shelf b's entry, started from the main shelf: its URL
	// is shelf b's, and only shelf b's page shows it.
	rec.forget()
	q, err := s.cms.StartPreview(s.ctx(), skriveri.PreviewInput{Collection: "blog", Entry: hei.ID, Slug: "hei", Date: day, Values: map[string]any{"title": "Hei, revised"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(q.URL, "/b/blog/hei?") {
		t.Fatalf("URL = %q, want shelf b's", q.URL)
	}
	if asked := rec.forget(); !slices.Contains(asked, "allow:b") {
		t.Errorf("starting a preview of an entry on shelf b asked %v, want the site b allowed", asked)
	}
	assertPreviewed(t, "shelf b", s.Get(q.URL).AssertOK().AssertSeeHTML(`<h1>Hei, revised</h1>`).AssertSeeHTML(`<meta name="robots" content="noindex, shelf-b">`))
	s.Get("/blog/hei?" + skriveri.PreviewParameter + "=" + q.Token).AssertNotFound()

	// A new entry is placed on the shelf the call works on, and shown there.
	n, err := s.cms.StartPreview(s.onShelf("b"), skriveri.PreviewInput{Collection: "blog", Values: map[string]any{"title": "Nytt"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(n.URL, "/b/blog/nytt?") {
		t.Fatalf("a new entry on shelf b: URL = %q", n.URL)
	}
	assertPreviewed(t, "a new entry on shelf b", s.Get(n.URL).AssertOK().AssertSeeHTML(`<h1>Nytt</h1>`))
	s.Get("/blog/nytt?" + skriveri.PreviewParameter + "=" + n.Token).AssertNotFound()
	// The same slug on the main shelf is another entry's page, which a
	// preview of shelf b's does not touch.
	m, err := s.cms.StartPreview(s.ctx(), skriveri.PreviewInput{Collection: "blog", Slug: "hello", Date: day, Values: map[string]any{"title": "A new Hello"}})
	if err != nil {
		t.Fatal(err)
	}
	assertPreviewed(t, "a new entry on the main shelf", s.Get(m.URL).AssertOK().AssertSeeHTML(`<h1>A new Hello</h1>`))
	s.Get("/b/blog/hello?" + skriveri.PreviewParameter + "=" + m.Token).AssertNotFound()
}

func TestAPreviewAsksForTheSiteOfTheEntry(t *testing.T) {
	t.Parallel()
	s, rec, hello, hei := shelvesPreviewSite(t)
	locked := context.WithValue(s.ctx(), fakeLockedKey{}, true)
	col, err := s.cms.Collection(s.ctx(), "blog")
	if err != nil {
		t.Fatal(err)
	}

	// An actor that may not work on shelf b may not preview there: not an
	// entry stored on it, and not a new entry the call places on it.
	_, err = s.cms.StartPreview(locked, skriveri.PreviewInput{Collection: "blog", Entry: hei.ID, Slug: "hei", Date: day, Values: map[string]any{"title": "x"}})
	wantForbidden(t, "a locked context previewing shelf b's entry", err, "use shelf b")
	lockedOnB := context.WithValue(locked, fakeShelfKey{}, "b")
	_, err = s.cms.StartPreview(lockedOnB, skriveri.PreviewInput{Collection: "blog", Slug: "new", Values: map[string]any{"title": "x"}})
	wantForbidden(t, "a locked context previewing a new entry on shelf b", err, "use shelf b")
	if _, err := s.cms.StartPreview(locked, skriveri.PreviewInput{Collection: "blog", Entry: hello.ID, Slug: "hello", Date: day, Values: map[string]any{"title": "x"}}); err != nil {
		t.Errorf("a locked context previewing the main shelf's entry: %v", err)
	}

	// The edit page's answer is the same: no preview is offered where
	// starting one would be refused, and the reason says why.
	ok, reason := s.cms.CanPreview(locked, col, hei)
	if ok || !strings.Contains(reason, "site") {
		t.Errorf("CanPreview(locked, shelf b's entry) = %v, %q", ok, reason)
	}
	if ok, reason := s.cms.CanPreview(lockedOnB, col, nil); ok || reason == "" {
		t.Errorf("CanPreview(locked, new entry on shelf b) = %v, %q", ok, reason)
	}
	if ok, reason := s.cms.CanPreview(locked, col, hello); !ok || reason != "" {
		t.Errorf("CanPreview(locked, the main shelf's entry) = %v, %q", ok, reason)
	}
	if ok, _ := s.cms.CanPreview(s.ctx(), col, hei); !ok {
		t.Error("an unlocked context may not preview shelf b's entry")
	}

	// Showing the page asks for the entry's shelf as well.
	p, err := s.cms.StartPreview(s.ctx(), skriveri.PreviewInput{Collection: "blog", Entry: hei.ID, Slug: "hei", Date: day, Values: map[string]any{"title": "Hei, revised"}})
	if err != nil {
		t.Fatal(err)
	}
	rec.forget()
	s.Get(p.URL).AssertOK().AssertSeeHTML(`<h1>Hei, revised</h1>`)
	if asked := rec.forget(); !slices.Contains(asked, "allow:b") {
		t.Errorf("showing a preview on shelf b asked %v, want the site b allowed", asked)
	}
}
