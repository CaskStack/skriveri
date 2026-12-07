package skriveri_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// relationSite is a panel site (Config.User reads roles from X-Roles)
// whose page blueprint has an entries field linking to the blog, and one
// linking to a collection that doesn't exist.
func relationSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeFile(t, dir, "roles.yaml", testRoles)
	writeFile(t, dir, "blueprints/page.yaml", `fields:
  - handle: title
    type: text
    required: true
  - handle: links
    type: entries
    config:
      collection: blog
  - handle: elsewhere
    type: entries
    config:
      collection: nowhere
`)
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			roles := r.Header.Get("X-Roles")
			return skriveri.User{ID: "u1", Roles: strings.Split(roles, ","), Super: roles == "super"}, nil
		}
	}, append([]laraveltest.Option{local}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// option is the EntryOption the endpoints send for e.
func option(e *content.Entry, title string, scheduled bool) map[string]any {
	out := map[string]any{"id": e.ID, "title": title, "slug": e.Slug, "status": string(e.Status), "scheduled": scheduled}
	if out["status"] == "" {
		out["status"] = "published"
	}
	if !e.Date.IsZero() {
		out["date"] = e.Date.UTC().Format(time.RFC3339)
	}

	return out
}

func TestTheEntrySearchEndpoint(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		s.TravelTo(day)
		for i := range 25 {
			dated(s, t, fmt.Sprintf("post-%02d", i), fmt.Sprintf("Post %02d", i), "", day.AddDate(0, 0, -30+i), nil)
		}
		hello := dated(s, t, "special-one", "Hello World", "", day.AddDate(0, 0, -40), nil)
		idea := dated(s, t, "idea", "An idea", content.StatusDraft, day.AddDate(0, 0, -50), nil)
		soon := dated(s, t, "soon", "Coming soon", "", day.Add(time.Hour), nil)
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		api := asJSON(s.Client)
		search := func(query string) string { return "/cp/collections/blog/entries/search?" + query }

		// No q: the collection's default order (newest first), 20 at a time.
		api.Get(search("")).AssertOK().
			AssertJSONCount("entries", 20).
			AssertJSONPath("has_more", true).
			AssertJSONPath("entries.0", option(soon, "Coming soon", true)).
			AssertJSONPath("entries.1.slug", "post-24").
			AssertJSONPath("entries.19.slug", "post-06")

		// By title, ignoring case, and by slug.
		api.Get(search("q=hello+WORLD")).AssertOK().
			AssertExactJSON(map[string]any{"entries": []any{option(hello, "Hello World", false)}, "has_more": false})
		api.Get(search("q=SPECIAL-")).AssertOK().AssertJSONCount("entries", 1).AssertJSONPath("entries.0.id", hello.ID)
		api.Get(search("q=idea")).AssertOK().AssertJSONPath("entries.0", option(idea, "An idea", false))
		api.Get(search("q=nothing-like-this")).AssertOK().AssertExactJSON(map[string]any{"entries": []any{}, "has_more": false})

		// limit and has_more: 28 entries in all.
		api.Get(search("limit=5")).AssertOK().AssertJSONCount("entries", 5).AssertJSONPath("has_more", true)
		api.Get(search("limit=28")).AssertOK().AssertJSONCount("entries", 28).AssertJSONPath("has_more", false)
		api.Get(search("limit=27")).AssertOK().AssertJSONCount("entries", 27).AssertJSONPath("has_more", true)
		api.Get(search("q=post&limit=50")).AssertOK().AssertJSONCount("entries", 25).AssertJSONPath("has_more", false)

		// exclude leaves out the entry being edited, without cutting the
		// page short or claiming more than there is.
		api.Get(search("q=hello&exclude=" + hello.ID)).AssertOK().AssertExactJSON(map[string]any{"entries": []any{}, "has_more": false})
		api.Get(search("limit=27&exclude="+hello.ID)).AssertOK().AssertJSONCount("entries", 27).AssertJSONPath("has_more", false).
			AssertJSONMissing(map[string]any{"id": hello.ID})
		api.Get(search("limit=26&exclude="+soon.ID)).AssertOK().AssertJSONCount("entries", 26).AssertJSONPath("has_more", true).
			AssertJSONPath("entries.0.slug", "post-24")

		// An undated entry has no date.
		api.Get("/cp/collections/pages/entries/search").AssertOK().
			AssertExactJSON(map[string]any{"entries": []any{option(page, "About", false)}, "has_more": false})

		// The limits are enforced, and say what is allowed.
		for _, bad := range []string{"0", "51", "-1", "ten"} {
			api.Get(search("limit="+bad)).AssertUnprocessable().
				AssertJSONPath("code", "invalid_arguments").
				AssertJSONPath("errors.limit.0", fmt.Sprintf("limit must be a whole number from 1 to 50; got %q.", bad))
		}

		api.Get("/cp/collections/nowhere/entries/search").AssertNotFound().
			AssertExactJSON(map[string]any{"code": "collection_not_found", "message": "That collection doesn't exist. It may have been renamed or removed."})
	})
}

func TestTheEntryLookupEndpoint(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		hello := s.post(t, "hello", "Hello", "")
		gone := s.post(t, "gone", "Gone", "")
		if err := s.cms.DeleteEntry(s.ctx(), gone.ID); err != nil {
			t.Fatal(err)
		}
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		api := asJSON(s.Client)

		// Found, deleted, in another collection, and not an ID at all.
		q := url.Values{"id": {hello.ID, gone.ID, page.ID, "not-an-id"}}
		api.Get("/cp/collections/blog/entries/lookup?" + q.Encode()).AssertOK().
			AssertExactJSON(map[string]any{"entries": map[string]any{
				hello.ID:    option(hello, "Hello", false),
				gone.ID:     nil,
				page.ID:     nil,
				"not-an-id": nil,
			}})
		api.Get("/cp/collections/pages/entries/lookup?id[]="+page.ID).AssertOK().
			AssertJSONPath("entries."+page.ID+".title", "About")
		api.Get("/cp/collections/blog/entries/lookup").AssertOK().AssertExactJSON(map[string]any{"entries": map[string]any{}})

		// At most 100 IDs.
		many := url.Values{}
		for range 101 {
			many.Add("id", hello.ID)
		}
		api.Get("/cp/collections/blog/entries/lookup?"+many.Encode()).AssertUnprocessable().
			AssertJSONPath("code", "invalid_arguments").
			AssertJSONPath("errors.id.0", "Ask for at most 100 IDs.")
		many.Del("id")
		for range 100 {
			many.Add("id", hello.ID)
		}
		api.Get("/cp/collections/blog/entries/lookup?"+many.Encode()).AssertOK().AssertJSONPath("entries."+hello.ID+".slug", "hello")

		api.Get("/cp/collections/nowhere/entries/lookup?id="+hello.ID).AssertNotFound().AssertJSONPath("code", "collection_not_found")

		// The service method refuses too many as well.
		if _, err := s.cms.LookupEntries(s.ctx(), "blog", make([]string, 101)); err == nil {
			t.Error("LookupEntries took 101 IDs")
		}
	})
}

func TestTheEntryEndpointsNeedViewPermission(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := relationSite(t, driver...)
		post := s.post(t, "hello", "Hello", "")
		reader := asJSON(s.with("reader"))
		refusal := map[string]any{
			"code":       "forbidden",
			"permission": "view blog entries",
			"message":    `You don't have permission to do that: it needs the "view blog entries" permission. Ask an administrator if you need it.`,
		}

		reader.Get("/cp/collections/blog/entries/search?q=hello").AssertForbidden().AssertExactJSON(refusal)
		reader.Get("/cp/collections/blog/entries/lookup?id=" + post.ID).AssertForbidden().AssertExactJSON(refusal)
		// Even an Inertia-looking request gets JSON: these are JSON routes.
		asInertia(s.with("reader")).Get("/cp/collections/blog/entries/search").AssertForbidden().AssertJSONPath("code", "forbidden")
		// reader may view pages.
		reader.Get("/cp/collections/pages/entries/search").AssertOK().AssertJSONPath("has_more", false)
		asJSON(s.with("editor")).Get("/cp/collections/blog/entries/search").AssertOK().AssertJSONPath("entries.0.id", post.ID)
	})
}

func TestTheEditPageSendsTheLinkedEntries(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := relationSite(t, driver...)
		s.TravelTo(day)
		first := dated(s, t, "first", "First", "", day.AddDate(0, 0, -1), nil)
		draft := dated(s, t, "draft", "A draft", content.StatusDraft, day.AddDate(0, 0, -2), nil)
		gone := dated(s, t, "gone", "Gone", "", day.AddDate(0, 0, -3), nil)
		main := dated(s, t, "main", "Main", "", day, map[string]any{"related": []any{draft.ID, gone.ID, first.ID}})
		if err := s.cms.DeleteEntry(s.ctx(), gone.ID); err != nil {
			t.Fatal(err)
		}
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{
			"title": "About", "links": []any{first.ID}, "elsewhere": []any{first.ID},
		}})

		// The selected entries come with the page, so the field needs no
		// request to show them; a deleted one is null.
		s.with("super").Get("/cp/collections/blog/"+main.ID).AssertOK().
			AssertProp("options.entries.related", map[string]any{
				"collections": []map[string]any{{"handle": "blog", "title": "Blog", "access": "ok"}},
				"selected": map[string]any{
					draft.ID: option(draft, "A draft", false),
					gone.ID:  nil,
					first.ID: option(first, "First", false),
				},
			}).
			// The value itself is unchanged: IDs, in order.
			AssertProp("entry.data.related", []string{draft.ID, gone.ID, first.ID})

		// A target collection the user may not view is reported, with
		// nothing looked up. The permission is checked first, so a user
		// without view on a collection that doesn't exist isn't told so.
		s.with("reader").Get("/cp/collections/pages/"+page.ID).AssertOK().
			AssertProp("options.entries.links", map[string]any{
				"collections": []map[string]any{{"handle": "blog", "title": "Blog", "access": "forbidden"}},
				"selected":    map[string]any{},
			}).
			AssertProp("options.entries.elsewhere", map[string]any{
				"collections": []map[string]any{{"handle": "nowhere", "title": "Nowhere", "access": "forbidden"}},
				"selected":    map[string]any{},
			}).
			AssertProp("entry.data.links", []string{first.ID})
		s.with("super").Get("/cp/collections/pages/"+page.ID).AssertOK().
			AssertProp("options.entries.elsewhere", map[string]any{
				"collections": []map[string]any{{"handle": "nowhere", "title": "Nowhere", "access": "missing"}},
				"selected":    map[string]any{},
			}).
			AssertProp("options.entries.links.selected", map[string]any{first.ID: option(first, "First", false)}).
			AssertProp("options.entries.links.collections.0.access", "ok")
	})
}
