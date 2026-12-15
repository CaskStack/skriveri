package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestWorkingCopyPanel(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionPanelSite(t, driver...)
		e := s.post(t, "story", "Original", content.StatusPublished)
		edit := "/cp/collections/blog/" + e.ID
		save := edit + "/working-copy"
		writer := s.with("writer")
		publisher := s.with("publisher")
		viewer := s.with("viewer")
		viewer.Get(edit).AssertOK().AssertPropMissing("working_copy")
		writer.Get("/cp/collections/blog/create").AssertOK().AssertPropMissing("working_copy")
		base := writer.Get(edit).AssertOK().AssertProp("working_copy.entry", nil).AssertProp("working_copy.can_publish", false).Prop[string]("working_copy.version")
		body := payload("new-story", "published", nil, map[string]any{"title": "Next"})
		body["version"] = base
		viewer.PostJSON(save, body).AssertForbidden()
		s.with("super").PostJSON("/cp/collections/pages/"+e.ID+"/working-copy", body).AssertNotFound()
		writer.PostJSON(save, body).AssertRedirect(edit)
		viewer.Get(edit).AssertPropMissing("working_copy").AssertProp("entry.data.title", "Original")
		version := publisher.Get(edit).AssertProp("entry.slug", "story").AssertProp("working_copy.entry.slug", "new-story").AssertProp("working_copy.can_publish", true).AssertProp("working_copy.stale", false).Prop[string]("working_copy.version")
		writer.PostJSON(save, body).AssertUnprocessable()
		writer.PostJSON(save+"/publish", map[string]any{"version": version}).AssertForbidden()
		body["version"] = version
		body["publish_at"] = "tomorrow"
		publisher.PostJSON(save, body).AssertUnprocessable()
		body["publish_at"] = "2099-05-01T13:30:00+02:00"
		writer.PostJSON(save, body).AssertForbidden()
		publisher.PostJSON(save, body).AssertRedirect(edit)
		scheduled := publisher.Get(edit).AssertProp("working_copy.publish_at", "2099-05-01T11:30:00Z").AssertProp("entry.data.title", "Original").Prop[string]("working_copy.version")
		publisher.PostJSON(save+"/discard", map[string]any{"version": version}).AssertUnprocessable()
		publisher.PostJSON(save+"/publish", map[string]any{"version": scheduled, "message": "Ready"}).AssertRedirect(edit)
		publisher.Get(edit).AssertProp("working_copy.entry", nil).AssertProp("entry.data.title", "Next")
		list := s.revisions(t, content.EntrySubject("blog", e.ID))
		if len(list) != 2 || list[0].Message != "Ready" {
			t.Fatalf("unexpected publication history: %+v", list)
		}
		viewer.Get("/cp/revisions/"+list[0].ID+"?against="+list[1].ID).AssertOK().AssertJSONPath("diff.older.id", list[1].ID).AssertJSONPath("diff.newer.id", list[0].ID)
	})
}

func TestWorkingCopyPanelDiscardsWithoutPublishing(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		e := s.post(t, "story", "Original", content.StatusPublished)
		edit := "/cp/collections/blog/" + e.ID
		save := edit + "/working-copy"
		body := payload("story", "published", nil, map[string]any{"title": "Unpublished"})
		body["version"] = s.Get(edit).Prop[string]("working_copy.version")
		asInertia(s.Client).PostJSON(save, body).AssertRedirect(edit)
		version := s.Get(edit).Prop[string]("working_copy.version")
		s.DeleteJSON(edit, nil).AssertRedirect(edit)
		e.Status = content.StatusDraft
		s.save(t, e)
		s.Get(edit).AssertProp("working_copy.stale", true).AssertProp("working_copy.entry.data.title", "Unpublished")
		s.PostJSON(save+"/discard", map[string]any{"version": version}).AssertRedirect(edit)
		s.Get(edit).AssertPropMissing("working_copy").AssertProp("entry.data.title", "Original")
	})
}
