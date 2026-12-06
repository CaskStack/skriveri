package skriveri_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func jsonBody(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// asInertia makes a client send what Inertia's client sends with a visit.
func asInertia(c *laraveltest.Client) *laraveltest.Client {
	return c.WithHeader("X-Inertia", "true").
		WithHeader("X-Requested-With", "XMLHttpRequest").
		WithHeader("Accept", "text/html, application/xhtml+xml")
}

// payload is the JSON body the edit page sends.
func payload(slug, status string, date any, data map[string]any) map[string]any {
	return map[string]any{"slug": slug, "status": status, "date": date, "data": data}
}

func TestTheDashboardListsCollectionsAndProblems(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.post(t, "one", "One", "")
	s.post(t, "two", "Two", "")
	writeFile(t, s.dir, "collections/pages/Bad Name.md", "---\ntitle: x\n---\n")
	reloadStore(t, s)

	s.Get("/cp").
		AssertOK().
		AssertInertia("Dashboard").
		AssertProp("collections", []map[string]any{
			{"handle": "blog", "title": "Blog", "dated": true, "route": "/blog/{slug}", "blueprint": "blog", "count": 2},
			{"handle": "pages", "title": "Pages", "dated": false, "route": nil, "blueprint": "page", "count": 0},
		}).
		AssertProp("problems.0.path", s.dir+"/collections/pages/Bad Name.md").
		AssertProp("nav.collections", []map[string]string{{"handle": "blog", "title": "Blog"}, {"handle": "pages", "title": "Pages"}}).
		AssertPropMissing("flash")
}

func TestAnEmptySiteHasNoProblems(t *testing.T) {
	t.Parallel()
	client := newApp(t, local)

	client.Get("/cp").AssertOK().AssertProp("collections", []any{}).AssertProp("problems", []any{}).AssertProp("nav.collections", []any{})
}

func TestTheIndexPagesSearchesAndFilters(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
		for i := range 30 {
			st := content.StatusPublished
			if i%3 == 0 {
				st = content.StatusDraft
			}
			s.save(t, &content.Entry{Collection: "blog", Slug: fmt.Sprintf("post-%02d", i), Status: st, Date: start.AddDate(0, 0, i), Data: map[string]any{"title": fmt.Sprintf("Post %02d", i)}})
		}
		s.post(t, "special", "Hello World", content.StatusDraft)

		// Newest first: the undated entry sorts last.
		s.Get("/cp/collections/blog").
			AssertOK().
			AssertInertia("Entries/Index").
			AssertProp("collection.handle", "blog").
			AssertProp("filters", map[string]any{"search": "", "status": ""}).
			AssertProp("pagination", map[string]any{"page": 1, "per_page": 25, "total": 31}).
			AssertProp("entries.0.slug", "post-29").
			AssertProp("entries.0.title", "Post 29").
			AssertProp("entries.0.date", "2024-01-30T00:00:00Z").
			AssertProp("entries.24.slug", "post-05")
		s.Get("/cp/collections/blog?page=2").
			AssertProp("pagination.page", 2).
			AssertProp("entries.5.slug", "special").
			AssertProp("entries.5.date", nil).
			AssertPropMissing("entries.6")

		s.Get("/cp/collections/blog?search=hello+WORLD").
			AssertProp("entries.0.slug", "special").
			AssertProp("pagination.total", 1).
			AssertProp("filters.search", "hello WORLD")
		s.Get("/cp/collections/blog?search=POST-0").AssertProp("pagination.total", 10)
		s.Get("/cp/collections/blog?status=draft").
			AssertProp("filters.status", "draft").
			AssertProp("pagination.total", 11)
		s.Get("/cp/collections/blog?status=draft&search=post").AssertProp("pagination.total", 10)
		s.Get("/cp/collections/blog?status=bogus&page=abc").
			AssertProp("filters.status", "").
			AssertProp("pagination.page", 1)
	})
}

func TestTheCreatePageDescribesTheBlueprint(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	hello := s.post(t, "hello", "Hello", "")

	res := s.Get("/cp/collections/blog/create").
		AssertOK().
		AssertInertia("Entries/Edit").
		AssertProp("entry", nil).
		AssertProp("collection.title", "Blog").
		AssertProp("blueprint.handle", "blog").
		AssertProp("blueprint.fields.0", map[string]any{
			"handle": "title", "type": "text", "display": "Title", "instructions": "", "required": true,
			"config": map[string]any{"max_length": 200},
		}).
		AssertProp("blueprint.fields.1.display", "Summary").
		AssertProp("blueprint.fields.1.config", map[string]any{}).
		AssertProp("blueprint.fields.4.config.options", []map[string]string{{"value": "news", "label": "news"}, {"value": "tips", "label": "tips"}}).
		AssertProp("blueprint.fields.5.config.multiple", true).
		AssertProp("blueprint.fields.7.config.time", true).
		AssertProp("blueprint.fields.10.config.collection", "blog").
		AssertProp("options.entries.related", []map[string]string{{"id": hello.ID, "title": "Hello"}})
	_ = res
}

func TestSelectOptionsBecomeValueLabelObjects(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "blueprints/notes.yaml", `fields:
  - handle: mood
    type: select
    config:
      options:
        - happy
        - value: sad
          label: Rather sad
  - handle: links
    type: entries
`)
	writeFile(t, dir, "collections/notes.yaml", "title: Notes\n")
	client, _ := newCMS(t, dir, nil, local)

	client.Get("/cp/collections/notes/create").
		AssertProp("blueprint.title", "Notes").
		AssertProp("blueprint.fields.0.config.options", []map[string]string{{"value": "happy", "label": "happy"}, {"value": "sad", "label": "Rather sad"}}).
		AssertProp("blueprint.fields.1.config", map[string]any{"collection": "notes"}).
		AssertProp("options.entries.links", []any{})
}

// The whole editing cycle, as the panel's client drives it.
func TestCreatingEditingAndDeletingAnEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		visit := asInertia(s.Client).WithoutRedirects()

		// Invalid: errors go back to the form, keyed as the contract says.
		visit.From("/cp/collections/blog/create").
			PostJSON("/cp/collections/blog", payload("Bad Slug", "live", "yesterday", map[string]any{"views": 1.5, "title": ""})).
			AssertUnprocessable()
		res := s.WithHeader("Referer", "/cp/collections/blog/create").WithHeader("X-Inertia", "true").WithoutRedirects().
			PostBody("/cp/collections/blog", "application/json", []byte(`{"slug": "Bad Slug", "status": "live", "date": null, "data": {"views": 1.5, "title": "", "nope": 1}}`))
		res.AssertRedirect("/cp/collections/blog/create").
			AssertRedirectBackWithErrors("slug", "status", "data.title", "data.views", "data.nope").
			AssertInvalidMessage("data.title", "This field is required").
			AssertSessionMissingInput("data")
		errs := asInertia(s.Client).Get("/cp/collections/blog/create").
			AssertInertia("Entries/Edit").
			AssertProp("errors.slug", `Slug "Bad Slug" is invalid: use lowercase letters and digits separated by single hyphens, such as "my-first-post".`).
			AssertPropMissing("errors.date").
			Prop[map[string]string]("errors")
		if got := errs["data.title"]; got != "This field is required: provide a single line of text of at most 200 characters." {
			t.Errorf("errors[data.title] = %q", got)
		}
		if len(errs) != 5 {
			t.Errorf("errors = %v, want slug, status, data.title, data.views, data.nope", errs)
		}

		// A bad entry date.
		asInertia(s.Client).WithoutRedirects().From("/cp/collections/blog/create").
			PostBody("/cp/collections/blog", "application/json", []byte(`{"slug": "ok", "status": "draft", "date": "yesterday", "data": {"title": "x"}}`)).
			AssertRedirectBackWithErrors("date")

		// Valid: created, then sent to the edit page with a flash.
		body := `{"slug": "hello", "status": "draft", "date": "2024-05-01T14:30:00+02:00", "data": {
		"title": "Hello", "views": 9007199254740991, "published_on": "2024-05-01", "event_at": "2024-05-01T14:30:00+02:00",
		"summary": "", "tags": [], "featured": false, "content": "# Hi\n\nThere."}}`
		created := asInertia(s.Client).WithoutRedirects().From("/cp/collections/blog/create").
			PostBody("/cp/collections/blog", "application/json", []byte(body)).
			AssertStatus(http.StatusFound)
		e, err := s.cms.EntryBySlug(s.ctx(), "blog", "hello")
		if err != nil {
			t.Fatal(err)
		}
		edit := "/cp/collections/blog/" + e.ID
		created.AssertRedirect(edit)
		if v := e.Data["views"]; v != int64(9007199254740991) {
			t.Fatalf("views = %#v, want the exact integer", v)
		}
		if _, ok := e.Data["summary"]; ok {
			t.Fatalf("an empty summary was stored: %#v", e.Data)
		}

		page := asInertia(s.Client).Get(edit).
			AssertOK().
			AssertInertia("Entries/Edit").
			AssertFlash("success", "Entry created.").
			AssertProp("entry.id", e.ID).
			AssertProp("entry.slug", "hello").
			AssertProp("entry.status", "draft").
			AssertProp("entry.date", "2024-05-01T12:30:00Z").
			AssertProp("entry.data.published_on", "2024-05-01").
			AssertProp("entry.data.event_at", "2024-05-01T12:30:00Z").
			AssertProp("entry.data.featured", false).
			AssertProp("entry.data.content", "# Hi\n\nThere.").
			AssertPropMissing("entry.data.tags")
		data := page.Prop[map[string]any]("entry.data")

		// Sending the page's own data back changes nothing: the round trip is
		// lossless, integers and dates included.
		before := e.UpdatedAt
		s.Travel(time.Hour)
		asInertia(s.Client).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, payload("hello", "draft", page.Prop[string]("entry.date"), data))).
			AssertRedirect(edit)
		again, _ := s.cms.Entry(s.ctx(), e.ID)
		if !reflect.DeepEqual(again.Data, e.Data) || !again.Date.Equal(e.Date) || !again.UpdatedAt.Equal(before) {
			t.Fatalf("a round trip changed the entry:\n%#v\n%#v", e.Data, again.Data)
		}

		// Update: back to the page with a flash.
		data["title"] = "Hello again"
		data["views"] = 3
		asInertia(s.Client).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, payload("hello-again", "published", nil, data))).
			AssertRedirect(edit)
		asInertia(s.Client).Get(edit).
			AssertFlash("success", "Entry saved.").
			AssertProp("entry.slug", "hello-again").
			AssertProp("entry.status", "published").
			AssertProp("entry.date", nil).
			AssertProp("entry.data.views", 3).
			AssertProp("entry.data.title", "Hello again")

		// A taken slug.
		other := s.post(t, "taken", "Taken", "")
		asInertia(s.Client).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, payload("taken", "published", nil, data))).
			AssertRedirectBackWithErrors("slug").
			AssertInvalidMessage("slug", `already uses the slug "taken"`)
		_ = other

		// Delete: back to the index with a flash.
		asInertia(s.Client).WithoutRedirects().Delete(edit).
			AssertStatus(http.StatusSeeOther).
			AssertRedirect("/cp/collections/blog")
		asInertia(s.Client).Get("/cp/collections/blog").
			AssertFlash("success", `Entry "Hello again" deleted.`).
			AssertProp("pagination.total", 1)
		s.Get(edit).AssertNotFound()
	})
}

func TestUnknownCollectionsAndEntriesAreNotFound(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	post := s.post(t, "hello", "Hello", "")
	page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
	body := payload("x", "draft", nil, map[string]any{"title": "x"})

	s.Get("/cp/collections/news").AssertNotFound()
	s.Get("/cp/collections/news/create").AssertNotFound()
	s.PostJSON("/cp/collections/news", body).AssertNotFound()
	s.Get("/cp/collections/blog/01HZY3N7Q8V9W0X1Y2Z3A4B5C6").AssertNotFound()
	s.Get("/cp/collections/blog/not-an-id").AssertNotFound()
	// An entry of another collection.
	s.Get("/cp/collections/blog/" + page.ID).AssertNotFound()
	s.PutJSON("/cp/collections/blog/"+page.ID, body).AssertNotFound()
	s.Delete("/cp/collections/blog/" + page.ID).AssertNotFound()
	s.Get("/cp/collections/pages/" + post.ID).AssertNotFound()
	if _, err := s.cms.Entry(s.ctx(), page.ID); err != nil {
		t.Fatalf("the page was changed: %v", err)
	}
}

func TestAJSONClientGetsValidationErrorsAs422(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	s.PostJSON("/cp/collections/blog", payload("hello", "draft", nil, map[string]any{})).
		AssertUnprocessable().
		AssertInvalid("data.title")
	s.PostBody("/cp/collections/blog", "application/json", []byte(`not json`)).AssertBadRequest()
}

// Every panel route stays behind the gate.
func TestTheGateGuardsEveryPanelRoute(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	client, _ := newCMS(t, dir, nil, laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_DEBUG": "false", "APP_URL": "http://example.com"}))
	id := "01HZY3N7Q8V9W0X1Y2Z3A4B5C6"
	body := payload("x", "draft", nil, map[string]any{"title": "x"})

	for _, route := range []struct{ method, path string }{
		{"GET", "/cp"},
		{"GET", "/cp/collections/blog"},
		{"GET", "/cp/collections/blog/create"},
		{"POST", "/cp/collections/blog"},
		{"GET", "/cp/collections/blog/" + id},
		{"PUT", "/cp/collections/blog/" + id},
		{"DELETE", "/cp/collections/blog/" + id},
	} {
		var res *webtest.Response
		switch route.method {
		case "GET":
			res = client.Get(route.path)
		case "POST":
			res = client.PostJSON(route.path, body)
		case "PUT":
			res = client.PutJSON(route.path, body)
		case "DELETE":
			res = client.Delete(route.path)
		}
		res.AssertForbidden()
	}
	st, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := st.Entries().Count(t.Context(), content.NewQuery("blog")); n != 0 {
		t.Fatalf("a refused request saved %d entries", n)
	}
}

// JSON numbers are read exactly, so an integer beyond float64's precision
// is stored as sent.
func TestIntegersAreReadExactly(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)

		s.PostBody("/cp/collections/blog", "application/json", []byte(`{"slug": "big", "status": "draft", "date": null, "data": {"title": "Big", "views": 9007199254740993}}`))
		e, err := s.cms.EntryBySlug(s.ctx(), "blog", "big")
		if err != nil {
			t.Fatal(err)
		}
		if e.Data["views"] != int64(9007199254740993) {
			t.Fatalf("views = %#v", e.Data["views"])
		}
	})
}
