package skriveri_test

import (
	"path/filepath"
	"slices"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/migrations"
)

func TestDoctorReportsMissingSearchMigrationWithoutWriting(t *testing.T) {
	t.Parallel()
	s := newSite(t, withSQLite, laraveltest.Env(map[string]string{
		"SKRIVERI_DRIVER": "database",
		"DATABASE_URL":    "sqlite://" + filepath.Join(t.TempDir(), "legacy.sqlite"),
	}))
	ctx := s.ctx()
	at := slices.IndexFunc(migrations.All, func(m db.Migration) bool {
		return m.Name == "2026_12_16_000000_add_skriveri_entry_full_text"
	})
	if at <= 0 {
		t.Fatal("missing full-text migration")
	}
	if _, err := (db.Migrator{DB: db.From(ctx), Migrations: migrations.All[:at]}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s.Command("skriveri:doctor --json").AssertExitCode(1).
		AssertOutputContains("search_words").
		AssertOutputContains("run migrate").
		AssertOutputContains("skriveri:search:reindex")
	if has, err := schema.HasColumn(ctx, database.Table, "search_words"); err != nil || has {
		t.Fatalf("search_words after doctor = %v, %v", has, err)
	}
	s.Command("migrate --force").AssertSuccessful()
	s.Command("skriveri:search:reindex").AssertSuccessful()
	s.Command("skriveri:doctor").AssertSuccessful()
	e := s.post(t, "restored", "Recovered", "")
	found, n, err := s.cms.SearchEntries(ctx, content.NewQuery("blog").WithFullText(true), "Recovered")
	if err != nil || n != 1 || len(found) != 1 || found[0].ID != e.ID {
		t.Fatalf("search after migration = %v, %d, %v", found, n, err)
	}
	if _, err := db.Exec(ctx, "drop trigger skriveri_words_update"); err != nil {
		t.Fatal(err)
	}
	s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("incomplete full-text index")
}
