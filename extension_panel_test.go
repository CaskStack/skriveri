package skriveri_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// panelSite is a site with Config.User and the fake roles of the seam's
// tests, which read the user's roles from the X-Roles header, as a
// comma-separated list, or "super" for a user who may do everything.
func panelSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	exts := []skriveri.Extension{testRoles}
	client, cms := newExtendedCMS(t, dir, exts, func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1", Name: "Ada Lovelace", Email: "ada@example.com"}, nil
		}
	}, append([]laraveltest.Option{local, laraveltest.FakeDisk("public")}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// with returns a client whose requests are a user's with the roles.
func (s *site) with(roles string) *laraveltest.Client {
	return s.Client.WithHeader("X-Roles", roles)
}

func TestThePanelSharesTheUserAndWhatTheyCanDo(t *testing.T) {
	t.Parallel()
	s := panelSite(t)

	s.with("editor").Get("/cp").
		AssertOK().
		AssertProp("user", map[string]any{"id": "u1", "name": "Ada Lovelace", "email": "ada@example.com"}).
		AssertProp("nav.collections", []map[string]string{{"handle": "blog", "title": "Blog"}, {"handle": "pages", "title": "Pages"}}).
		AssertProp("can", map[string]any{
			"collections": map[string]any{
				"blog":  map[string]bool{"view": true, "create": true, "edit": true, "delete": false, "publish": false},
				"pages": map[string]bool{"view": true, "create": false, "edit": false, "delete": false, "publish": false},
			},
			"assets":     map[string]bool{"view": true, "upload": true, "delete": false, "folders": false},
			"problems":   false,
			"taxonomies": map[string]any{},
			"globals":    map[string]any{},
			"forms":      map[string]any{"create": false, "forms": map[string]any{}},
		})

	// nav lists only the collections the user may view.
	s.with("reader").Get("/cp").
		AssertOK().
		AssertProp("nav.collections", []map[string]string{{"handle": "pages", "title": "Pages"}}).
		AssertProp("collections.0.handle", "pages").
		AssertPropMissing("collections.1").
		AssertPropMissing("can.collections.blog").
		AssertProp("can.assets.view", false)

	s.with("super").Get("/cp").
		AssertOK().
		AssertProp("can.collections.blog.publish", true).
		AssertProp("can.assets.folders", true).
		AssertProp("can.problems", true)
}

// Without an Authorizer, everyone let in may do everything, and there is
// no can prop.
func TestWithoutAnAuthorizerThePanelIsUnrestricted(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	s.ActingAs(&user{ID: 7}).Get("/cp").
		AssertOK().
		AssertProp("user", map[string]any{"id": "7"}).
		AssertPropMissing("can").
		AssertProp("nav.collections.1.handle", "pages")
	s.PostJSON("/cp/collections/blog", payload("hello", "published", nil, map[string]any{"title": "Hello"})).AssertOK()
}

func TestTheDashboardShowsProblemsOnlyToThoseAllowed(t *testing.T) {
	t.Parallel()
	s := panelSite(t)
	writeFile(t, s.dir, "collections/pages/Bad Name.md", "---\ntitle: x\n---\n")
	reloadStore(t, s)

	s.with("editor").Get("/cp").AssertOK().AssertProp("problems", []any{})
	s.with("cleaner").Get("/cp").AssertOK().AssertProp("problems.0.path", s.dir+"/collections/pages/Bad Name.md")
}

func TestPanelPagesAnswerForbidden(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := panelSite(t, driver...)
		post := s.post(t, "hello", "Hello", content.StatusPublished)
		draft := s.post(t, "draft", "Draft", content.StatusDraft)
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		reader := s.with("reader")

		// Pages: the Forbidden page, for a full visit and an Inertia visit.
		for _, path := range []string{"/cp/collections/blog", "/cp/collections/blog/create", "/cp/collections/blog/" + post.ID, "/cp/assets"} {
			reader.Get(path).AssertForbidden().AssertInertia("Forbidden")
			asInertia(reader).Get(path).
				AssertForbidden().
				AssertInertia("Forbidden").
				AssertProp("code", "forbidden").
				AssertProp("status", 403).
				AssertProp("nav.collections.0.handle", "pages")
		}
		asInertia(reader).Get("/cp/collections/blog").AssertProp("permission", "view blog entries").
			AssertProp("message", `You don't have permission to do that: it needs the "view blog entries" permission. Ask an administrator if you need it.`)
		asInertia(reader).Get("/cp/assets").AssertProp("permission", "view assets")
		// reader may view pages, but not create them.
		asInertia(reader).Get("/cp/collections/pages/" + page.ID).AssertOK()
		asInertia(reader).Get("/cp/collections/pages/create").AssertForbidden().AssertProp("permission", "create pages entries")
		// An entry of a hidden collection under a visible one's route is
		// not found.
		reader.Get("/cp/collections/pages/" + post.ID).AssertNotFound()

		// Saves and deletes.
		editor := s.with("editor")
		asInertia(editor).PutJSON("/cp/collections/blog/"+post.ID, payload("hello", "published", nil, map[string]any{"title": "Changed"})).
			AssertForbidden().AssertInertia("Forbidden").AssertProp("permission", "publish blog entries")
		asInertia(editor).PostJSON("/cp/collections/blog", payload("new", "published", nil, map[string]any{"title": "New"})).
			AssertForbidden().AssertProp("permission", "publish blog entries")
		asInertia(editor).Delete("/cp/collections/blog/"+draft.ID).
			AssertForbidden().AssertProp("permission", "delete blog entries")
		asInertia(reader).PutJSON("/cp/collections/pages/"+page.ID, payload("about", "published", nil, map[string]any{"title": "About"})).
			AssertForbidden().AssertProp("permission", "edit pages entries")
		// A JSON client gets JSON.
		asJSON(editor).PutJSON("/cp/collections/blog/"+post.ID, payload("hello", "published", nil, map[string]any{"title": "Changed"})).
			AssertForbidden().
			AssertJSON(map[string]any{
				"message":    `You don't have permission to do that: it needs the "publish blog entries" permission. Ask an administrator if you need it.`,
				"code":       "forbidden",
				"permission": "publish blog entries",
			})
		asJSON(editor).Delete("/cp/collections/blog/"+draft.ID).AssertForbidden().AssertJSONPath("code", "forbidden")

		// Nothing changed.
		if e, _ := s.cms.Entry(s.ctx(), post.ID); e.Data["title"] != "Hello" {
			t.Errorf("the published entry changed: %v", e.Data)
		}
		if _, err := s.cms.Entry(s.ctx(), draft.ID); err != nil {
			t.Errorf("the draft is gone: %v", err)
		}

		// What the editor may do works: drafts.
		asInertia(editor).PutJSON("/cp/collections/blog/"+draft.ID, versioned(skriveri.EntryVersion(draft), payload("draft", "draft", nil, map[string]any{"title": "Better draft"}))).
			AssertOK()
		asInertia(editor).PostJSON("/cp/collections/blog", payload("another", "draft", nil, map[string]any{"title": "Another"})).
			AssertOK()
		if e, _ := s.cms.Entry(s.ctx(), draft.ID); e.Data["title"] != "Better draft" {
			t.Errorf("the draft didn't change: %v", e.Data)
		}
		s.with("publisher").PutJSON("/cp/collections/blog/"+post.ID, versioned(skriveri.EntryVersion(post), payload("hello", "draft", nil, map[string]any{"title": "Hello"}))).AssertOK()
		s.with("cleaner").Delete("/cp/collections/blog/" + draft.ID).AssertOK()
	})
}

func TestAssetEndpointsAnswerForbidden(t *testing.T) {
	t.Parallel()
	s := panelSite(t)
	if _, err := s.cms.StoreAsset(s.ctx(), "images", "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	reader, editor := asJSON(s.with("reader")), asJSON(s.with("editor"))
	for _, tc := range []struct {
		name       string
		do         func() *webtest.Response
		permission string
	}{
		{"browse", func() *webtest.Response { return reader.Get("/cp/assets/browse") }, "view assets"},
		{"lookup", func() *webtest.Response { return reader.Get("/cp/assets/lookup?path=images/a.txt") }, "view assets"},
		{"references", func() *webtest.Response { return reader.Get("/cp/assets/references?path=images/a.txt") }, "view assets"},
		{"upload", func() *webtest.Response {
			return reader.Upload("/cp/assets", url.Values{"dir": {"images"}}, file("b.txt", "b"))
		}, "upload assets"},
		{"upload into a new folder", func() *webtest.Response {
			return editor.Upload("/cp/assets", url.Values{"dir": {"fresh"}}, file("b.txt", "b"))
		}, "manage asset folders"},
		{"create folder", func() *webtest.Response {
			return editor.PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": "docs"})
		}, "manage asset folders"},
		{"delete", func() *webtest.Response { return editor.Delete("/cp/assets?path=images/a.txt") }, "delete assets"},
		{"delete folder", func() *webtest.Response { return editor.Delete("/cp/assets/folders?path=images") }, "manage asset folders"},
	} {
		tc.do().AssertForbidden().
			AssertJSONPath("code", "forbidden").
			AssertJSONPath("permission", tc.permission)
	}
	s.Disk("public").AssertExists("assets/images/a.txt").AssertMissing("assets/images/b.txt").AssertMissing("assets/fresh")

	editor.Upload("/cp/assets", url.Values{"dir": {"images"}}, file("b.txt", "b")).AssertCreated()
	editor.Get("/cp/assets/browse?dir=images").AssertOK().AssertJSONCount("assets", 2)
	asJSON(s.with("cleaner")).Delete("/cp/assets?path=images/b.txt").AssertOK()
}

var errTest = errors.New("the user service is down")

// An error from Config.User fails the request.
func TestAnErrorFromConfigUserIsAServerError(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, func(cfg *skriveri.Config) {
		cfg.User = func(*web.Request) (skriveri.User, error) { return skriveri.User{}, errTest }
	}, local)

	client.Get("/cp").AssertInternalServerError().AssertReported(errTest)
}
