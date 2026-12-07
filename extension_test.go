package skriveri_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// The extension seam's tests use fake extensions: fakeRoles is an
// Authorizer that grants abilities by name, as the tests list them, to
// the roles a context carries. It is not Skriveri Pro's roles: it knows
// nothing of roles.yaml, and exists to show that every call site asks.

// fakeRoles maps a role to the abilities it grants, written as
// Ability.String() writes them ("edit blog entries"), or without the
// handle for every one of a kind ("view entries"). The role "super", and
// the ability "super", grant everything, and any ability of a kind but
// view grants view as well.
type fakeRoles map[string][]string

// fakeRolesKey is the context key of the roles fakeRoles checks.
type fakeRolesKey struct{}

// withRoles returns ctx carrying roles, which fakeRoles then limits.
func withRoles(ctx context.Context, roles ...string) context.Context {
	return context.WithValue(ctx, fakeRolesKey{}, roles)
}

func (fakeRoles) ExtensionName() string { return "fake-roles" }

// Authorize implements skriveri.Authorizer.
func (f fakeRoles) Authorize(ctx context.Context, a skriveri.Ability) error {
	roles, ok := ctx.Value(fakeRolesKey{}).([]string)
	if !ok {
		return nil
	}
	for _, r := range roles {
		if r == "super" {
			return nil
		}
		for _, p := range f[r] {
			if f.grants(p, a) {
				return nil
			}
		}
	}
	ferr := &skriveri.ForbiddenError{Permission: a.String(), Action: a.Action}
	switch a.Kind {
	case skriveri.AbilityEntries:
		ferr.Collection = a.Handle
	case skriveri.AbilityTerms:
		ferr.Taxonomy = a.Handle
	}

	return ferr
}

// grants reports whether a granted permission p covers a.
func (fakeRoles) grants(p string, a skriveri.Ability) bool {
	if p == "super" || p == a.String() || p == (skriveri.Ability{Action: a.Action, Kind: a.Kind}).String() {
		return true
	}
	if a.Action != "view" {
		return false
	}
	for _, action := range []string{"create", "edit", "delete", "publish", "upload"} {
		b := skriveri.Ability{Action: action, Kind: a.Kind, Handle: a.Handle}
		if p == b.String() || p == (skriveri.Ability{Action: action, Kind: a.Kind}).String() {
			return true
		}
	}

	return a.Kind == skriveri.AbilityAssets && p == "manage asset folders"
}

// PanelMiddleware implements skriveri.PanelMiddleware: the panel's user,
// when Config.User describes one, holds the roles the X-Roles header
// lists.
func (fakeRoles) PanelMiddleware() []web.Middleware {
	return []web.Middleware{web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		if _, ok := skriveri.ActorFrom(r); !ok {
			return next(r)
		}
		var roles []string
		if h := r.Header.Get("X-Roles"); h != "" {
			roles = strings.Split(h, ",")
		}

		return next(r.WithContext(withRoles(r, roles...)))
	})}
}

// fakeExtension installs fakeRoles: as an Authorizer, as panel middleware
// that gives the panel's user the roles the X-Roles header lists, and as
// an MCPExtender that gives MCP calls the role FAKE_MCP_ROLE names. It is
// a package too, listed after the CMS, to read that variable.
type fakeExtension struct {
	roles   fakeRoles
	mcpRole string
}

func (*fakeExtension) ExtensionName() string { return "fake-roles" }

// Register reads FAKE_MCP_ROLE.
func (f *fakeExtension) Register(app *laravel.Registrar) error {
	f.mcpRole = app.Env().String("FAKE_MCP_ROLE", "")

	return nil
}

// Authorize implements skriveri.Authorizer.
func (f *fakeExtension) Authorize(ctx context.Context, a skriveri.Ability) error {
	return f.roles.Authorize(ctx, a)
}

// PanelMiddleware implements skriveri.PanelMiddleware.
func (f *fakeExtension) PanelMiddleware() []web.Middleware {
	return f.roles.PanelMiddleware()
}

// MCPContext implements skriveri.MCPExtender.
func (f *fakeExtension) MCPContext(ctx context.Context) context.Context {
	if f.mcpRole == "" {
		return ctx
	}

	return withRoles(ctx, f.mcpRole)
}

// MCPExtension implements skriveri.MCPExtender: it adds nothing.
func (f *fakeExtension) MCPExtension(context.Context) mcp.Extension {
	return mcp.Extension{}
}

// newExtendedCMS is newCMS with extensions installed; fakeRoles are
// installed as a fakeExtension.
func newExtendedCMS(t testing.TB, dir string, exts []skriveri.Extension, configure func(cfg *skriveri.Config), with ...laraveltest.Option) (*laraveltest.Client, *skriveri.CMS) {
	t.Helper()

	return newCMSWith(t, dir, configure, func(cms *skriveri.CMS) []laravel.Package {
		var pkgs []laravel.Package
		for _, x := range exts {
			if f, ok := x.(fakeRoles); ok {
				fx := &fakeExtension{roles: f}
				x = fx
				pkgs = append(pkgs, fx)
			}
			cms.Extend(x)
		}

		return pkgs
	}, with...)
}

// testRoles are the roles of the seam's tests.
var testRoles = fakeRoles{
	"editor":    {"view entries", "create blog entries", "edit blog entries", "view assets", "upload assets"},
	"publisher": {"create blog entries", "edit blog entries", "publish blog entries"},
	"reader":    {"view pages entries"},
	"cleaner":   {"delete blog entries", "delete assets", "manage asset folders", "view problems"},
	"admin":     {"super"},
	"only":      {"publish blog entries"},
}

// rolesSite is an asset site with testRoles installed.
func rolesSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()

	return assetSiteWith(t, []skriveri.Extension{testRoles}, with...)
}

// as returns a context of the site's application acting for a user with
// the roles.
func (s *site) as(roles ...string) context.Context {
	return skriveri.WithActor(withRoles(s.ctx(), roles...), skriveri.Actor{ID: "u1"})
}

// wantForbidden fails the test unless err is a *ForbiddenError for the
// permission.
func wantForbidden(t *testing.T, what string, err error, permission string) {
	t.Helper()
	var ferr *skriveri.ForbiddenError
	if !errors.As(err, &ferr) {
		t.Errorf("%s: got %v, want forbidden (%s)", what, err, permission)
		return
	}
	if ferr.Permission != permission {
		t.Errorf("%s: forbidden for %q, want %q", what, ferr.Permission, permission)
	}
	if !strings.Contains(err.Error(), `you need the "`+permission+`" permission`) {
		t.Errorf("%s: the message doesn't name the permission: %v", what, err)
	}
}

func wantAllowed(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("%s: %v", what, err)
	}
}

func TestActorFromReadsWhatWithActorAdds(t *testing.T) {
	t.Parallel()
	if _, ok := skriveri.ActorFrom(context.Background()); ok {
		t.Fatal("a bare context carries an actor")
	}
	u := skriveri.User{ID: "7", Name: "Ada"}
	a, ok := skriveri.ActorFrom(skriveri.WithActor(context.Background(), skriveri.Actor(u)))
	if !ok || a.ID != "7" || a.Name != "Ada" {
		t.Fatalf("got %+v, %v", a, ok)
	}
}

// Without an Authorizer, nothing is restricted, whoever acts.
func TestWithoutAnAuthorizerNothingIsRestricted(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	e := s.post(t, "hello", "Hello", content.StatusPublished)
	ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "u1"})

	cols, err := s.cms.Collections(ctx)
	if err != nil || len(cols) != 2 {
		t.Fatalf("collections: %v, %v", cols, err)
	}
	if _, err := s.cms.SaveEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	if !s.cms.Can(ctx, skriveri.Ability{Action: "create", Kind: skriveri.AbilityCollections}) {
		t.Fatal("Can is false without an authorizer")
	}
	if err := s.cms.DeleteEntry(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.cms.CreateCollection(ctx, &content.Collection{Handle: "news"}, &content.Blueprint{Handle: "news"}); err != nil {
		t.Fatal(err)
	}
	if err := s.cms.Authorize(ctx, skriveri.Ability{Action: "view", Kind: skriveri.AbilityProblems}); err != nil {
		t.Fatalf("Authorize view problems without an authorizer: %v", err)
	}
}

// Without an actor, an installed Authorizer still decides: the fake
// allows a context without roles everything, as Pro's roles allow a
// context without an actor everything.
func TestTheServiceAsksTheAuthorizer(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := rolesSite(t, driver...)
		post := s.post(t, "hello", "Hello", content.StatusDraft)
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		cms := s.cms

		// reader may view pages and nothing else.
		reader := s.as("reader")
		cols, err := cms.Collections(reader)
		if err != nil || len(cols) != 1 || cols[0].Handle != "pages" {
			t.Fatalf("reader's collections: %v, %v", cols, err)
		}
		_, err = cms.Collection(reader, "blog")
		wantForbidden(t, "Collection", err, "view blog entries")
		_, err = cms.Blueprint(reader, "blog")
		wantForbidden(t, "Blueprint", err, "view blog entries")
		_, err = cms.Schema(reader, "blog")
		wantForbidden(t, "Schema", err, "view blog entries")
		_, err = cms.DefaultQuery(reader, "blog")
		wantForbidden(t, "DefaultQuery", err, "view blog entries")
		_, err = cms.Entries(reader, content.NewQuery("blog"))
		wantForbidden(t, "Entries", err, "view blog entries")
		_, err = cms.CountEntries(reader, content.NewQuery("blog"))
		wantForbidden(t, "CountEntries", err, "view blog entries")
		_, _, err = cms.SearchEntries(reader, content.NewQuery("blog"), "")
		wantForbidden(t, "SearchEntries", err, "view blog entries")
		_, _, err = cms.SearchEntries(reader, content.NewQuery("blog"), "hello")
		wantForbidden(t, "SearchEntries with text", err, "view blog entries")
		_, err = cms.Entry(reader, post.ID)
		wantForbidden(t, "Entry", err, "view blog entries")
		_, err = cms.EntryBySlug(reader, "blog", "hello")
		wantForbidden(t, "EntryBySlug", err, "view blog entries")
		_, err = cms.SaveEntry(reader, &content.Entry{Collection: "pages", Slug: "new", Status: content.StatusDraft, Data: map[string]any{"title": "New"}})
		wantForbidden(t, "SaveEntry create", err, "create pages entries")
		wantForbidden(t, "ValidateEntry", cms.ValidateEntry(reader, page), "edit pages entries")
		wantForbidden(t, "DeleteEntry", cms.DeleteEntry(reader, page.ID), "delete pages entries")
		wantForbidden(t, "CreateCollection", cms.CreateCollection(reader, &content.Collection{Handle: "news"}, &content.Blueprint{Handle: "news"}), "create collections")
		if got := cms.Problems(reader); got != nil {
			t.Errorf("reader sees problems: %v", got)
		}
		wantForbidden(t, "Authorize view problems", cms.Authorize(reader, skriveri.Ability{Action: "view", Kind: skriveri.AbilityProblems}), "view problems")

		// What reader may do still works.
		_, err = cms.Entry(reader, page.ID)
		wantAllowed(t, "Entry of pages", err)
		n, err := cms.CountEntries(reader, content.NewQuery("pages"))
		if err != nil || n != 1 {
			t.Errorf("CountEntries pages: %d, %v", n, err)
		}

		// cleaner may delete blog entries.
		cleaner := s.as("cleaner")
		_, err = cms.Entry(cleaner, post.ID)
		wantAllowed(t, "cleaner views", err)
		wantForbidden(t, "cleaner deletes a page", cms.DeleteEntry(cleaner, page.ID), "delete pages entries")
		wantAllowed(t, "cleaner deletes", cms.DeleteEntry(cleaner, post.ID))
		wantAllowed(t, "cleaner views problems", cms.Authorize(cleaner, skriveri.Ability{Action: "view", Kind: skriveri.AbilityProblems}))

		// An admin does everything.
		admin := s.as("admin")
		if cols, err := cms.Collections(admin); err != nil || len(cols) != 2 {
			t.Errorf("admin: collections %v, %v", cols, err)
		}
		_, err = cms.SaveEntry(admin, page)
		wantAllowed(t, "admin saves", err)

		// No roles allow nothing.
		cols, err = cms.Collections(s.as())
		if err != nil || len(cols) != 0 {
			t.Errorf("collections %v, %v", cols, err)
		}
	})
}

// The publish rule: creating asks create, changing asks edit, and either
// asks publish as well when the entry is published before or after.
func TestThePublishRule(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := rolesSite(t, driver...)
		cms := s.cms
		editor, publisher := s.as("editor"), s.as("publisher")
		entry := func(slug string, st content.Status) *content.Entry {
			return &content.Entry{Collection: "blog", Slug: slug, Status: st, Data: map[string]any{"title": "T " + slug}}
		}

		draft, err := cms.SaveEntry(editor, entry("draft", content.StatusDraft))
		if err != nil {
			t.Fatal(err)
		}
		draft.Data["title"] = "Changed"
		_, err = cms.SaveEntry(editor, draft)
		wantAllowed(t, "editor changes a draft", err)

		_, err = cms.SaveEntry(editor, entry("live", content.StatusPublished))
		wantForbidden(t, "editor creates a published entry", err, "publish blog entries")
		_, err = cms.SaveEntry(editor, entry("default", ""))
		wantForbidden(t, "editor creates an entry without a status (published)", err, "publish blog entries")
		draft.Status = content.StatusPublished
		_, err = cms.SaveEntry(editor, draft)
		wantForbidden(t, "editor publishes a draft", err, "publish blog entries")
		wantForbidden(t, "editor validates publishing a draft", cms.ValidateEntry(editor, draft), "publish blog entries")

		live := s.post(t, "live", "Live", content.StatusPublished)
		live.Data["title"] = "Edited"
		_, err = cms.SaveEntry(editor, live)
		wantForbidden(t, "editor changes a published entry", err, "publish blog entries")
		live.Status = content.StatusDraft
		_, err = cms.SaveEntry(editor, live)
		wantForbidden(t, "editor unpublishes", err, "publish blog entries")

		_, err = cms.SaveEntry(editor, &content.Entry{Collection: "blog", Slug: "Bad Slug!", Status: content.StatusPublished})
		wantForbidden(t, "an invalid published entry", err, "publish blog entries")

		_, err = cms.SaveEntry(publisher, entry("published", content.StatusPublished))
		wantAllowed(t, "publisher creates published", err)
		_, err = cms.SaveEntry(publisher, live)
		wantAllowed(t, "publisher unpublishes", err)
		live.Status = content.StatusPublished
		_, err = cms.SaveEntry(publisher, live)
		wantAllowed(t, "publisher publishes", err)

		_, err = cms.SaveEntry(s.as("only"), live)
		wantForbidden(t, "publish without edit", err, "edit blog entries")
		_, err = cms.SaveEntry(s.as("only"), entry("new", content.StatusDraft))
		wantForbidden(t, "publish without create", err, "create blog entries")
	})
}

func TestTheAssetServiceAsksTheAuthorizer(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	cms := s.cms
	if _, err := cms.StoreAsset(s.ctx(), "images", "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	upload := func(ctx context.Context, dir string) error {
		_, err := cms.StoreAsset(ctx, dir, "b.txt", strings.NewReader("b"))
		return err
	}

	reader := s.as("reader")
	_, err := cms.Assets(reader, "")
	wantForbidden(t, "Assets", err, "view assets")
	_, err = cms.Asset(reader, "images/a.txt")
	wantForbidden(t, "Asset", err, "view assets")
	_, err = cms.LookupAssets(reader, []string{"images/a.txt"})
	wantForbidden(t, "LookupAssets", err, "view assets")
	_, err = cms.AssetReferences(reader, "images/a.txt")
	wantForbidden(t, "AssetReferences", err, "view assets")
	wantForbidden(t, "StoreAsset", upload(reader, "images"), "upload assets")
	_, err = cms.StoreAssets(reader, "", []skriveri.AssetUpload{{Name: "c.txt", Content: strings.NewReader("c")}})
	wantForbidden(t, "StoreAssets", err, "upload assets")
	_, err = cms.CreateAssetFolder(reader, "", "docs")
	wantForbidden(t, "CreateAssetFolder", err, "manage asset folders")
	wantForbidden(t, "DeleteAsset", cms.DeleteAsset(reader, "images/a.txt"), "delete assets")
	wantForbidden(t, "DeleteAssetFolder", cms.DeleteAssetFolder(reader, "images"), "manage asset folders")
	if _, err := cms.AssetURL(reader, "images/a.txt"); err != nil {
		t.Errorf("AssetURL: %v", err)
	}

	editor := s.as("editor")
	_, err = cms.Assets(editor, "images")
	wantAllowed(t, "editor lists", err)
	wantAllowed(t, "editor uploads", upload(editor, "images"))
	wantAllowed(t, "editor uploads to the root", upload(editor, ""))
	wantForbidden(t, "editor uploads into a new folder", upload(editor, "new"), "manage asset folders")
	wantForbidden(t, "editor deletes", cms.DeleteAsset(editor, "images/b.txt"), "delete assets")

	cleaner := s.as("cleaner")
	_, err = cms.Assets(cleaner, "")
	wantAllowed(t, "cleaner lists", err)
	wantForbidden(t, "cleaner uploads", upload(cleaner, "images"), "upload assets")
	_, err = cms.CreateAssetFolder(cleaner, "", "docs")
	wantAllowed(t, "cleaner creates a folder", err)
	wantAllowed(t, "cleaner deletes", cms.DeleteAsset(cleaner, "images/b.txt"))
	wantAllowed(t, "cleaner deletes a folder", cms.DeleteAssetFolder(cleaner, "docs"))
}
