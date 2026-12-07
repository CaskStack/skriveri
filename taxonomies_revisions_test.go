package skriveri_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// taxonomyRevisionSite is a taxonomy site whose blog collection, and a
// home global set with a terms field, record revisions.
func taxonomyRevisionSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	writeGlobals(t, dir)
	writeRevisionsOn(t, dir, nil)
	home := &content.Blueprint{Handle: "home", Fields: []content.Field{
		{Handle: "headline", Type: "text"},
		{Handle: "featured_tags", Type: content.TermsFieldType, Display: "Featured tags", Config: map[string]any{"taxonomy": "tags"}},
	}}
	if err := content.SaveBlueprint(filepath.Join(dir, "blueprints", "home.yaml"), home); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "globals/home.yaml", "title: Home page\nrevisions: true\n")
	exts := []skriveri.Extension{taxonomyRoles}
	env := laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "revisions")})
	client, cms := newExtendedCMS(t, dir, exts, nil, append([]laraveltest.Option{local, env}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// Renaming or deleting a term rewrites the entries and global sets that
// hold it; where they record revisions, each rewrite is a revision with an
// automatic message and the actor who renamed or deleted the term.
func TestTermRenamesAndDeletesAreRecorded(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyRevisionSite(t, driver...)
		ada := skriveri.WithActor(withRoles(s.ctx(), "super"), skriveri.Actor{ID: "u1", Name: "Ada"})
		post := s.tagged(t, "blog", "first", content.StatusPublished, time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "workflow", "cms")
		page := s.tagged(t, "pages", "about", content.StatusPublished, time.Time{}, "workflow")
		if _, err := s.cms.SaveGlobal(ada, "home", map[string]any{"headline": "Hi", "featured_tags": []any{"workflow"}}); err != nil {
			t.Fatal(err)
		}
		postSubject, homeSubject := content.EntrySubject("blog", post.ID), content.GlobalSubject("home")
		if n := len(s.revisions(t, postSubject)); n != 1 {
			t.Fatalf("revisions before the rename = %d, want 1", n)
		}

		if n, err := s.cms.RenameTerm(ada, "tags", "workflow", "git-workflow", false); err != nil || n != 2 {
			t.Fatalf("RenameTerm = %d, %v", n, err)
		}
		list := s.revisions(t, postSubject)
		if len(list) != 2 {
			t.Fatalf("post revisions after the rename = %d, want 2", len(list))
		}
		renamed := list[0]
		if renamed.Action != content.RevisionUpdated || renamed.Message != `Term "workflow" renamed to "git-workflow"` || renamed.ActorID != "u1" || renamed.ActorName != "Ada" {
			t.Errorf("rename revision = %+v", renamed)
		}
		if got := renamed.Data["topics"]; !reflect.DeepEqual(got, []any{"git-workflow", "cms"}) && !reflect.DeepEqual(got, []string{"git-workflow", "cms"}) {
			t.Errorf("rename revision topics = %#v", got)
		}
		homeList := s.revisions(t, homeSubject)
		if len(homeList) != 2 || homeList[0].Message != `Term "workflow" renamed to "git-workflow"` || homeList[0].ActorName != "Ada" {
			t.Errorf("home revisions after the rename = %+v", homeList)
		}
		// The pages collection keeps no revisions; its entry still changes.
		if e, _ := s.cms.Entry(ada, page.ID); !reflect.DeepEqual(e.Data["topics"], []string{"git-workflow"}) {
			t.Errorf("page topics = %#v", e.Data["topics"])
		}

		// A delete, with a message of the caller's own, appended.
		why := skriveri.WithRevisionMessage(ada, "Too vague")
		if n, err := s.cms.DeleteTerm(why, "tags", "cms", true); err != nil || n != 1 {
			t.Fatalf("DeleteTerm = %d, %v", n, err)
		}
		list = s.revisions(t, postSubject)
		if len(list) != 3 || list[0].Message != `Term "cms" removed: Too vague` || list[0].ActorName != "Ada" {
			t.Fatalf("post revisions after the delete = %+v", list[0])
		}
		// The home set never held cms: no revision.
		if n := len(s.revisions(t, homeSubject)); n != 2 {
			t.Errorf("home revisions after the delete = %d, want 2", n)
		}

		// The diff of the rename shows the list change.
		diff, err := s.cms.DiffRevision(ada, renamed.ID, "previous")
		if err != nil {
			t.Fatal(err)
		}
		if len(diff.Changes) != 1 || diff.Changes[0].Field != "topics" || !reflect.DeepEqual(diff.Changes[0].Added, []string{"git-workflow"}) || !reflect.DeepEqual(diff.Changes[0].Removed, []string{"workflow"}) {
			t.Fatalf("diff = %+v", diff.Changes)
		}
		s.Command("skriveri:revision " + renamed.ID + " --diff --against=previous").AssertSuccessful().
			AssertOutputContains("topics (changed)").
			AssertOutputContains("- workflow").
			AssertOutputContains("+ git-workflow")
		shown := decode[map[string]any](t, s.Command("skriveri:revision "+renamed.ID+" --diff --against=previous --json").AssertSuccessful())
		change := shown["diff"].(map[string]any)["changes"].([]any)[0].(map[string]any)
		if change["type"] != content.TermsFieldType || !reflect.DeepEqual(change["items"], map[string]any{"added": []any{"git-workflow"}, "removed": []any{"workflow"}}) {
			t.Errorf("JSON change = %v", change)
		}

		// Restoring the first version brings the old slugs back, which
		// creates the terms again as any save would.
		res, err := s.cms.RestoreRevision(ada, list[2].ID)
		if err != nil {
			t.Fatal(err)
		}
		if res.Recorded == nil || res.Recorded.Action != content.RevisionRestored {
			t.Fatalf("restore = %+v", res)
		}
		e, _ := s.cms.Entry(ada, post.ID)
		if !reflect.DeepEqual(e.Data["topics"], []string{"workflow", "cms"}) {
			t.Errorf("topics after the restore = %#v", e.Data["topics"])
		}
	})
}

// The console's rename records the console as the author.
func TestTheConsolesTermRenameIsRecordedAsTheConsole(t *testing.T) {
	t.Parallel()
	s := taxonomyRevisionSite(t)
	post := s.tagged(t, "blog", "first", content.StatusDraft, time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "workflow")
	s.Command("skriveri:term:rename tags workflow git-workflow").AssertSuccessful()
	list := s.revisions(t, content.EntrySubject("blog", post.ID))
	if len(list) != 2 || list[0].ActorName != "console" || list[0].Message != `Term "workflow" renamed to "git-workflow"` {
		t.Fatalf("revisions = %+v", list[0])
	}
}

// An agent's rename and delete are recorded as made by MCP.
func TestAnAgentsTermChangesAreRecordedAsMCP(t *testing.T) {
	t.Parallel()
	s := taxonomyRevisionSite(t, mcpOn)
	post := s.tagged(t, "blog", "first", content.StatusDraft, time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "workflow", "cms")
	if out, isErr := mcpCall(t, s, "rename_term", map[string]any{"taxonomy": "tags", "from": "workflow", "to": "git-workflow"}); isErr {
		t.Fatalf("rename_term = %v", out)
	}
	if out, isErr := mcpCall(t, s, "delete_term", map[string]any{"taxonomy": "tags", "slug": "cms"}); isErr {
		t.Fatalf("delete_term = %v", out)
	}
	list := s.revisions(t, content.EntrySubject("blog", post.ID))
	if len(list) != 3 {
		t.Fatalf("revisions = %d, want 3", len(list))
	}
	for i, want := range []string{`Term "cms" removed`, `Term "workflow" renamed to "git-workflow"`} {
		if list[i].ActorName != "MCP" || list[i].Message != want {
			t.Errorf("revision %d = %s by %s, want %q by MCP", i, list[i].Message, list[i].ActorName, want)
		}
	}
}

// A restored snapshot's terms are normalised as any save's are: slugified
// and without duplicates.
func TestRestoringATermsSnapshotNormalisesTheSlugs(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomyRevisionSite(t, driver...)
		ctx := s.ctx()
		post := s.tagged(t, "blog", "first", content.StatusDraft, time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "cms")
		repo, err := s.cms.RevisionStore()
		if err != nil {
			t.Fatal(err)
		}
		// A snapshot written by hand, or by an older version, with
		// unnormalised terms.
		rev := content.RevisionOf(post, content.RevisionUpdated)
		rev.ID = content.NewID()
		rev.CreatedAt = time.Now().UTC().Truncate(time.Second)
		rev.Data["topics"] = []any{"Laravel Go", "cms", "CMS"}
		if err := repo.Add(ctx, rev); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.RestoreRevision(ctx, rev.ID); err != nil {
			t.Fatal(err)
		}
		e, _ := s.cms.Entry(ctx, post.ID)
		if !reflect.DeepEqual(e.Data["topics"], []string{"laravel-go", "cms"}) {
			t.Errorf("topics = %#v, want slugified and de-duplicated", e.Data["topics"])
		}
	})
}
