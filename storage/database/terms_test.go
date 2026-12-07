package database_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
)

func TestTermsMigration(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		has, err := schema.HasColumns(ctx, database.TermTable, "taxonomy", "slug", "title", "data", "created_at", "updated_at")
		if err != nil || !has {
			t.Fatalf("HasColumns = %v, %v; want the migration to create %s", has, err, database.TermTable)
		}
		cols, err := schema.Columns(ctx, database.TermTable)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cols {
			if c.Nullable {
				t.Errorf("%s is nullable", c.Name)
			}
		}
		// The primary key keeps one row per term.
		q := conn.Dialect().Quote
		insert := "insert into " + q(database.TermTable) + " (" + q("taxonomy") + ", " + q("slug") + ", " + q("title") + ", " + q("data") + ", " + q("created_at") + ", " + q("updated_at") + ") values ('tags', 'go', '', '{}', ?, ?)"
		if _, err := db.Exec(ctx, insert, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, insert, time.Now(), time.Now()); !db.IsUniqueViolation(err) {
			t.Errorf("a second row for tags/go: got %v, want a unique violation", err)
		}
		if d := conn.Dialect(); d == db.MySQL || d == db.MariaDB {
			collations, err := db.Select[string](ctx, "select concat(column_name, '=', coalesce(collation_name, '')) from information_schema.columns where table_schema = database() and table_name = ? and column_name in ('taxonomy', 'slug') order by column_name", database.TermTable)
			if err != nil {
				t.Fatal(err)
			}
			c := map[db.Dialect]string{db.MySQL: "utf8mb4_0900_bin", db.MariaDB: "utf8mb4_nopad_bin"}[d]
			if got, want := strings.Join(collations, " "), "slug="+c+" taxonomy="+c; got != want {
				t.Errorf("text column collations: %s, want %s", got, want)
			}
		}
	})
}

// TestCountItemsRunsInSQL checks that counting a terms field's items runs
// as one SQL query while its stored values are lists of distinct valid
// slugs, and in memory, with the same answer, once one is not.
func TestCountItemsRunsInSQL(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		bp := &content.Blueprint{Handle: "article", Fields: []content.Field{
			{Handle: "title", Type: "text"},
			{Handle: "topics", Type: "terms", Config: map[string]any{"taxonomy": "topics"}},
		}}
		if err := store.Blueprints().Save(ctx, bp); err != nil {
			t.Fatal(err)
		}
		if err := store.Collections().Save(ctx, &content.Collection{Handle: "articles", Blueprint: "article"}); err != nil {
			t.Fatal(err)
		}
		for slug, topics := range map[string][]string{"a": {"go", "laravel-go"}, "b": {"go"}, "c": {}, "d": {"cms", "go"}} {
			if err := store.Entries().Save(ctx, &content.Entry{Collection: "articles", Slug: slug, Status: content.StatusPublished, Data: map[string]any{"title": slug, "topics": topics}}); err != nil {
				t.Fatal(err)
			}
		}
		check := func(q content.EntryQuery, field string, wantSQL bool, want map[string]int) {
			t.Helper()
			got, err := store.Entries().CountItems(ctx, q, field)
			if err != nil {
				t.Fatal(err)
			}
			if inSQL != wantSQL {
				t.Errorf("CountItems(%s): ran in SQL = %v, want %v", field, inSQL, wantSQL)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("CountItems(%s) = %v, want %v", field, got, want)
			}
		}
		articles := content.NewQuery("articles")
		check(articles, "topics", true, map[string]int{"go": 3, "laravel-go": 1, "cms": 1})
		check(articles.Where("topics", content.Contains, "cms"), "topics", true, map[string]int{"go": 1, "cms": 1})
		check(articles.Where("title", content.In, []string{"a", "b"}), "topics", true, map[string]int{"go": 2, "laravel-go": 1})

		// A hand-written value the terms field type would change: a
		// single string, which it makes a list, and a list with a
		// duplicate and an item that is not a slug.
		for slug, topics := range map[string]any{"e": "Go Lang", "f": []any{"Go", "go"}} {
			if err := store.Entries().Save(ctx, &content.Entry{Collection: "articles", Slug: slug, Data: map[string]any{"title": slug, "topics": topics}}); err != nil {
				t.Fatal(err)
			}
		}
		check(articles, "topics", false, map[string]int{"go": 4, "laravel-go": 1, "cms": 1, "go-lang": 1})
		check(articles.Where("title", content.Eq, "a"), "topics", false, map[string]int{"go": 1, "laravel-go": 1})
	})
}
