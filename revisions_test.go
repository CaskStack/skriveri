package skriveri_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// revisionRoles are the roles of the revisions tests.
var revisionRoles = fakeRoles{
	"writer":    {"view blog entries", "create blog entries", "edit blog entries"},
	"publisher": {"view blog entries", "create blog entries", "edit blog entries", "publish blog entries"},
	"viewer":    {"view blog entries", "view site globals"},
	"deleter":   {"view blog entries", "edit blog entries", "delete blog entries", "publish blog entries"},
}

// revisionSite is a site whose blog collection and site global set record
// revisions, kept in a directory of their own, outside the content
// directory. keep is the blog's revisions_keep, or nil for the default.
func revisionSite(t *testing.T, keep *int, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	writeRevisionsOn(t, dir, keep)
	exts := []skriveri.Extension{revisionRoles}
	env := laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "revisions")})
	client, cms := newExtendedCMS(t, dir, exts, nil, append([]laraveltest.Option{local, env, laraveltest.FakeDisk("public")}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// writeRevisionsOn turns revisions on for the blog collection and the site
// global set.
func writeRevisionsOn(t *testing.T, dir string, keep *int) {
	t.Helper()
	col := &content.Collection{Handle: "blog", Title: "Blog", Dated: true, Route: "/blog/{slug}", Revisions: true, RevisionsKeep: keep}
	if err := content.SaveCollection(filepath.Join(dir, "collections", "blog.yaml"), col); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "globals/site.yaml", "title: Site settings\nrevisions: true\n")
}

// saveBlueprint changes a blueprint through the store.
func saveBlueprint(s *site, bp *content.Blueprint) error {
	st, err := s.cms.Store()
	if err != nil {
		return err
	}

	return st.Blueprints().Save(s.ctx(), bp)
}

// revisions returns all of an entry's revisions, newest first.
func (s *site) revisions(t *testing.T, subject content.RevisionSubject) []*content.Revision {
	t.Helper()
	list, total, err := s.cms.Revisions(s.ctx(), subject, skriveri.RevisionOptions{Limit: 100})
	if err != nil {
		t.Fatalf("Revisions(%s): %v", subject, err)
	}
	if total != len(list) {
		t.Fatalf("Revisions(%s): total %d, listed %d", subject, total, len(list))
	}

	return list
}

func actions(list []*content.Revision) []content.RevisionAction {
	out := make([]content.RevisionAction, len(list))
	for i, r := range list {
		out[i] = r.Action
	}

	return out
}

func TestEveryChangeOfAnEntryIsRecorded(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		ada := skriveri.WithActor(withRoles(s.ctx(), "super"), skriveri.Actor{ID: "u1", Name: "Ada"})

		e, err := s.cms.SaveEntry(skriveri.WithRevisionMessage(ada, "First draft"), &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Data: map[string]any{"title": "Hello"}})
		if err != nil {
			t.Fatal(err)
		}
		// The console's author, with no actor.
		e.Data["title"] = "Hello, world"
		console := skriveri.WithRevisionAuthor(s.ctx(), skriveri.RevisionAuthor{ID: "console", Name: "console"})
		if e, err = s.cms.SaveEntry(console, e); err != nil {
			t.Fatal(err)
		}
		// Saving the same values records nothing.
		if _, err := s.cms.SaveEntry(ada, e); err != nil {
			t.Fatal(err)
		}
		e.Status = content.StatusPublished
		if e, err = s.cms.SaveEntry(skriveri.WithRevisionMessage(ada, "  Ready  "), e); err != nil {
			t.Fatal(err)
		}
		e.Status = content.StatusDraft
		if e, err = s.cms.SaveEntry(ada, e); err != nil {
			t.Fatal(err)
		}
		if err := s.cms.DeleteEntry(skriveri.WithRevisionMessage(ada, "Duplicate"), e.ID); err != nil {
			t.Fatal(err)
		}

		list := s.revisions(t, content.EntrySubject("blog", e.ID))
		want := []content.RevisionAction{content.RevisionDeleted, content.RevisionUnpublished, content.RevisionPublished, content.RevisionUpdated, content.RevisionCreated}
		if got := actions(list); !slices.Equal(got, want) {
			t.Fatalf("actions = %v, want %v", got, want)
		}
		first, second, published, deleted := list[4], list[3], list[2], list[0]
		if first.ActorID != "u1" || first.ActorName != "Ada" || first.Message != "First draft" || first.Data["title"] != "Hello" || first.Status != content.StatusDraft {
			t.Errorf("created = %+v", first)
		}
		if second.ActorName != "console" || second.Message != "" || second.Data["title"] != "Hello, world" {
			t.Errorf("updated = %+v", second)
		}
		if published.Message != "Ready" {
			t.Errorf("message = %q, want it trimmed", published.Message)
		}
		if deleted.Message != "Duplicate" || deleted.Slug != "hello" || deleted.Data["title"] != "Hello, world" {
			t.Errorf("deleted = %+v", deleted)
		}
		if first.CreatedAt.IsZero() || first.CreatedAt.Location() != time.UTC {
			t.Errorf("created_at = %v", first.CreatedAt)
		}

		// Pages.
		page, total, err := s.cms.Revisions(s.ctx(), content.EntrySubject("blog", e.ID), skriveri.RevisionOptions{Limit: 2, Offset: 2})
		if err != nil || total != 5 || len(page) != 2 || page[0].ID != published.ID {
			t.Fatalf("page = %v, %d, %v", page, total, err)
		}
		got, err := s.cms.Revision(s.ctx(), first.ID)
		if err != nil || got.Data["title"] != "Hello" {
			t.Fatalf("Revision = %+v, %v", got, err)
		}
		if _, err := s.cms.Revision(s.ctx(), "01J00000000000000000000000"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("unknown revision: %v", err)
		}
	})
}

func TestACollectionWithoutRevisionsRecordsNone(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		p := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		p.Data["title"] = "About us"
		s.save(t, p)
		if list := s.revisions(t, content.EntrySubject("pages", p.ID)); len(list) != 0 {
			t.Errorf("revisions = %v", list)
		}
		if _, _, err := s.cms.Revisions(s.ctx(), content.EntrySubject("nope", p.ID), skriveri.RevisionOptions{}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("unknown collection: %v", err)
		}
	})
}

func TestRevisionsAreKeptOutsideTheContentDirectory(t *testing.T) {
	t.Parallel()
	revs := filepath.Join(t.TempDir(), "history")
	s := revisionSite(t, nil, laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": revs}))
	e := s.post(t, "hello", "Hello", "")
	matches, _ := filepath.Glob(filepath.Join(revs, "entries", "blog", e.ID, "*.yaml"))
	if len(matches) != 1 {
		t.Fatalf("revision files = %v", matches)
	}
	if strings.HasPrefix(revs, s.dir) {
		t.Fatal("the test's revisions directory is inside the content directory")
	}
}

func TestOldRevisionsArePruned(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		keep := 2
		s := revisionSite(t, &keep, driver...)
		e := s.post(t, "hello", "v1", "")
		for _, title := range []string{"v2", "v3", "v4"} {
			e.Data["title"] = title
			e = s.save(t, e)
		}
		list := s.revisions(t, content.EntrySubject("blog", e.ID))
		if len(list) != 2 || list[0].Data["title"] != "v4" || list[1].Data["title"] != "v3" {
			t.Fatalf("revisions = %v", list)
		}

		// PruneRevisions prunes to what is given, and needs super.
		if _, err := s.cms.PruneRevisions(skriveri.WithActor(withRoles(s.ctx(), "publisher"), skriveri.Actor{}), 1); err == nil {
			t.Error("a publisher pruned revisions")
		}
		n, err := s.cms.PruneRevisions(s.ctx(), 1)
		if err != nil || n != 1 {
			t.Fatalf("PruneRevisions = %d, %v", n, err)
		}
	})
}

func TestRestoringARevision(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Data: map[string]any{"title": "First", "summary": "Short", "views": 3}})
		e.Data["title"] = "Second"
		e.Data["views"] = 4
		e = s.save(t, e)
		list := s.revisions(t, content.EntrySubject("blog", e.ID))
		first := list[1]

		res, err := s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "writer"), skriveri.Actor{ID: "u2", Name: "Grace"}), first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if res.Entry.Data["title"] != "First" || res.Entry.Data["views"] != int64(3) || res.Recreated || len(res.Dropped) != 0 {
			t.Fatalf("result = %+v, entry %+v", res, res.Entry)
		}
		if res.Recorded == nil || res.Recorded.Action != content.RevisionRestored || res.Recorded.ActorName != "Grace" || !strings.Contains(res.Recorded.Message, first.ID) {
			t.Fatalf("recorded = %+v", res.Recorded)
		}
		// Restoring the version that is current changes nothing.
		again, err := s.cms.RestoreRevision(skriveri.WithRevisionMessage(s.ctx(), "Again"), first.ID)
		if err != nil || again.Recorded != nil {
			t.Fatalf("restoring again = %+v, %v", again, err)
		}
		if n := len(s.revisions(t, content.EntrySubject("blog", e.ID))); n != 3 {
			t.Errorf("%d revisions, want 3", n)
		}

		// The publish rule: a published version needs publish to restore.
		e.Status = content.StatusPublished
		e = s.save(t, e)
		published := s.revisions(t, content.EntrySubject("blog", e.ID))[0]
		_, err = s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "writer"), skriveri.Actor{}), published.ID)
		wantForbidden(t, "restoring a published version as a writer", err, "publish blog entries")
		if _, err := s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "viewer"), skriveri.Actor{}), first.ID); err == nil {
			t.Error("a viewer restored a revision")
		}
		if _, err := s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "publisher"), skriveri.Actor{}), published.ID); err != nil {
			t.Errorf("a publisher could not restore: %v", err)
		}
	})
}

func TestRestoringAfterTheBlueprintChanged(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{"title": "First", "summary": "Short"}})
		e.Data["title"] = "Second"
		s.save(t, e)
		first := s.revisions(t, content.EntrySubject("blog", e.ID))[1]

		// summary is gone, and category is required now.
		bp, err := s.cms.Blueprint(s.ctx(), "blog")
		if err != nil {
			t.Fatal(err)
		}
		bp = bp.Clone()
		bp.Fields = slices.DeleteFunc(bp.Fields, func(f content.Field) bool { return f.Handle == "summary" })
		for i := range bp.Fields {
			if bp.Fields[i].Handle == "category" {
				bp.Fields[i].Required = true
			}
		}
		if err := saveBlueprint(s, bp); err != nil {
			t.Fatal(err)
		}
		_, err = s.cms.RestoreRevision(s.ctx(), first.ID)
		var verr *content.ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "category" {
			t.Fatalf("restore = %v, want a validation error for category", err)
		}

		// Without the required field, the restore drops summary and says so.
		for i := range bp.Fields {
			bp.Fields[i].Required = bp.Fields[i].Handle == "title"
		}
		if err := saveBlueprint(s, bp); err != nil {
			t.Fatal(err)
		}
		res, err := s.cms.RestoreRevision(s.ctx(), first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Dropped, []string{"summary"}) || res.Entry.Data["title"] != "First" {
			t.Fatalf("dropped %v, entry %v", res.Dropped, res.Entry.Data)
		}
		if _, ok := res.Entry.Data["summary"]; ok {
			t.Error("the dropped field was restored")
		}
	})
}

// Restoring a revision taken before a set or a child field left the
// blueprint drops them at every depth, and says which; an ordinary save
// with an unknown set is still refused.
func TestRestoringAfterNestedFieldsLeftTheBlueprint(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		e := s.save(t, &content.Entry{Collection: "docs", Slug: "x", Data: obj{
			"title":   "X",
			"address": obj{"city": "Oslo"},
			"cast":    []any{obj{"role": "R", "since": "2024-01-01"}, obj{"role": "S"}},
			"blocks": []any{
				obj{"type": "quote", "cite": "Q"},
				obj{"type": "text", "body": "B"},
				obj{"type": "image", "caption": "C", "taken": "2024-02-03"},
			},
		}})
		e.Data = obj{"title": "X2", "cast": []any{obj{"role": "R"}}}
		s.save(t, e)
		revs := s.revisions(t, content.EntrySubject("docs", e.ID))
		first := revs[len(revs)-1]

		// The quote set, the cast's since, the image's taken, and the
		// address field leave the blueprint.
		bp := docsBlueprint()
		bp.Fields = slices.DeleteFunc(bp.Fields, func(f content.Field) bool { return f.Handle == "address" })
		for i := range bp.Fields {
			f := &bp.Fields[i]
			switch f.Handle {
			case "cast":
				f.Fields = slices.DeleteFunc(f.Fields, func(c content.Field) bool { return c.Handle == "since" })
			case "blocks":
				f.Sets = slices.DeleteFunc(f.Sets, func(set content.FieldSet) bool { return set.Handle == "quote" })
				for j := range f.Sets {
					f.Sets[j].Fields = slices.DeleteFunc(f.Sets[j].Fields, func(c content.Field) bool { return c.Handle == "taken" })
				}
			}
		}
		if err := saveBlueprint(s, bp); err != nil {
			t.Fatal(err)
		}

		res, err := s.cms.RestoreRevision(s.ctx(), first.ID)
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
		if want := []string{"address", "cast.0.since", "blocks.0", "blocks.2.taken"}; !slices.Equal(res.Dropped, want) {
			t.Errorf("dropped %v, want %v", res.Dropped, want)
		}
		wantData(t, "the restored entry", s.entryData(t, e.ID), obj{
			"title":  "X",
			"cast":   []any{obj{"role": "R"}, obj{"role": "S"}},
			"blocks": []any{obj{"type": "text", "body": "B"}, obj{"type": "image", "caption": "C"}},
		})

		// A save is not a restore: an unknown set is refused.
		again, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		again.Data["blocks"] = []any{obj{"type": "quote", "cite": "Q"}}
		_, err = s.cms.SaveEntry(s.ctx(), again)
		var verr *content.ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "blocks.0.type" || verr.Errors[0].Rule != "set_type" {
			t.Errorf("saving an unknown set = %v, want a set_type error on blocks.0.type", err)
		}
	})
}

func TestRestoringADeletedEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		e := s.post(t, "hello", "Hello", content.StatusPublished)
		created := e.CreatedAt
		if err := s.cms.DeleteEntry(s.ctx(), e.ID); err != nil {
			t.Fatal(err)
		}
		deleted, err := s.cms.DeletedEntries(s.ctx(), "blog")
		if err != nil || len(deleted) != 1 || deleted[0].Subject.Entry != e.ID || deleted[0].Action != content.RevisionDeleted {
			t.Fatalf("DeletedEntries = %v, %v", deleted, err)
		}
		if _, err := s.cms.DeletedEntries(skriveri.WithActor(withRoles(s.ctx(), "nobody"), skriveri.Actor{}), "blog"); err == nil {
			t.Error("listing deleted entries needs view")
		}

		// Another entry takes the slug.
		other := s.post(t, "hello", "Another hello", content.StatusDraft)
		_, err = s.cms.RestoreRevision(s.ctx(), deleted[0].ID)
		var conflict *skriveri.RestoreConflictError
		if !errors.As(err, &conflict) || conflict.HeldBy != other.ID || conflict.HeldByTitle != "Another hello" || conflict.Slug != "hello" || conflict.Entry != e.ID {
			t.Fatalf("restore = %v, want a conflict with %s", err, other.ID)
		}
		if !errors.Is(err, storage.ErrSlugTaken) || !strings.Contains(err.Error(), other.ID) {
			t.Errorf("error = %v", err)
		}

		// Restoring needs create, and publish for a published entry.
		_, err = s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "deleter"), skriveri.Actor{}), deleted[0].ID)
		wantForbidden(t, "restoring a deleted entry without create", err, "create blog entries")

		if err := s.cms.DeleteEntry(s.ctx(), other.ID); err != nil {
			t.Fatal(err)
		}
		res, err := s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "publisher"), skriveri.Actor{}), deleted[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if !res.Recreated || res.Entry.ID != e.ID || res.Entry.Slug != "hello" || res.Entry.Status != content.StatusPublished || !res.Entry.CreatedAt.Equal(created) {
			t.Fatalf("restored %+v", res.Entry)
		}
		if res.Recorded == nil || res.Recorded.Action != content.RevisionRestored {
			t.Fatalf("recorded = %+v", res.Recorded)
		}
		// Only the other entry is deleted now.
		deleted, err = s.cms.DeletedEntries(s.ctx(), "blog")
		if err != nil || len(deleted) != 1 || deleted[0].Subject.Entry != other.ID {
			t.Fatalf("DeletedEntries = %v, %v", deleted, err)
		}
	})
}

func TestComparingRevisions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		target := s.post(t, "target", "Target", "")
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Date: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), Data: map[string]any{
			"title":        "Hello",
			"summary":      "One line",
			"content":      "# Hello\n\nFirst paragraph.\n\nSecond paragraph.\n",
			"featured":     false,
			"category":     "news",
			"tags":         []any{"go"},
			"published_on": "2026-01-02",
			"event_at":     "2026-01-02T10:00:00Z",
			"views":        1,
			"handle":       "hello",
			"images":       []any{"a.jpg"},
		}})
		e.Slug = "hello-world"
		e.Status = content.StatusPublished
		e.Date = time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
		e.Data = map[string]any{
			"title":        "Hello, world",
			"summary":      "One line\nand another",
			"content":      "# Hello\n\nFirst paragraph.\n\nA new second paragraph.\n",
			"featured":     true,
			"category":     "tips",
			"tags":         []any{"go", "cms"},
			"published_on": "2026-01-03",
			"event_at":     "2026-01-02T11:30:00Z",
			"views":        2,
			"handle":       "hello-world",
			"related":      []any{target.ID},
		}
		e = s.save(t, e)
		list := s.revisions(t, content.EntrySubject("blog", e.ID))

		d, err := s.cms.DiffRevision(s.ctx(), list[0].ID, skriveri.AgainstPrevious)
		if err != nil {
			t.Fatal(err)
		}
		if d.Older.ID != list[1].ID || d.Newer.ID != list[0].ID {
			t.Fatalf("compared %s with %s", d.Older.ID, d.Newer.ID)
		}
		changes := map[string]content.FieldChange{}
		var order []string
		for _, ch := range d.Changes {
			changes[ch.Field] = ch
			order = append(order, ch.Field)
		}
		wantOrder := []string{"slug", "status", "date", "title", "summary", "content", "featured", "category", "tags", "published_on", "event_at", "views", "handle", "related", "images"}
		if !slices.Equal(order, wantOrder) {
			t.Fatalf("changed fields = %v, want %v", order, wantOrder)
		}
		for field, want := range map[string]string{"related": content.ChangeAdded, "images": content.ChangeRemoved, "title": content.ChangeChanged} {
			if changes[field].Change != want {
				t.Errorf("%s: change %q, want %q", field, changes[field].Change, want)
			}
		}
		if changes["views"].Old != int64(1) || changes["views"].New != int64(2) {
			t.Errorf("views: %#v -> %#v", changes["views"].Old, changes["views"].New)
		}
		if changes["published_on"].Old != "2026-01-02T00:00:00Z" {
			t.Errorf("published_on: %#v", changes["published_on"].Old)
		}
		lines := changes["content"].Lines
		var ops []string
		for _, l := range lines {
			ops = append(ops, l.Op+":"+l.Text)
		}
		if !slices.Contains(ops, "delete:Second paragraph.") || !slices.Contains(ops, "insert:A new second paragraph.") || !slices.Contains(ops, "equal:First paragraph.") {
			t.Errorf("content lines = %q", ops)
		}
		if changes["summary"].Lines == nil {
			t.Error("a textarea has no line diff")
		}
		if changes["title"].Lines != nil {
			t.Error("a one-line text field has a line diff")
		}

		// Against the current version: nothing changed since.
		d, err = s.cms.DiffRevision(s.ctx(), list[0].ID, "")
		if err != nil || d.Against != skriveri.AgainstCurrent || len(d.Changes) != 0 || d.Newer.ID != "" {
			t.Fatalf("against current = %+v, %v", d, err)
		}
		// Against another revision, in time order.
		d, err = s.cms.DiffRevision(s.ctx(), list[0].ID, list[1].ID)
		if err != nil || d.Older.ID != list[1].ID || len(d.Changes) != len(wantOrder) {
			t.Fatalf("against a revision = %+v, %v", d, err)
		}
		other := s.revisions(t, content.EntrySubject("blog", target.ID))[0]
		if _, err := s.cms.DiffRevision(s.ctx(), list[0].ID, other.ID); err == nil {
			t.Error("compared revisions of two entries")
		}
		// The first revision has no previous one: everything was added.
		d, err = s.cms.DiffRevision(s.ctx(), list[1].ID, skriveri.AgainstPrevious)
		if err != nil || d.Older != nil || d.Changes[0].Change != content.ChangeAdded {
			t.Fatalf("first against previous = %+v, %v", d, err)
		}
		// A deleted entry has no current version.
		if err := s.cms.DeleteEntry(s.ctx(), e.ID); err != nil {
			t.Fatal(err)
		}
		d, err = s.cms.DiffRevision(s.ctx(), list[0].ID, "")
		if err != nil || d.Newer != nil || d.Changes[0].Change != content.ChangeRemoved {
			t.Fatalf("against a deleted entry = %+v, %v", d, err)
		}
		if _, err := s.cms.DiffRevision(skriveri.WithActor(withRoles(s.ctx(), "nobody"), skriveri.Actor{}), list[0].ID, ""); err == nil {
			t.Error("compared without view")
		}
	})
}

func TestGlobalRevisions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		ctx := skriveri.WithRevisionMessage(s.ctx(), "Name the site")
		if _, err := s.cms.SaveGlobal(ctx, "site", map[string]any{"site_name": "Skriveri", "posts_per_page": 10}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Skriveri", "posts_per_page": 10}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.UpdateGlobal(s.ctx(), "site", map[string]any{"site_name": "Skriveri CMS"}); err != nil {
			t.Fatal(err)
		}
		// The footer set records none.
		if _, err := s.cms.SaveGlobal(s.ctx(), "footer", map[string]any{"title": "Footer"}); err != nil {
			t.Fatal(err)
		}
		if list := s.revisions(t, content.GlobalSubject("footer")); len(list) != 0 {
			t.Errorf("footer revisions = %v", list)
		}

		list := s.revisions(t, content.GlobalSubject("site"))
		if got := actions(list); !slices.Equal(got, []content.RevisionAction{content.RevisionUpdated, content.RevisionCreated}) {
			t.Fatalf("actions = %v", got)
		}
		if list[1].Message != "Name the site" || list[0].Data["site_name"] != "Skriveri CMS" {
			t.Fatalf("revisions = %+v, %+v", list[1], list[0])
		}
		d, err := s.cms.DiffRevision(s.ctx(), list[1].ID, "")
		if err != nil || len(d.Changes) != 1 || d.Changes[0].Field != "site_name" {
			t.Fatalf("diff = %+v, %v", d, err)
		}
		_, err = s.cms.RestoreRevision(skriveri.WithActor(withRoles(s.ctx(), "viewer"), skriveri.Actor{}), list[1].ID)
		wantForbidden(t, "restoring a global set as a viewer", err, "edit site globals")
		res, err := s.cms.RestoreRevision(s.ctx(), list[1].ID)
		if err != nil {
			t.Fatal(err)
		}
		if res.Global.Data["site_name"] != "Skriveri" || res.Recorded == nil || res.Recorded.Action != content.RevisionRestored {
			t.Fatalf("restored %+v, recorded %+v", res.Global.Data, res.Recorded)
		}
	})
}

// failingRevisions is a revision repository that cannot add revisions.
type failingRevisions struct {
	storage.RevisionRepository
}

func (failingRevisions) Add(context.Context, *content.Revision) error {
	return errors.New("the disk is full")
}

func TestAChangeIsSavedWhenItsRevisionCannotBeRecorded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeRevisionsOn(t, dir, nil)
	var warnings []string
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.Revisions = failingRevisions{flatfile.NewRevisions(t.TempDir())}
	}, local)
	skriveri.SetWarn(cms, func(msg string) { warnings = append(warnings, msg) })
	s := &site{Client: client, cms: cms, dir: dir}

	e := s.post(t, "hello", "Hello", "")
	if _, err := os.Stat(filepath.Join(dir, "collections", "blog", "hello.md")); err != nil {
		t.Fatalf("the entry was not saved: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "the disk is full") || !strings.Contains(warnings[0], e.ID) {
		t.Fatalf("warnings = %q", warnings)
	}
	var found bool
	for _, p := range cms.Problems(s.ctx()) {
		if strings.Contains(p.Message, "its revision could not be recorded") && strings.Contains(p.Message, "the disk is full") {
			found = true
		}
	}
	if !found {
		t.Errorf("Problems = %v", cms.Problems(s.ctx()))
	}
}

func TestDoctorReportsUnreadableRevisions(t *testing.T) {
	t.Parallel()
	revs := filepath.Join(t.TempDir(), "revisions")
	s := revisionSite(t, nil, laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": revs}))
	e := s.post(t, "hello", "Hello", "")
	s.Command("skriveri:doctor").AssertSuccessful()

	writeFile(t, revs, filepath.Join("entries", "blog", e.ID, "01J00000000000000000000000.yaml"), "id: [not\n")
	s.Command("skriveri:doctor").AssertFailed().AssertOutputContains("01J00000000000000000000000.yaml")
}

func TestDoctorReportsARevisionsPathThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		// root writes anywhere; a file in the way stops even root.
		t.Log("running as root: using a file in place of the directory")
	}
	blocked := filepath.Join(t.TempDir(), "file")
	writeFile(t, filepath.Dir(blocked), "file", "not a directory")
	s := revisionSite(t, nil, laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(blocked, "revisions")}))
	s.Command("skriveri:doctor").AssertFailed().AssertOutputContains("revisions can't be written")
}

func TestARevisionKeepsALongOrControlCharacterAuthorWithinItsColumns(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		name := strings.Repeat("Å", 300)
		ctx := skriveri.WithRevisionAuthor(s.ctx(), skriveri.RevisionAuthor{ID: "u\x001", Name: name})
		e, err := s.cms.SaveEntry(skriveri.WithRevisionMessage(ctx, "Fixed\x00 it"), &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Data: map[string]any{"title": "Hello"}})
		if err != nil {
			t.Fatal(err)
		}
		list := s.revisions(t, content.EntrySubject("blog", e.ID))
		if len(list) != 1 {
			t.Fatalf("revisions = %v; problems: %v", list, s.cms.Problems(s.ctx()))
		}
		got := list[0]
		if got.ActorName != strings.Repeat("Å", 255) || got.ActorID != "u1" || got.Message != "Fixed it" {
			t.Errorf("actor and message = %q %q %q", got.ActorID, got.ActorName, got.Message)
		}
	})
}
