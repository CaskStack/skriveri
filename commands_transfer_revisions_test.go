package skriveri_test

import (
	"os"
	"path/filepath"
	"testing"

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

	db.Command("skriveri:import " + export + " --with-revisions --revisions-path=" + filepath.Join(t.TempDir(), "none")).AssertExitCode(2)
}
