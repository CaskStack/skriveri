package skriveri_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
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

func versioned(version string, body map[string]any) map[string]any {
	body["version"] = version
	return body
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
			{"handle": "blog", "title": "Blog", "dated": true, "route": "/blog/{slug}", "blueprint": "blog", "revisions": false, "count": 2},
			{"handle": "pages", "title": "Pages", "dated": false, "route": nil, "blueprint": "page", "revisions": false, "count": 0},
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
		s.undated(t, &content.Entry{Collection: "blog", Slug: "special", Status: content.StatusDraft, Data: map[string]any{"title": "Hello World"}})

		// Newest first: the undated entry sorts last.
		s.Get("/cp/collections/blog").
			AssertOK().
			AssertInertia("Entries/Index").
			AssertProp("collection.handle", "blog").
			AssertProp("filters", map[string]any{"search": "", "full_text": false, "status": ""}).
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
	// An entry exists, but the page no longer lists entries to pick from.
	s.post(t, "hello", "Hello", "")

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
		// A new entry links to nothing yet: the field gets its target, and
		// searches for the rest.
		AssertProp("options.entries.related", map[string]any{
			"collections": []map[string]any{{"handle": "blog", "title": "Blog", "access": "ok"}},
			"selected":    map[string]any{},
		})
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
		AssertProp("options.entries.links", map[string]any{
			"collections": []map[string]any{{"handle": "notes", "title": "Notes", "access": "ok"}},
			"selected":    map[string]any{},
		})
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
			AssertProp("errors.slug", "Use lowercase letters, digits, and single hyphens, such as my-first-post.").
			AssertProp("errors.status", "Choose Draft or Published.").
			AssertPropMissing("errors.date").
			Prop[map[string]string]("errors")
		if got := errs["data.title"]; got != "This field is required." {
			t.Errorf("errors[data.title] = %q", got)
		}
		if got := errs["data.views"]; got != "Must be a whole number." {
			t.Errorf("errors[data.views] = %q", got)
		}
		if len(errs) != 5 {
			t.Errorf("errors = %v, want slug, status, data.title, data.views, data.nope", errs)
		}

		// A bad entry date.
		asInertia(s.Client).WithoutRedirects().From("/cp/collections/blog/create").
			PostBody("/cp/collections/blog", "application/json", []byte(`{"slug": "ok", "status": "draft", "date": "yesterday", "data": {"title": "x"}}`)).
			AssertRedirectBackWithErrors("date")
		// It is reported with every other problem, not instead of them.
		s.WithHeader("Referer", "/cp/collections/blog/create").WithHeader("X-Inertia", "true").WithoutRedirects().
			PostBody("/cp/collections/blog", "application/json", []byte(`{"slug": "Bad Slug", "status": "live", "date": "yesterday", "data": {"title": ""}}`)).
			AssertRedirectBackWithErrors("slug", "status", "date", "data.title")
		errs = asInertia(s.Client).Get("/cp/collections/blog/create").
			AssertProp("errors.date", "Enter a valid date.").
			Prop[map[string]string]("errors")
		if len(errs) != 4 {
			t.Errorf("errors = %v, want slug, status, date, data.title", errs)
		}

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
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("hello", "draft", page.Prop[string]("entry.date"), data)))).
			AssertRedirect(edit)
		again, _ := s.cms.Entry(s.ctx(), e.ID)
		if !reflect.DeepEqual(again.Data, e.Data) || !again.Date.Equal(e.Date) || !again.UpdatedAt.Equal(before) {
			t.Fatalf("a round trip changed the entry:\n%#v\n%#v", e.Data, again.Data)
		}

		// Update: back to the page with a flash.
		data["title"] = "Hello again"
		data["views"] = 3
		asInertia(s.Client).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("hello-again", "published", nil, data)))).
			AssertRedirect(edit)
		page = asInertia(s.Client).Get(edit).
			AssertFlash("success", "Entry saved.").
			AssertProp("entry.slug", "hello-again").
			AssertProp("entry.status", "published").
			AssertProp("entry.date", nil).
			AssertProp("entry.data.views", 3).
			AssertProp("entry.data.title", "Hello again")

		// A taken slug.
		other := s.post(t, "taken", "Taken", "")
		asInertia(s.Client).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("taken", "published", nil, data)))).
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

// A browser holds integers as float64, so a save of an unrelated field
// sends a stored integer above 2^53 rounded. The stored value stays; an
// integer that was really changed is saved as sent.
func TestASaveKeepsAnIntegerTheBrowserRounded(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "big", Data: map[string]any{"title": "Big", "views": int64(9007199254740993)}})
		edit := "/cp/collections/blog/" + e.ID
		put := func(views any) {
			t.Helper()
			page := asInertia(s.Client).Get(edit).AssertOK()
			data := map[string]any{"title": "Changed " + fmt.Sprint(views), "views": views}
			asInertia(s.Client).WithoutRedirects().From(edit).
				PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload(e.Slug, "draft", nil, data)))).
				AssertRedirect(edit)
		}

		// 2^53 + 1 as the browser sends it back: 2^53.
		put(float64(9007199254740992))
		got, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Data["views"] != int64(9007199254740993) {
			t.Fatalf("views = %#v, want the stored 9007199254740993", got.Data["views"])
		}

		put(float64(5))
		if got, _ = s.cms.Entry(s.ctx(), e.ID); got.Data["views"] != int64(5) {
			t.Fatalf("an edited views = %#v, want 5", got.Data["views"])
		}
	})
}

// callTool calls an MCP tool on the site's own server, as an agent would.
func callTool(t *testing.T, s *site, name string, args map[string]any) *sdk.CallToolResult {
	t.Helper()
	ctx := s.ctx()
	server := mcp.NewServer(s.cms.MCPService(), mcp.Options{})
	serverSide, clientSide := sdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil || res.IsError {
		t.Fatalf("%s: %v, %v", name, res, err)
	}

	return res
}

// A save that changes nothing, from the panel or from an agent, leaves the
// entry as it is: its updated_at, and with flat files the file itself,
// byte for byte, even when the file was written by hand.
func TestAnUnchangedSaveChangesNothing(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		var e *content.Entry
		path := filepath.Join(s.dir, "collections", "blog", "by-hand.md")
		if driver == nil {
			// Keys out of order, a comment, and a date that is a day.
			writeFile(t, s.dir, "collections/blog/by-hand.md", "---\n# Written by hand.\ntitle: By hand\nid: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6\ndate: 2026-10-14\ncreated_at: 2026-01-01T00:00:00Z\nupdated_at: 2026-01-01T00:00:00Z\nviews: 3\npublished_on: 2026-10-14\nevent_at: 2026-10-14T09:30:00+02:00\ntags: [go]\n---\nThe body.\n")
			reloadStore(t, s)
			var err error
			if e, err = s.cms.Entry(s.ctx(), "01HZY3N7Q8V9W0X1Y2Z3A4B5C6"); err != nil {
				t.Fatal(err)
			}
		} else {
			e = s.save(t, &content.Entry{Collection: "blog", Slug: "by-hand", Date: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), Data: map[string]any{
				"title": "By hand", "views": 3, "published_on": "2026-10-14", "event_at": "2026-10-14T09:30:00+02:00", "tags": []any{"go"}, "content": "The body.",
			}})
		}
		before, _ := os.ReadFile(path)
		s.Travel(time.Hour)
		edit := "/cp/collections/blog/" + e.ID

		// The panel sends back what the edit page holds.
		page := asInertia(s.Client).Get(edit).AssertOK()
		asInertia(s.Client).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload(e.Slug, page.Prop[string]("entry.status"), page.Prop[string]("entry.date"), page.Prop[map[string]any]("entry.data"))))).
			AssertRedirect(edit)
		// An agent sets the title it already has.
		callTool(t, s, "update_entry", map[string]any{"if_version": skriveri.EntryVersion(e), "id": e.ID, "data": map[string]any{"title": "By hand"}})

		after, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !after.UpdatedAt.Equal(e.UpdatedAt) {
			t.Errorf("updated_at moved from %v to %v", e.UpdatedAt, after.UpdatedAt)
		}
		if driver == nil {
			if got, _ := os.ReadFile(path); string(got) != string(before) {
				t.Errorf("the file changed:\n%s\nwant:\n%s", got, before)
			}
		}
	})
}

// A published entry dated in the future is scheduled, in the index and
// on the edit page.
func TestScheduledEntriesAreMarked(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.TravelTo(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	later := s.save(t, &content.Entry{Collection: "blog", Slug: "later", Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), Data: map[string]any{"title": "Later"}})
	s.save(t, &content.Entry{Collection: "blog", Slug: "draft", Status: content.StatusDraft, Date: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), Data: map[string]any{"title": "Draft"}})
	s.save(t, &content.Entry{Collection: "blog", Slug: "past", Date: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), Data: map[string]any{"title": "Past"}})

	s.Get("/cp/collections/blog").
		AssertProp("entries.0.slug", "draft").
		AssertProp("entries.0.scheduled", false).
		AssertProp("entries.1.slug", "later").
		AssertProp("entries.1.scheduled", true).
		AssertProp("entries.1.status", "published").
		AssertProp("entries.2.scheduled", false)
	s.Get("/cp/collections/blog/"+later.ID).AssertProp("entry.scheduled", true)

	// Once its date passes, it is published like any other.
	s.TravelTo(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC))
	s.Get("/cp/collections/blog/"+later.ID).AssertProp("entry.scheduled", false)
}

// The panel words validation errors for people, from the rule and the
// field's config; agents keep the precise message.
func TestThePanelWordsValidationErrorsForPeople(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "blueprints/post.yaml", `fields:
  - handle: title
    type: text
    required: true
    config:
      max_length: 5
  - handle: category
    type: select
    config:
      options:
        - value: guides
          label: Guides
        - value: product
          label: Product
  - handle: rating
    type: integer
    config:
      min: 1
      max: 5
  - handle: tags
    type: entries
    config:
      max_items: 1
  - handle: day
    type: date
`)
	writeFile(t, dir, "collections/posts.yaml", "title: Posts\nblueprint: post\n")
	client, _ := newCMS(t, dir, nil, local)

	client.PostJSON("/cp/collections/posts", payload("x", "draft", nil, map[string]any{
		"title": "Too long", "category": "news", "rating": 9, "tags": []string{"01HZY3N7Q8V9W0X1Y2Z3A4B5C6", "01HZY3N7Q8V9W0X1Y2Z3A4B5C7"}, "day": "soon",
	})).
		AssertUnprocessable().
		AssertInvalidMessage("data.title", "Must be 5 characters or fewer.").
		AssertInvalidMessage("data.category", "Choose one of: Guides, Product.").
		AssertInvalidMessage("data.rating", "Must be between 1 and 5.").
		AssertInvalidMessage("data.tags", "Choose 1 item or fewer.").
		AssertInvalidMessage("data.day", "Enter a valid date, without a time of day.")
	client.PostJSON("/cp/collections/posts", payload("x", "draft", "someday", map[string]any{"title": "Ok"})).
		AssertInvalidMessage("date", "Enter a valid date.")
}

func TestLiveEditsRequireTheOriginalVersion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		e := s.post(t, "entry", "Original", content.StatusDraft)
		for _, tc := range []struct {
			path string
			body func(string) map[string]any
			prop string
		}{
			{"/cp/collections/blog/" + e.ID, func(title string) map[string]any {
				return payload("entry", "draft", nil, map[string]any{"title": title})
			}, "entry.data.title"},
			{"/cp/globals/site", func(title string) map[string]any { return map[string]any{"data": map[string]any{"site_name": title}} }, "values.site_name"},
		} {
			read := func() string { return asInertia(s.with("super")).Get(tc.path).AssertOK().Prop[string]("live_version") }
			original := read()
			asJSON(s.with("super")).PutJSON(tc.path, tc.body("Missing")).AssertStatus(409).AssertJSONPath("code", "version_conflict")
			asInertia(s.with("super")).WithoutRedirects().From(tc.path).PutBody(tc.path, "application/json", jsonBody(t, versioned(original, tc.body("First")))).AssertRedirect(tc.path)
			current := read()
			if original == current || original == "" || current == "" {
				t.Fatal("expected a new live version")
			}
			asInertia(s.with("super")).WithoutRedirects().From(tc.path).PutBody(tc.path, "application/json", jsonBody(t, versioned(original, tc.body("Second")))).AssertRedirectBackWithErrors("version_conflict")
			asInertia(s.with("super")).Get(tc.path).AssertProp(tc.prop, "First").AssertProp("live_version", current)
			asInertia(s.with("super")).WithoutRedirects().From(tc.path).PutBody(tc.path, "application/json", jsonBody(t, versioned(current, tc.body("Combined")))).AssertRedirect(tc.path)
			asInertia(s.with("super")).Get(tc.path).AssertProp(tc.prop, "Combined")
		}
	})
}
