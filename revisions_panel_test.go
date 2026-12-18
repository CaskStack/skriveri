package skriveri_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// revisionPanelSite is a revisionSite whose Config.User reads the user's
// roles from the X-Roles header, as panelSite's does.
func revisionPanelSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	writeRevisionsOn(t, dir, nil)
	exts := []skriveri.Extension{revisionRoles}
	env := laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "revisions")})
	client, cms := newExtendedCMS(t, dir, exts, func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1", Name: "Ada Lovelace"}, nil
		}
	}, append([]laraveltest.Option{local, env, laraveltest.FakeDisk("public")}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

func TestThePanelSavesWithAMessage(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionPanelSite(t, driver...)
		post := s.post(t, "hello", "Hello", content.StatusDraft)
		body := payload("hello", "draft", nil, map[string]any{"title": "Hello again"})
		body["version"] = skriveri.EntryVersion(post)
		body["message"] = "Friendlier title"
		asInertia(s.with("super")).PutJSON("/cp/collections/blog/"+post.ID, body).AssertRedirect("/cp/collections/blog/" + post.ID)

		list := s.revisions(t, content.EntrySubject("blog", post.ID))
		if len(list) != 2 || list[0].Message != "Friendlier title" || list[0].ActorID != "u1" || list[0].ActorName != "Ada Lovelace" {
			t.Fatalf("revisions = %+v", list[0])
		}

		v := asInertia(s.with("super")).Get("/cp/globals/site").AssertOK().Prop[string]("live_version")
		asInertia(s.with("super")).PutJSON("/cp/globals/site", map[string]any{"version": v, "data": map[string]any{"site_name": "Mine"}, "message": "Named it"}).AssertRedirect("/cp/globals/site")
		globals := s.revisions(t, content.GlobalSubject("site"))
		if len(globals) != 1 || globals[0].Message != "Named it" || globals[0].ActorName != "Ada Lovelace" {
			t.Fatalf("global revisions = %+v", globals)
		}

		asInertia(s.with("super")).DeleteJSON("/cp/collections/blog/"+post.ID, map[string]any{"message": "Not needed"}).AssertRedirect("/cp/collections/blog")
		list = s.revisions(t, content.EntrySubject("blog", post.ID))
		if list[0].Action != content.RevisionDeleted || list[0].Message != "Not needed" {
			t.Fatalf("deletion = %+v", list[0])
		}
	})
}

func TestTheHistoryEndpoints(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionPanelSite(t, driver...)
		post := s.post(t, "hello", "v0", content.StatusDraft)
		for i := 1; i <= 22; i++ {
			post.Data["title"] = "v" + string(rune('a'+i-1))
			post = s.save(t, post)
		}
		api := asJSON(s.with("viewer"))
		url := "/cp/collections/blog/" + post.ID + "/revisions"

		api.Get(url).AssertOK().
			AssertJSONCount("revisions", 20).
			AssertJSONPath("pagination", map[string]any{"page": float64(1), "per_page": float64(20), "total": float64(23)}).
			AssertJSONPath("revisions.0.action", "updated").
			AssertJSONPath("revisions.0.title", "vv").
			AssertJSONPath("revisions.0.subject", map[string]any{"kind": "entry", "collection": "blog", "entry": post.ID}).
			AssertJSONPath("revisions.0.slug", "hello").
			AssertJSONPath("revisions.0.status", "draft").
			AssertJSONPath("revisions.0.actor", nil).
			AssertJSONPath("revisions.0.message", nil)
		api.Get(url+"?page=2").AssertOK().AssertJSONCount("revisions", 3).AssertJSONPath("revisions.2.action", "created")
		api.Get(url+"?page=0").AssertUnprocessable().AssertJSONPath("code", "invalid_arguments")
		asJSON(s.with("super")).Get("/cp/collections/nowhere/"+post.ID+"/revisions").AssertNotFound().AssertJSONPath("code", "collection_not_found")
		asJSON(s.with("nobody")).Get(url).AssertForbidden().AssertJSONPath("code", "forbidden")

		api.Get("/cp/globals/site/revisions").AssertOK().AssertJSONPath("pagination.total", float64(0))
		asJSON(s.with("super")).Get("/cp/globals/nowhere/revisions").AssertNotFound()
	})
}

func TestTheRevisionEndpointComparesAndRestores(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionPanelSite(t, driver...)
		post := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Data: map[string]any{"title": "First", "content": "One\nTwo\n"}})
		post.Data["title"] = "Second"
		post.Data["content"] = "One\nThree\n"
		post = s.save(t, post)
		list := s.revisions(t, content.EntrySubject("blog", post.ID))
		first := list[1].ID

		viewer := asJSON(s.with("viewer"))
		viewer.Get("/cp/revisions/"+first).AssertOK().
			AssertJSONPath("can_restore", false).
			AssertJSONPath("edit_url", "/cp/collections/blog/"+post.ID).
			AssertJSONPath("revision.id", first).
			AssertJSONPath("revision.snapshot.data.title", "First").
			AssertJSONPath("revision.snapshot.slug", "hello").
			AssertJSONPath("diff.against", "current").
			AssertJSONPath("diff.older.id", first).
			AssertJSONPath("diff.newer", map[string]any{"id": nil, "current": true, "created_at": post.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")}).
			AssertJSONCount("diff.changes", 2).
			AssertJSONPath("diff.changes.0", map[string]any{"field": "title", "change": "changed", "old": "First", "new": "Second", "label": "Title", "type": "text"}).
			AssertJSONPath("diff.changes.1.type", "markdown").
			AssertJSONPath("diff.changes.1.lines", []any{
				map[string]any{"op": "equal", "text": "One"},
				map[string]any{"op": "delete", "text": "Two"},
				map[string]any{"op": "insert", "text": "Three"},
			})
		viewer.Get("/cp/revisions/"+list[0].ID+"?against=previous").AssertOK().AssertJSONPath("diff.older.id", first)
		viewer.Get("/cp/revisions/01J00000000000000000000000").AssertNotFound().AssertJSONPath("code", "revision_not_found")
		asJSON(s.with("nobody")).Get("/cp/revisions/" + first).AssertForbidden()
		asJSON(s.with("writer")).Get("/cp/revisions/"+first).AssertOK().AssertJSONPath("can_restore", true)

		// Restoring.
		viewer.PostJSON("/cp/revisions/"+first+"/restore", nil).AssertForbidden().AssertJSONPath("code", "forbidden")
		asJSON(s.with("writer")).PostJSON("/cp/revisions/01J00000000000000000000000/restore", nil).AssertNotFound()
		asJSON(s.with("writer")).PostJSON("/cp/revisions/"+first+"/restore", map[string]any{"message": "Back to the first"}).AssertOK().
			AssertJSONPath("restored.id", first).
			AssertJSONPath("recorded.action", "restored").
			AssertJSONPath("recorded.message", "Back to the first").
			AssertJSONPath("message", "Restored the version of "+list[len(list)-1].CreatedAt.UTC().Format("Jan 2, 2006, 3:04 PM")+" UTC.").
			AssertJSONPath("recorded.actor", map[string]any{"id": "u1", "name": "Ada Lovelace"}).
			AssertJSONPath("dropped", []any{}).
			AssertJSONPath("recreated", false).
			AssertJSONPath("redirect", "/cp/collections/blog/"+post.ID)
		if e, err := s.cms.Entry(s.ctx(), post.ID); err != nil || e.Data["title"] != "First" {
			t.Fatalf("entry = %v, %v", e, err)
		}

		// A version that no longer fits the blueprint.
		bp, _ := s.cms.Blueprint(s.ctx(), "blog")
		bp = bp.Clone()
		for i := range bp.Fields {
			bp.Fields[i].Required = bp.Fields[i].Handle == "title" || bp.Fields[i].Handle == "category"
		}
		if err := saveBlueprint(s, bp); err != nil {
			t.Fatal(err)
		}
		asJSON(s.with("writer")).PostJSON("/cp/revisions/"+list[0].ID+"/restore", nil).AssertUnprocessable().
			AssertJSONPath("code", "validation_failed").
			AssertJSONPath("errors", map[string]any{"data.category": []any{"This field is required."}})
	})
}

func TestTheDeletedEntriesPage(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionPanelSite(t, driver...)
		post := s.post(t, "hello", "Hello", content.StatusDraft)
		if err := s.cms.DeleteEntry(s.ctx(), post.ID); err != nil {
			t.Fatal(err)
		}
		s.with("viewer").Get("/cp/collections/blog/entries/deleted").AssertOK().
			AssertInertia("Entries/Deleted").
			AssertProp("entries.0.subject.entry", post.ID).
			AssertProp("entries.0.title", "Hello").
			AssertProp("entries.0.action", "deleted").
			AssertProp("can_restore", false).
			AssertProp("collection.revisions", true)
		s.with("nobody").Get("/cp/collections/blog/entries/deleted").AssertForbidden()
		s.with("super").Get("/cp/collections/nowhere/entries/deleted").AssertNotFound()

		deleted, _ := s.cms.DeletedEntries(s.ctx(), "blog")
		other := s.post(t, "hello", "Usurper", content.StatusDraft)
		asJSON(s.with("writer")).PostJSON("/cp/revisions/"+deleted[0].ID+"/restore", nil).AssertConflict().
			AssertJSONPath("code", "slug_taken").
			AssertJSONPath("entry.id", other.ID).
			AssertJSONPath("entry.title", "Usurper")
		if err := s.cms.DeleteEntry(s.ctx(), other.ID); err != nil {
			t.Fatal(err)
		}
		asJSON(s.with("writer")).PostJSON("/cp/revisions/"+deleted[0].ID+"/restore", nil).AssertOK().
			AssertJSONPath("recreated", true).
			AssertJSONPath("message", "Restored “Hello”.")
		if _, err := s.cms.Entry(s.ctx(), post.ID); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRestoringOverAnUnreadableFileNamesTheFile(t *testing.T) {
	t.Parallel()
	s := revisionPanelSite(t)
	post := s.post(t, "hello", "Hello", content.StatusDraft)
	files, err := filepath.Glob(filepath.Join(s.dir, "collections", "blog", "*hello.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("entry files = %v, %v", files, err)
	}
	file := files[0]
	if err := s.cms.DeleteEntry(s.ctx(), post.ID); err != nil {
		t.Fatal(err)
	}
	// A hand-written file the store cannot read now holds the slug.
	broken := "---\ntitle: [unclosed\n---\n\nHand-written work.\n"
	if err := os.WriteFile(file, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	deleted, err := s.cms.DeletedEntries(s.ctx(), "blog")
	if err != nil || len(deleted) != 1 {
		t.Fatalf("deleted = %v, %v", deleted, err)
	}
	res := asJSON(s.with("writer")).PostJSON("/cp/revisions/"+deleted[0].ID+"/restore", nil).AssertConflict().
		AssertJSONPath("code", "slug_taken").
		AssertJSONPath("file", file)
	var body struct{ Message string }
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	msg := body.Message
	if !strings.Contains(msg, file) || !strings.Contains(msg, "Fix or remove") || !strings.Contains(msg, `"hello"`) {
		t.Errorf("message = %q, want one naming the file and what to do", msg)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != broken {
		t.Errorf("the unreadable file = %q, %v", got, err)
	}
}

func TestTheRestoreEndpointChecksTheVersionTheDialogSaw(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionPanelSite(t, driver...)
		post := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Data: map[string]any{"title": "First"}})
		post.Data["title"] = "Second"
		post = s.save(t, post)
		first := s.revisions(t, content.EntrySubject("blog", post.ID))[1].ID

		writer := asJSON(s.with("writer"))
		currentVersion := func() string {
			return writer.Get("/cp/revisions/" + first).AssertOK().JSON[map[string]any]()["current_version"].(string)
		}
		seen := currentVersion()
		if seen == "" || seen != skriveri.EntryVersion(post) {
			t.Fatalf("current_version = %q, want %q", seen, skriveri.EntryVersion(post))
		}

		// Someone else saves after the dialog loaded.
		post.Data["title"] = "Third"
		s.save(t, post)
		writer.PostJSON("/cp/revisions/"+first+"/restore", map[string]any{"version": seen}).AssertConflict().
			AssertJSONPath("code", "version_conflict")
		if e, err := s.cms.Entry(s.ctx(), post.ID); err != nil || e.Data["title"] != "Third" {
			t.Fatalf("entry = %v, %v", e, err)
		}

		fresh := currentVersion()
		writer.PostJSON("/cp/revisions/"+first+"/restore", map[string]any{"version": fresh}).AssertOK()
	})
}
