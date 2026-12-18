package skriveri_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// taxonomyPanelSite is taxonomySite with a Config.User that reads the
// user's roles from the X-Roles header ("super" for a super user).
func taxonomyPanelSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	exts := []skriveri.Extension{taxonomyRoles}
	client, cms := newExtendedCMS(t, dir, exts, func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1"}, nil
		}
	}, append([]laraveltest.Option{local}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

func TestTheTermsIndex(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyPanelSite(t, driver...)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		s.tagged(t, "blog", "first", "", day, "go", "laravel-go")
		s.tagged(t, "blog", "second", content.StatusDraft, day, "go")
		if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "zig", Title: "Zig"}); err != nil {
			t.Fatal(err)
		}
		super := asInertia(s.with("super"))

		page := super.Get("/cp/taxonomies/tags").AssertOK().
			AssertInertia("Taxonomies/Index").
			AssertProp("taxonomy", map[string]any{"handle": "tags", "title": "Tags", "route": "/tags/{slug}", "blueprint": "tag"}).
			AssertProp("filters", map[string]any{"search": "", "sort": "title", "direction": "asc"}).
			AssertProp("pagination", map[string]any{"page": 1, "per_page": 50, "total": 3}).
			AssertProp("terms.0", map[string]any{"slug": "go", "title": "Go", "count": 2, "stored": false, "updated_at": nil}).
			AssertProp("terms.1.slug", "laravel-go").
			AssertProp("terms.2.slug", "zig").
			AssertProp("terms.2.stored", true).
			AssertProp("nav.taxonomies", []map[string]any{{"handle": "tags", "title": "Tags"}}).
			AssertProp("can.taxonomies.tags", map[string]any{"view": true, "edit": true, "delete": true})
		if got := page.Prop[string]("terms.2.updated_at"); got == "" {
			t.Error("a stored term has no updated_at")
		}
		super.Get("/cp/taxonomies/tags?sort=count&direction=desc").
			AssertProp("terms.0.slug", "go").
			AssertProp("terms.2.slug", "zig")
		super.Get("/cp/taxonomies/tags?search=LARAVEL").
			AssertProp("pagination.total", 1).
			AssertProp("terms.0.slug", "laravel-go")
		// An unknown sort falls back to title; a page past the end is empty.
		super.Get("/cp/taxonomies/tags?sort=date&direction=sideways&page=4").
			AssertProp("filters", map[string]any{"search": "", "sort": "title", "direction": "asc"}).
			AssertProp("terms", []any{})

		// What the shared props say for each role.
		asInertia(s.with("tagger")).Get("/cp/taxonomies/tags").AssertOK().
			AssertProp("can.taxonomies.tags", map[string]any{"view": true, "edit": true, "delete": false})
		asInertia(s.with("pruner")).Get("/cp/taxonomies/tags").AssertOK().
			AssertProp("can.taxonomies.tags", map[string]any{"view": true, "edit": false, "delete": true})
		asInertia(s.with("writer")).Get("/cp").AssertOK().
			AssertProp("nav.taxonomies", []any{}).
			AssertProp("can.taxonomies", map[string]any{})

		s.with("super").Get("/cp/taxonomies/nope").AssertNotFound()
	})
}

func TestCreatingEditingRenamingAndDeletingATerm(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyPanelSite(t, driver...)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		first := s.tagged(t, "blog", "first", "", day, "go", "golang")
		about := s.tagged(t, "pages", "about", "", time.Time{}, "golang")
		super := s.with("super")
		visit := asInertia(super).WithoutRedirects()

		// Invalid: errors go back to the form.
		visit.From("/cp/taxonomies/tags/terms/create").
			PostBody("/cp/taxonomies/tags", "application/json", jsonBody(t, map[string]any{"slug": "Bad Slug", "title": "Two\nlines", "data": map[string]any{"summary": strings.Repeat("x", 51), "nope": 1}})).
			AssertRedirectBackWithErrors("slug", "title", "data.summary", "data.nope")
		errs := asInertia(super).Get("/cp/taxonomies/tags/terms/create").
			AssertInertia("Terms/Edit").
			AssertProp("term", nil).
			AssertProp("errors.slug", "Use lowercase letters, digits, and single hyphens, such as my-first-post.").
			AssertProp("errors.title", "Must be a single line, without line breaks.").
			Prop[map[string]string]("errors")
		if got := errs["data.summary"]; got != "Must be 50 characters or fewer." {
			t.Errorf("errors[data.summary] = %q", got)
		}
		if len(errs) != 4 {
			t.Errorf("errors = %v", errs)
		}
		// A JSON client gets a 422.
		asJSON(super).PostJSON("/cp/taxonomies/tags", map[string]any{"slug": "", "title": "x"}).
			AssertUnprocessable().
			AssertInvalid("slug")
		super.PostBody("/cp/taxonomies/tags", "application/json", []byte("not json")).AssertBadRequest()

		// Valid: created, then sent to the term's page.
		visit.From("/cp/taxonomies/tags/terms/create").
			PostBody("/cp/taxonomies/tags", "application/json", jsonBody(t, map[string]any{"slug": "go", "title": "Go", "data": map[string]any{"summary": "Simple.", "content": ""}})).
			AssertRedirect("/cp/taxonomies/tags/go")
		page := asInertia(super).Get("/cp/taxonomies/tags/go").AssertOK().
			AssertInertia("Terms/Edit").
			AssertFlash("success", "Term created.").
			AssertProp("taxonomy.handle", "tags").
			AssertProp("blueprint.handle", "tag").
			AssertProp("blueprint.fields.0.handle", "summary").
			AssertProp("term.slug", "go").
			AssertProp("term.title", "Go").
			AssertProp("term.data", map[string]any{"summary": "Simple."}).
			AssertProp("term.stored", true).
			AssertProp("term.count", 1).
			AssertProp("term.url", "/tags/go").
			AssertProp("entries.0.id", first.ID).
			AssertProp("entries.0.collection", "blog")
		// A slug with data already is refused.
		visit.From("/cp/taxonomies/tags/terms/create").
			PostBody("/cp/taxonomies/tags", "application/json", jsonBody(t, map[string]any{"slug": "go", "title": "Again"})).
			AssertRedirectBackWithErrors("slug").
			AssertInvalidMessage("slug", `already has a term with the slug "go"`)

		// A term that only entries use has a page too, without data.
		asInertia(super).Get("/cp/taxonomies/tags/golang").AssertOK().
			AssertProp("term.stored", false).
			AssertProp("term.title", "").
			AssertProp("term.display", "Golang").
			AssertProp("term.count", 2).
			AssertProp("term.created_at", nil)
		super.Get("/cp/taxonomies/tags/rust").AssertNotFound()

		// Update, naming the version the page was read at.
		version := page.Prop[string]("live_version")
		visit.From("/cp/taxonomies/tags/go").
			PutBody("/cp/taxonomies/tags/go", "application/json", jsonBody(t, map[string]any{"version": version, "title": "Go language", "data": map[string]any{"summary": "Still simple."}})).
			AssertRedirect("/cp/taxonomies/tags/go")
		asInertia(super).Get("/cp/taxonomies/tags/go").
			AssertFlash("success", "Term saved.").
			AssertProp("term.title", "Go language").
			AssertProp("term.data.summary", "Still simple.")
		visit.From("/cp/taxonomies/tags/go").
			PutBody("/cp/taxonomies/tags/go", "application/json", jsonBody(t, map[string]any{"title": strings.Repeat("x", 201)})).
			AssertRedirectBackWithErrors("title").
			AssertInvalidMessage("title", "200 characters or fewer")

		// Rename: an invalid slug, then a taken one, then a merge.
		visit.From("/cp/taxonomies/tags/golang").
			PostBody("/cp/taxonomies/tags/golang/rename", "application/json", jsonBody(t, map[string]any{"slug": "Go Lang"})).
			AssertRedirectBackWithErrors("slug").
			AssertInvalidMessage("slug", `such as "go-lang"`)
		visit.From("/cp/taxonomies/tags/golang").
			PostBody("/cp/taxonomies/tags/golang/rename", "application/json", jsonBody(t, map[string]any{"slug": "go"})).
			AssertRedirectBackWithErrors("slug", "merge").
			AssertInvalidMessage("slug", "Choose Merge")
		asJSON(super).PostJSON("/cp/taxonomies/tags/golang/rename", map[string]any{"slug": "go"}).
			AssertUnprocessable().
			AssertInvalid("slug", "merge")
		visit.From("/cp/taxonomies/tags/golang").
			PostBody("/cp/taxonomies/tags/golang/rename", "application/json", jsonBody(t, map[string]any{"slug": "go", "merge": true})).
			AssertRedirect("/cp/taxonomies/tags/go")
		asInertia(super).Get("/cp/taxonomies/tags/go").
			AssertFlash("success", "Term merged; 2 entries changed.").
			AssertProp("term.title", "Go language").
			AssertProp("term.count", 2)
		if e, _ := s.cms.Entry(s.ctx(), first.ID); !reflect.DeepEqual(e.Data["topics"], []string{"go"}) {
			t.Errorf("first's topics after the merge = %#v", e.Data["topics"])
		}
		visit.From("/cp/taxonomies/tags/go").
			PostBody("/cp/taxonomies/tags/go/rename", "application/json", jsonBody(t, map[string]any{"slug": "go-lang"})).
			AssertRedirect("/cp/taxonomies/tags/go-lang")
		asInertia(super).Get("/cp/taxonomies/tags/go-lang").
			AssertFlash("success", "Term renamed; 2 entries changed.").
			AssertProp("term.title", "Go language")
		super.Get("/cp/taxonomies/tags/go").AssertNotFound()

		// Delete: removed from every entry, then back to the index.
		asInertia(super).WithoutRedirects().Delete("/cp/taxonomies/tags/go-lang").
			AssertStatus(http.StatusSeeOther).
			AssertRedirect("/cp/taxonomies/tags")
		asInertia(super).Get("/cp/taxonomies/tags").
			AssertFlash("success", `Term "Go language" deleted and removed from 2 entries.`).
			AssertProp("pagination.total", 0)
		if e, _ := s.cms.Entry(s.ctx(), about.ID); e.Data["topics"] != nil {
			t.Errorf("about's topics after the delete = %#v", e.Data["topics"])
		}
		super.Delete("/cp/taxonomies/tags/go-lang").AssertNotFound()
	})
}

func TestTermPagesAnswerForbidden(t *testing.T) {
	t.Parallel()
	s := taxonomyPanelSite(t)
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	s.tagged(t, "blog", "first", "", day, "go")

	writer := s.with("writer")
	for _, path := range []string{"/cp/taxonomies/tags", "/cp/taxonomies/tags/terms/create", "/cp/taxonomies/tags/go"} {
		asInertia(writer).Get(path).AssertForbidden().
			AssertInertia("Forbidden").
			AssertProp("permission", "view tags terms")
	}
	// A taxonomy the user may not view is forbidden, not missing, whether
	// it exists or not: its name tells nothing.
	asInertia(writer).Get("/cp/taxonomies/nope").AssertForbidden()

	reader := s.with("reader")
	asInertia(reader).Get("/cp/taxonomies/tags").AssertOK()
	asInertia(reader).Get("/cp/taxonomies/tags/terms/create").AssertForbidden().AssertProp("permission", "edit tags terms")
	asInertia(reader).PostJSON("/cp/taxonomies/tags", map[string]any{"slug": "zig"}).AssertForbidden().AssertProp("permission", "edit tags terms")
	asInertia(reader).PutJSON("/cp/taxonomies/tags/go", map[string]any{"title": "Go"}).AssertForbidden().AssertProp("permission", "edit tags terms")
	asInertia(reader).PostJSON("/cp/taxonomies/tags/go/rename", map[string]any{"slug": "golang"}).AssertForbidden().AssertProp("permission", "edit tags terms")
	asInertia(reader).Delete("/cp/taxonomies/tags/go").AssertForbidden().AssertProp("permission", "delete tags terms")
	asJSON(reader).Delete("/cp/taxonomies/tags/go").AssertForbidden().
		AssertExactJSON(map[string]any{
			"message":    `You don't have permission to do that: it needs the "delete tags terms" permission. Ask an administrator if you need it.`,
			"code":       "forbidden",
			"permission": "delete tags terms",
		})
	if n, _ := s.cms.TermUsage(s.ctx(), "tags", "go"); n != 1 {
		t.Errorf("a refused delete changed the entries: %d use go", n)
	}
	// Delete implies view; pruner may not edit.
	asInertia(s.with("pruner")).PutJSON("/cp/taxonomies/tags/go", map[string]any{"title": "Go"}).AssertForbidden().AssertProp("permission", "edit tags terms")
	// Deleting a used term removes it from the entries, so it needs the right to save them.
	asInertia(s.with("pruner")).Delete("/cp/taxonomies/tags/go").AssertForbidden().AssertProp("permission", "view blog entries")
	asInertia(s.with("cleaner")).WithoutRedirects().Delete("/cp/taxonomies/tags/go").AssertStatus(http.StatusSeeOther)
}

func TestTheTermSearchEndpoint(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyPanelSite(t, driver...)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		s.tagged(t, "blog", "first", "", day, "go", "laravel-go", "cms")
		s.tagged(t, "blog", "second", content.StatusDraft, day, "go", "laravel-go")
		s.tagged(t, "pages", "about", "", time.Time{}, "go")
		if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "zig", Title: "Zig lang"}); err != nil {
			t.Fatal(err)
		}
		api := asJSON(s.with("super"))

		// The most used first, then by title.
		api.Get("/cp/taxonomies/tags/terms/search").AssertOK().
			AssertExactJSON(map[string]any{
				"terms": []map[string]any{
					{"slug": "go", "title": "Go", "count": 3},
					{"slug": "laravel-go", "title": "Laravel Go", "count": 2},
					{"slug": "cms", "title": "Cms", "count": 1},
					{"slug": "zig", "title": "Zig lang", "count": 0},
				},
				"has_more": false,
			})
		api.Get("/cp/taxonomies/tags/terms/search?q=go&limit=1").AssertOK().
			AssertJSONCount("terms", 1).
			AssertJSONPath("terms.0.slug", "go").
			AssertJSONPath("has_more", true)
		api.Get("/cp/taxonomies/tags/terms/search?q=LANG").AssertJSONCount("terms", 1).AssertJSONPath("terms.0.slug", "zig")
		api.Get("/cp/taxonomies/tags/terms/search?limit=0").AssertUnprocessable().
			AssertJSONPath("code", "invalid_arguments").
			AssertJSONPath("errors.limit.0", `limit must be a whole number from 1 to 50; got "0".`)
		api.Get("/cp/taxonomies/nope/terms/search").AssertNotFound().AssertJSONPath("code", "taxonomy_not_found")
		asJSON(s.with("writer")).Get("/cp/taxonomies/tags/terms/search").AssertForbidden().
			AssertJSONPath("code", "forbidden").
			AssertJSONPath("permission", "view tags terms")
		// A term slugged like a route segment is still a term.
		s.tagged(t, "blog", "third", "", day, "terms", "search", "create")
		asInertia(s.with("super")).Get("/cp/taxonomies/tags/terms").AssertOK().AssertProp("term.slug", "terms")
		asInertia(s.with("super")).Get("/cp/taxonomies/tags/search").AssertOK().AssertProp("term.slug", "search")
		asInertia(s.with("super")).Get("/cp/taxonomies/tags/create").AssertOK().AssertProp("term.slug", "create")
	})
}

func TestTheEntryEditPageSendsTermOptions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyPanelSite(t, driver...)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go language"}); err != nil {
			t.Fatal(err)
		}
		post := s.tagged(t, "blog", "first", "", day, "go", "laravel-go")

		asInertia(s.with("super")).Get("/cp/collections/blog/"+post.ID).AssertOK().
			AssertProp("options.terms.topics", map[string]any{
				"taxonomy": map[string]any{"handle": "tags", "title": "Tags", "access": "ok"},
				"selected": map[string]any{
					"go":         map[string]any{"slug": "go", "title": "Go language", "stored": true},
					"laravel-go": map[string]any{"slug": "laravel-go", "title": "Laravel Go", "stored": false},
				},
			}).
			AssertProp("blueprint.fields.12.type", "terms").
			AssertProp("blueprint.fields.12.config.taxonomy", "tags").
			AssertProp("entry.data.topics", []string{"go", "laravel-go"})
		// A user who may not view the terms sees the slugs made readable.
		page := asInertia(s.with("writer")).Get("/cp/collections/blog/"+post.ID).AssertOK().
			AssertProp("options.terms.topics.taxonomy.access", "forbidden").
			AssertProp("options.terms.topics.selected.go.title", "Go")
		asInertia(s.with("writer")).Get("/cp/collections/blog/create").AssertOK().
			AssertProp("options.terms.topics.selected", map[string]any{})

		// Typing a new term into an entry needs no term permission.
		asInertia(s.with("writer")).WithoutRedirects().From("/cp/collections/blog/"+post.ID).
			PutBody("/cp/collections/blog/"+post.ID, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("first", "published", "2024-05-01", map[string]any{"title": "First", "topics": []any{"go", "Brand New"}})))).
			AssertRedirect("/cp/collections/blog/" + post.ID)
		if e, _ := s.cms.Entry(s.ctx(), post.ID); !reflect.DeepEqual(e.Data["topics"], []string{"go", "brand-new"}) {
			t.Errorf("topics = %#v", e.Data["topics"])
		}
		// An invalid terms value is worded for people.
		page = asInertia(s.with("writer")).Get("/cp/collections/blog/" + post.ID).AssertOK()
		asInertia(s.with("writer")).WithoutRedirects().From("/cp/collections/blog/"+post.ID).
			PutBody("/cp/collections/blog/"+post.ID, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("first", "published", "2024-05-01", map[string]any{"title": "First", "topics": []any{"!!"}})))).
			AssertRedirectBackWithErrors("data.topics").
			AssertInvalidMessage("data.topics", "Each term needs a letter or digit")
	})
}
