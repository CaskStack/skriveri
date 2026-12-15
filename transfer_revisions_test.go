package skriveri_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
)

// Revisions move between drivers only with --with-revisions.
func TestExportAndImportCarryRevisionsWhenAsked(t *testing.T) {
	t.Parallel()
	files := revisionSite(t, nil)
	e := files.post(t, "hello", "First", content.StatusDraft)
	e.Data["title"] = "Second"
	files.save(t, e)
	if _, err := files.cms.SaveGlobal(files.ctx(), "site", map[string]any{"site_name": "Mine"}); err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(t.TempDir(), "export")

	// Without the flag, no revisions are written.
	out := decode[map[string]any](t, files.Command("skriveri:export "+export+" --json").AssertSuccessful())
	if _, ok := out["revisions"]; ok {
		t.Errorf("export without --with-revisions = %v", out)
	}
	if _, err := os.Stat(filepath.Join(export, "revisions")); !os.IsNotExist(err) {
		t.Fatalf("revisions were exported without --with-revisions: %v", err)
	}
	files.Command("skriveri:export " + export + " --revisions-path=elsewhere").AssertExitCode(2)

	out = decode[map[string]any](t, files.Command("skriveri:export "+export+" --with-revisions --json").AssertSuccessful())
	if out["revisions"] != float64(3) || out["revisions_path"] != filepath.Join(export, "revisions") {
		t.Fatalf("export = %v", out)
	}
	// Again: nothing changes, revisions are never rewritten.
	files.Command("skriveri:export " + export + " --with-revisions").AssertSuccessful()

	// Into the database, with the database driver.
	client, cms := newCMS(t, t.TempDir(), nil, append(onDatabase(), laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "unused")}))...)
	db := &site{Client: client, cms: cms}
	db.Command("skriveri:import " + export + " --json").AssertSuccessful()
	db.AssertDatabaseCount(database.RevisionsTable, 0)

	dry := decode[map[string]any](t, db.Command("skriveri:import "+export+" --with-revisions --dry-run --json").AssertSuccessful())
	if dry["revisions"] != float64(3) {
		t.Fatalf("dry run = %v", dry)
	}
	db.AssertDatabaseCount(database.RevisionsTable, 0)
	db.Command("skriveri:import " + export + " --with-revisions --json").AssertSuccessful()
	db.AssertDatabaseCount(database.RevisionsTable, 3)
	db.Command("skriveri:import " + export + " --with-revisions").AssertSuccessful()
	db.AssertDatabaseCount(database.RevisionsTable, 3)

	// The history is the same: IDs, times, authors, and snapshots.
	want := files.revisions(t, content.EntrySubject("blog", e.ID))
	got := db.revisions(t, content.EntrySubject("blog", e.ID))
	if len(got) != 2 || got[0].ID != want[0].ID || !got[1].CreatedAt.Equal(want[1].CreatedAt) || got[1].Data["title"] != "First" {
		t.Fatalf("imported revisions = %+v, want %+v", got, want)
	}

	// Complete the return trip into a fresh file store, including history.
	back := t.TempDir()
	db.Command("skriveri:export " + back + " --with-revisions").AssertSuccessful()
	restored := revisionSite(t, nil)
	restored.Command("skriveri:import " + back + " --with-revisions").AssertSuccessful()
	restored.Command("skriveri:import " + back + " --with-revisions").AssertSuccessful()
	entry, err := restored.cms.Entry(restored.ctx(), e.ID)
	if err != nil || entry.Status != content.StatusDraft || entry.Data["title"] != "Second" {
		t.Fatalf("restored draft: %+v, %v", entry, err)
	}
	revisions := restored.revisions(t, content.EntrySubject("blog", e.ID))
	if len(revisions) != 2 || revisions[0].ID != want[0].ID || revisions[1].ID != want[1].ID || revisions[1].Data["title"] != "First" {
		t.Fatalf("restored history: %+v", revisions)
	}
	db.Command("skriveri:import " + export + " --with-revisions --revisions-path=" + filepath.Join(t.TempDir(), "none")).AssertExitCode(2)
}

// One export carries taxonomies, terms, global values, and, with the flag,
// the revisions a term rename recorded; the import brings them all back.
func TestExportAndImportCarryTermsGlobalsAndRevisionsTogether(t *testing.T) {
	t.Parallel()
	files := taxonomyRevisionSite(t)
	ctx := files.ctx()
	e := files.tagged(t, "blog", "first", content.StatusPublished, time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "workflow")
	if _, err := files.cms.SaveGlobal(ctx, "home", map[string]any{"headline": "Hi", "featured_tags": []any{"workflow"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := files.cms.RenameTerm(ctx, "tags", "workflow", "git-workflow", false); err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(t.TempDir(), "export")
	out := decode[map[string]any](t, files.Command("skriveri:export "+export+" --with-revisions --json").AssertSuccessful())
	// The entry's created and renamed; home's created and renamed.
	if out["taxonomies"] != float64(1) || out["entries"] != float64(1) || out["revisions"] != float64(4) {
		t.Fatalf("export = %v", out)
	}

	client, cms := newCMS(t, t.TempDir(), nil, append(onDatabase(), laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "unused")}))...)
	db := &site{Client: client, cms: cms}
	in := decode[map[string]any](t, db.Command("skriveri:import "+export+" --with-revisions --json").AssertSuccessful())
	if in["revisions"] != float64(4) || in["taxonomies"] != float64(1) {
		t.Fatalf("import = %v", in)
	}
	got, err := db.cms.Entry(db.ctx(), e.ID)
	if err != nil || !reflect.DeepEqual(got.Data["topics"], []string{"git-workflow"}) {
		t.Fatalf("imported entry = %+v, %v", got, err)
	}
	if g, err := db.cms.Global(db.ctx(), "home"); err != nil || !reflect.DeepEqual(g.Data["featured_tags"], []string{"git-workflow"}) {
		t.Fatalf("imported home = %+v, %v", g, err)
	}
	list := db.revisions(t, content.EntrySubject("blog", e.ID))
	if len(list) != 2 || list[0].Message != `Term "workflow" renamed to "git-workflow"` {
		t.Fatalf("imported revisions = %+v", list)
	}
	if problems := db.cms.Problems(db.ctx()); len(problems) != 0 {
		t.Errorf("problems after the import = %v", problems)
	}
}
