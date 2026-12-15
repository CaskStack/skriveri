package database_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/migrations"
)

// Upgrade real pre-index rows. A save of an unchanged entry and a batch
// reindex must both fill in the missing projection without changing dates.
func TestFullTextStorageUpgrade(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		at := slices.IndexFunc(migrations.All, func(m db.Migration) bool {
			return m.Name == "2026_12_16_000000_add_skriveri_entry_full_text"
		})
		if at <= 0 {
			t.Fatal("missing full-text migration")
		}
		if _, err := (db.Migrator{DB: conn, Migrations: migrations.All[:at]}).Fresh(ctx); err != nil {
			t.Fatal(err)
		}
		q := conn.Dialect().Quote
		before := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, slug := range []string{"before", "also"} {
			if _, err := db.Exec(ctx, "insert into "+database.Table+" (id, collection, slug, status, data, "+q("search")+", created_at, updated_at) values (?, 'blog', ?, 'published', ?, ?, ?, ?)",
				content.NewID(), slug, `{"title":"Legacy"}`, `{"title":"legacy"}`, before, before); err != nil {
				t.Fatal(err)
			}
		}
		probe := newStore(t, ctx).Entries().(*database.Entries)
		if err := probe.CheckSchema(ctx); err == nil || !strings.Contains(err.Error(), "search_words") {
			t.Fatalf("schema check before migration = %v, want missing search_words", err)
		}
		if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if err := probe.CheckSchema(ctx); err != nil {
			t.Fatalf("schema check after migration: %v", err)
		}
		if has, err := schema.HasIndex(ctx, database.Table, "collection", "site", "status", "date", "id"); err != nil || !has {
			t.Fatalf("missing scope index: %v", err)
		}
		var inSQL bool
		entries := newStore(t, ctx, database.WithPlanObserver(func(sql bool) { inSQL = sql })).Entries().(*database.Entries)
		check := func(words string, want int, sql bool) {
			t.Helper()
			n, err := entries.Count(ctx, content.NewQuery("blog").WithFullText(true).WithSearch(words, "title", "slug", "id", "status"))
			if err != nil || n != want || inSQL != sql {
				t.Fatalf("search %q got %d, %v (SQL %v), want %d (SQL %v)", words, n, err, inSQL, want, sql)
			}
		}
		check("Legacy", 2, false)
		e, err := entries.FindBySlug(ctx, "blog", "before")
		if err != nil {
			t.Fatal(err)
		}
		if err := entries.Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		if !e.UpdatedAt.Equal(before) {
			t.Fatalf("resave changed date to %s", e.UpdatedAt)
		}
		for _, want := range []int{1, 0} {
			if n, err := entries.Reindex(ctx, "blog"); err != nil || n != want {
				t.Fatalf("reindexed %d, %v, want %d", n, err, want)
			}
		}
		check("Legacy", 2, true)
		check(e.ID+" before published", 1, true)
		e.Status = content.StatusDraft
		e.Slug = "after"
		if err := entries.Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		check("before", 0, true)
		check("after draft", 1, true)
		if err := entries.Delete(ctx, e.ID); err != nil {
			t.Fatal(err)
		}
		if conn.Dialect() == db.SQLite {
			if n, err := db.SelectOne[int](ctx, "select count(*) from skriveri_entries_fts"); err != nil || n != 1 {
				t.Fatalf("after delete: FTS contains %d rows, %v", n, err)
			}
		}
	})
}
