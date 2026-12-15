package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestTheRevisionsCommands(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Data: map[string]any{"title": "First", "content": "One\nTwo\n"}})
		e.Data["title"] = "Second"
		e.Data["content"] = "One\nThree\n"
		e = s.save(t, e)

		// skriveri:revisions, by slug and by ID.
		list := decode[map[string]any](t, s.Command("skriveri:revisions blog hello --json").AssertSuccessful())
		revs := list["revisions"].([]any)
		if len(revs) != 2 || list["pagination"].(map[string]any)["total"] != float64(2) {
			t.Fatalf("revisions = %v", list)
		}
		newest, first := revs[0].(map[string]any), revs[1].(map[string]any)
		if newest["action"] != "updated" || first["action"] != "created" || newest["title"] != "Second" {
			t.Fatalf("revisions = %v", revs)
		}
		s.Command("skriveri:revisions blog " + e.ID).AssertSuccessful().AssertOutputContains(first["id"].(string))
		s.Command("skriveri:revisions blog --limit=1 --json").AssertExitCode(2)
		page := decode[map[string]any](t, s.Command("skriveri:revisions blog hello --limit=1 --page=2 --json").AssertSuccessful())
		if got := page["revisions"].([]any)[0].(map[string]any)["id"]; got != first["id"] {
			t.Errorf("page 2 = %v", page)
		}
		s.Command("skriveri:revisions blog nope --json").AssertFailed().AssertOutputContains("entry_not_found")
		s.Command("skriveri:revisions nowhere hello --json").AssertFailed().AssertOutputContains("collection_not_found")
		s.Command("skriveri:revisions").AssertExitCode(2)

		// skriveri:revision, with and without --diff.
		id := first["id"].(string)
		shown := decode[map[string]any](t, s.Command("skriveri:revision "+id+" --json").AssertSuccessful())
		if shown["revision"].(map[string]any)["snapshot"].(map[string]any)["data"].(map[string]any)["title"] != "First" || shown["diff"] != nil {
			t.Fatalf("revision = %v", shown)
		}
		diffed := decode[map[string]any](t, s.Command("skriveri:revision "+id+" --diff --json").AssertSuccessful())
		changes := diffed["diff"].(map[string]any)["changes"].([]any)
		if len(changes) != 2 || changes[0].(map[string]any)["field"] != "title" || changes[1].(map[string]any)["lines"] == nil {
			t.Fatalf("diff = %v", diffed)
		}
		s.Command("skriveri:revision " + id + " --diff").AssertSuccessful().
			AssertOutputContains("title (changed)").
			AssertOutputContains("- First").
			AssertOutputContains("+ Second").
			AssertOutputContains("- Two").
			AssertOutputContains("+ Three")
		s.Command("skriveri:revision " + id + " --diff --against=previous --json").AssertSuccessful()
		s.Command("skriveri:revision 01J00000000000000000000000 --json").AssertFailed().AssertOutputContains("revision_not_found")

		// skriveri:revision:restore records the console as the author.
		restored := decode[map[string]any](t, s.Command("skriveri:revision:restore "+id+" --message=Undo --json").AssertSuccessful())
		recorded := restored["recorded"].(map[string]any)
		if recorded["action"] != "restored" || recorded["message"] != "Undo" || recorded["actor"].(map[string]any)["name"] != "console" || restored["recreated"] != false {
			t.Fatalf("restore = %v", restored)
		}
		if got, _ := s.cms.Entry(s.ctx(), e.ID); got.Data["title"] != "First" {
			t.Errorf("title = %v", got.Data["title"])
		}

		// A deleted entry whose slug is taken.
		if err := s.cms.DeleteEntry(s.ctx(), e.ID); err != nil {
			t.Fatal(err)
		}
		deleted := decode[map[string]any](t, s.Command("skriveri:revisions blog "+e.ID+" --json").AssertSuccessful())
		deletion := deleted["revisions"].([]any)[0].(map[string]any)["id"].(string)
		s.post(t, "hello", "Usurper", "")
		s.Command("skriveri:revision:restore " + deletion + " --json").AssertFailed().AssertOutputContains("slug_taken")

		// Globals, and global:set's message.
		s.Command("skriveri:global:set --force site site_name Mine --message=Named --json").AssertSuccessful()
		globals := decode[map[string]any](t, s.Command("skriveri:revisions --global=site --json").AssertSuccessful())
		g := globals["revisions"].([]any)[0].(map[string]any)
		if g["message"] != "Named" || g["actor"].(map[string]any)["name"] != "console" || g["title"] != "Site settings" {
			t.Fatalf("global revisions = %v", globals)
		}
		s.Command("skriveri:revisions --global=site blog hello").AssertExitCode(2)

		// skriveri:revisions:prune.
		pruned := decode[map[string]any](t, s.Command("skriveri:revisions:prune --keep=1 --json").AssertSuccessful())
		if pruned["pruned"] != float64(3) {
			t.Errorf("pruned = %v", pruned)
		}
		s.Command("skriveri:revisions:prune").AssertSuccessful().AssertErrorOutputContains("Pruned 0 revisions")
	})
}
