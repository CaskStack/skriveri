package skriveri_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// testRoles is the roles.yaml of the role tests.
const testRoles = `editor:
  title: Editor
  permissions:
    - view entries
    - create blog entries
    - edit blog entries
    - view assets
    - upload assets
publisher:
  title: Publisher
  permissions: [create blog entries, edit blog entries, publish blog entries]
reader:
  permissions: [view pages entries]
cleaner:
  permissions: [delete blog entries, delete assets, manage asset folders, view problems]
admin:
  title: Admin
  permissions: [super]
`

// rolesSite is a site with the test roles in its roles.yaml.
func rolesSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	s := assetSite(t, with...)
	writeFile(t, s.dir, "roles.yaml", testRoles)

	return s
}

// as returns a context of the site's application acting for a user with
// the roles.
func (s *site) as(roles ...string) context.Context {
	return skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "u1", Roles: roles})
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
	u := skriveri.User{ID: "7", Name: "Ada", Roles: []string{"editor"}}
	a, ok := skriveri.ActorFrom(skriveri.WithActor(context.Background(), skriveri.Actor(u)))
	if !ok || a.ID != "7" || a.Name != "Ada" || a.Roles[0] != "editor" {
		t.Fatalf("got %+v, %v", a, ok)
	}
}

// Without an actor, as in console commands and application code, nothing
// is restricted, even with roles defined.
func TestWithoutAnActorNothingIsRestricted(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	e := s.post(t, "hello", "Hello", content.StatusPublished)
	ctx := s.ctx()

	cols, err := s.cms.Collections(ctx)
	if err != nil || len(cols) != 2 {
		t.Fatalf("collections: %v, %v", cols, err)
	}
	if _, err := s.cms.SaveEntry(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := s.cms.Allow(ctx, "super"); err != nil {
		t.Fatal(err)
	}
	if err := s.cms.DeleteEntry(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.cms.CreateCollection(ctx, &content.Collection{Handle: "news"}, &content.Blueprint{Handle: "news"}); err != nil {
		t.Fatal(err)
	}
}

func TestTheServiceChecksEntryPermissions(t *testing.T) {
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
		wantForbidden(t, "CreateCollection", cms.CreateCollection(reader, &content.Collection{Handle: "news"}, &content.Blueprint{Handle: "news"}), "super")
		if got := cms.Problems(reader); got != nil {
			t.Errorf("reader sees problems: %v", got)
		}
		wantForbidden(t, "Allow view problems", cms.Allow(reader, "view problems"), "view problems")

		// What reader may do still works.
		_, err = cms.Entry(reader, page.ID)
		wantAllowed(t, "Entry of pages", err)
		n, err := cms.CountEntries(reader, content.NewQuery("pages"))
		if err != nil || n != 1 {
			t.Errorf("CountEntries pages: %d, %v", n, err)
		}
		_, err = cms.Schema(reader, "pages")
		wantAllowed(t, "Schema pages", err)

		// cleaner may delete blog entries, which implies viewing them.
		cleaner := s.as("cleaner")
		_, err = cms.Entry(cleaner, post.ID)
		wantAllowed(t, "cleaner views", err)
		wantForbidden(t, "cleaner deletes a page", cms.DeleteEntry(cleaner, page.ID), "delete pages entries")
		wantAllowed(t, "cleaner deletes", cms.DeleteEntry(cleaner, post.ID))
		if cms.Problems(cleaner) == nil {
			// The site has none, but the slice says the call was allowed.
			wantAllowed(t, "cleaner views problems", cms.Allow(cleaner, "view problems"))
		}

		// Super and an admin role do everything.
		for name, ctx := range map[string]context.Context{
			"Super":      skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "root", Super: true}),
			"admin role": s.as("admin"),
		} {
			cols, err := cms.Collections(ctx)
			if err != nil || len(cols) != 2 {
				t.Errorf("%s: collections %v, %v", name, cols, err)
			}
			_, err = cms.SaveEntry(ctx, page)
			wantAllowed(t, name+" saves", err)
		}

		// No roles, or a role that isn't defined, allow nothing.
		for _, ctx := range []context.Context{s.as(), s.as("ghost")} {
			cols, err := cms.Collections(ctx)
			if err != nil || len(cols) != 0 {
				t.Errorf("collections %v, %v", cols, err)
			}
			_, err = cms.Entry(ctx, page.ID)
			wantForbidden(t, "no roles", err, "view pages entries")
		}
		// Roles add up.
		both := s.as("reader", "cleaner")
		if cols, _ := cms.Collections(both); len(cols) != 2 {
			t.Errorf("reader and cleaner see %d collections", len(cols))
		}
	})
}

// The publish rule: creating needs create, changing needs edit, and either
// needs publish as well when the entry is published before or after.
func TestThePublishRule(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := rolesSite(t, driver...)
		cms := s.cms
		editor, publisher := s.as("editor"), s.as("publisher")
		entry := func(slug string, st content.Status) *content.Entry {
			return &content.Entry{Collection: "blog", Slug: slug, Status: st, Data: map[string]any{"title": "T " + slug}}
		}

		// Drafts: create and edit.
		draft, err := cms.SaveEntry(editor, entry("draft", content.StatusDraft))
		if err != nil {
			t.Fatal(err)
		}
		draft.Data["title"] = "Changed"
		_, err = cms.SaveEntry(editor, draft)
		wantAllowed(t, "editor changes a draft", err)

		// Publishing, at creation or later, needs publish.
		_, err = cms.SaveEntry(editor, entry("live", content.StatusPublished))
		wantForbidden(t, "editor creates a published entry", err, "publish blog entries")
		_, err = cms.SaveEntry(editor, entry("default", ""))
		wantForbidden(t, "editor creates an entry without a status (published)", err, "publish blog entries")
		draft.Status = content.StatusPublished
		_, err = cms.SaveEntry(editor, draft)
		wantForbidden(t, "editor publishes a draft", err, "publish blog entries")
		wantForbidden(t, "editor validates publishing a draft", cms.ValidateEntry(editor, draft), "publish blog entries")

		// A published entry can't be changed or unpublished without it.
		live := s.post(t, "live", "Live", content.StatusPublished)
		live.Data["title"] = "Edited"
		_, err = cms.SaveEntry(editor, live)
		wantForbidden(t, "editor changes a published entry", err, "publish blog entries")
		live.Status = content.StatusDraft
		_, err = cms.SaveEntry(editor, live)
		wantForbidden(t, "editor unpublishes", err, "publish blog entries")

		// The check comes before validation, so it says nothing about the
		// values.
		_, err = cms.SaveEntry(editor, &content.Entry{Collection: "blog", Slug: "Bad Slug!", Status: content.StatusPublished})
		wantForbidden(t, "an invalid published entry", err, "publish blog entries")

		// With publish, all of it.
		_, err = cms.SaveEntry(publisher, entry("published", content.StatusPublished))
		wantAllowed(t, "publisher creates published", err)
		_, err = cms.SaveEntry(publisher, live)
		wantAllowed(t, "publisher unpublishes", err)
		live.Status = content.StatusPublished
		_, err = cms.SaveEntry(publisher, live)
		wantAllowed(t, "publisher publishes", err)

		// Publish alone doesn't allow changing an entry.
		s.writeRoles(t, "only:\n  permissions: [publish blog entries]\n")
		_, err = cms.SaveEntry(s.as("only"), live)
		wantForbidden(t, "publish without edit", err, "edit blog entries")
		_, err = cms.SaveEntry(s.as("only"), entry("new", content.StatusDraft))
		wantForbidden(t, "publish without create", err, "create blog entries")
	})
}

// writeRoles replaces the site's roles.yaml, with a later modification
// time, so the change is seen however coarse the file system's clock.
func (s *site) writeRoles(t *testing.T, yaml string) {
	t.Helper()
	path := filepath.Join(s.dir, "roles.yaml")
	writeFile(t, s.dir, "roles.yaml", yaml)
	later := time.Now().Add(time.Duration(len(yaml)) * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func TestTheAssetServiceChecksPermissions(t *testing.T) {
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
	// The public site's helpers aren't restricted.
	if _, err := cms.AssetURL(reader, "images/a.txt"); err != nil {
		t.Errorf("AssetURL: %v", err)
	}

	// editor may view and upload, into folders that exist.
	editor := s.as("editor")
	_, err = cms.Assets(editor, "images")
	wantAllowed(t, "editor lists", err)
	wantAllowed(t, "editor uploads", upload(editor, "images"))
	wantAllowed(t, "editor uploads to the root", upload(editor, ""))
	wantForbidden(t, "editor uploads into a new folder", upload(editor, "new"), "manage asset folders")
	wantForbidden(t, "editor deletes", cms.DeleteAsset(editor, "images/b.txt"), "delete assets")
	_, err = cms.AssetReferences(editor, "images/a.txt")
	wantAllowed(t, "editor finds references", err)

	// cleaner may delete and manage folders, which imply view.
	cleaner := s.as("cleaner")
	_, err = cms.Assets(cleaner, "")
	wantAllowed(t, "cleaner lists", err)
	wantForbidden(t, "cleaner uploads", upload(cleaner, "images"), "upload assets")
	_, err = cms.CreateAssetFolder(cleaner, "", "docs")
	wantAllowed(t, "cleaner creates a folder", err)
	wantAllowed(t, "cleaner deletes", cms.DeleteAsset(cleaner, "images/b.txt"))
	wantAllowed(t, "cleaner deletes a folder", cms.DeleteAssetFolder(cleaner, "docs"))
}

// roles.yaml is read again when it changes, without a restart.
func TestTheRolesFileIsReadAgainWhenItChanges(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	ctx := s.as("reader")
	if cols, _ := s.cms.Collections(ctx); len(cols) != 1 {
		t.Fatalf("reader sees %d collections", len(cols))
	}
	s.writeRoles(t, "reader:\n  permissions: [view entries]\n")
	if cols, _ := s.cms.Collections(ctx); len(cols) != 2 {
		t.Fatalf("after the change, reader sees %d collections", len(cols))
	}
	if err := os.Remove(filepath.Join(s.dir, "roles.yaml")); err != nil {
		t.Fatal(err)
	}
	if cols, _ := s.cms.Collections(ctx); len(cols) != 0 {
		t.Fatalf("without roles.yaml, reader sees %d collections", len(cols))
	}
}

// A roles file that can't be parsed allows nothing, and says why.
func TestABrokenRolesFileAllowsNothing(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	s.writeRoles(t, "reader: [oops\n")

	_, err := s.cms.Collections(s.as("reader"))
	if err == nil || !strings.Contains(err.Error(), "roles.yaml") {
		t.Fatalf("got %v, want an error naming roles.yaml", err)
	}
	// Super still works, and the doctor explains.
	if _, err := s.cms.Collections(skriveri.WithActor(s.ctx(), skriveri.Actor{Super: true})); err != nil {
		t.Fatal(err)
	}
	s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("roles.yaml").AssertOutputContains("no role allows anything")
}

// An unknown role on a user is ignored, and logged once.
func TestAnUnknownRoleIsLoggedOnce(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	var mu sync.Mutex
	var warnings []string
	skriveri.SetWarn(s.cms, func(msg string) {
		mu.Lock()
		defer mu.Unlock()
		warnings = append(warnings, msg)
	})
	for range 3 {
		if cols, _ := s.cms.Collections(s.as("ghost", "reader")); len(cols) != 1 {
			t.Fatalf("the known role doesn't apply: %v", cols)
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], `the role "ghost" is not defined in `+filepath.Join(s.dir, "roles.yaml")) {
		t.Fatalf("warnings = %q, want one about ghost", warnings)
	}
}

func TestTheDoctorReportsBadRoles(t *testing.T) {
	t.Parallel()
	s := rolesSite(t)
	s.writeRoles(t, "editor:\n  permissions:\n    - view entries\n    - edit blgo entries\n    - write everything\n")

	got := decode[[]map[string]any](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	if len(got) != 2 {
		t.Fatalf("problems = %v", got)
	}
	for _, p := range got {
		if p["path"] != "roles.yaml" && !strings.HasSuffix(p["path"].(string), "roles.yaml") || p["kind"] != "invalid" {
			t.Errorf("problem %v", p)
		}
	}
	if msg := got[0]["message"].(string); !strings.Contains(msg, `no collection "blgo"`) || !strings.Contains(msg, "edit blog entries") {
		t.Errorf("unknown collection: %s", msg)
	}
	if msg := got[1]["message"].(string); !strings.Contains(msg, `"write everything", which is not a permission`) || !strings.Contains(msg, "view problems") {
		t.Errorf("unknown permission: %s", msg)
	}
}

func TestStaticRolesReplaceTheRolesFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeFile(t, dir, "roles.yaml", "reader:\n  permissions: [super]\n")
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.Roles = skriveri.StaticRoles(&content.Role{Handle: "reader", Permissions: []string{"view blog entries"}})
	})
	ctx := skriveri.WithActor(client.Context(), skriveri.Actor{Roles: []string{"reader"}})
	cols, err := cms.Collections(ctx)
	if err != nil || len(cols) != 1 || cols[0].Handle != "blog" {
		t.Fatalf("got %v, %v", cols, err)
	}
	if err := cms.SaveRole(client.Context(), &content.Role{Handle: "x"}); err == nil || !strings.Contains(err.Error(), "Config.Roles") {
		t.Fatalf("SaveRole with static roles: %v", err)
	}
}

func TestAnUnknownMCPRoleStopsTheApplication(t *testing.T) {
	t.Parallel()
	start := func(dir string, env map[string]string) error {
		env["SKRIVERI_CONTENT_PATH"] = dir
		_, err := laravel.New(laravel.Options{
			Config:   laraveltest.Config(),
			Env:      config.NewEnv(env),
			Packages: []laravel.Package{skriveri.New()},
		})
		return err
	}
	dir := t.TempDir()
	err := start(dir, map[string]string{"SKRIVERI_MCP_ROLE": "agent"})
	if err == nil || !strings.Contains(err.Error(), `SKRIVERI_MCP_ROLE is "agent"`) || !strings.Contains(err.Error(), "defines no roles") {
		t.Fatalf("no roles: %v", err)
	}
	writeFile(t, dir, "roles.yaml", testRoles)
	err = start(dir, map[string]string{"SKRIVERI_MCP_ROLE": "agent", "SKRIVERI_MCP_ENABLED": "true", "SKRIVERI_MCP_TOKEN": mcpToken})
	if err == nil || !strings.Contains(err.Error(), "which is not a role in") || !strings.Contains(err.Error(), "admin, cleaner, editor, publisher, reader") {
		t.Fatalf("an unknown role: %v", err)
	}
	if err := start(dir, map[string]string{"SKRIVERI_MCP_ROLE": "editor"}); err != nil {
		t.Fatalf("a known role: %v", err)
	}
}
