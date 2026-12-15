package database_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// TestFullTextQueryPlan exercises the native predicate and its fallback
// through queries, counts and a grouped count on every supported engine.
func TestFullTextQueryPlan(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		configureStructured(t, ctx, store)
		entries := store.Entries().(*database.Entries)
		for _, slug := range []string{"blue", "other"} {
			data := storagetest.CompoundData()
			data["title"] = "Åpen café"
			data["tags"] = []string{slug}
			if slug == "other" {
				delete(data, "blocks")
			}
			if err := entries.Save(ctx, &content.Entry{Collection: "structured", Slug: slug, Data: data}); err != nil {
				t.Fatal(err)
			}
		}

		base := content.NewQuery("structured").WithFullText(true)
		query := base.WithSearch("CAFÉ + (night) the 🫐 ÅPEN 1", "slug", "title", "blocks")
		check := func(q content.EntryQuery, want string, wantSQL bool) {
			t.Helper()
			got, err := entries.Query(ctx, q)
			if err != nil || slugList(got) != "["+want+"]" || inSQL != wantSQL {
				t.Errorf("query %q in %v: %s, %v (in SQL %v), want [%s] (in SQL %v)", q.Search, q.Searched(), slugList(got), err, inSQL, want, wantSQL)
			}
			if n, err := entries.Count(ctx, q); err != nil || n != len(got) || inSQL != wantSQL {
				t.Errorf("count %q in %v: %d, %v (in SQL %v)", q.Search, q.Searched(), n, err, inSQL)
			}
		}
		check(query, "", true) // Every word, including the one-digit number.
		query.Search = "CAFÉ + (night) the 🫐 ÅPEN"
		check(query, "blue", true)
		check(base.WithSearch("cafe", "title"), "", true)
		check(base.WithSearch("caf", "title"), "", true)
		check(base.WithSearch("manager", "blocks"), "blue", true)
		check(base.WithSearch("--- ***", "title"), "", true)
		check(base.WithSearch("newsletter night", "blocks"), "", true)
		check(base.WithSearch("newsletter night", "blocks").WithSearchHidden(true), "blue", true)
		check(base.WithSearch("blue published", "slug", "status"), "blue", true)
		if n, err := entries.CountItems(ctx, query, "tags"); err != nil || !inSQL || n["blue"] != 1 || len(n) != 1 {
			t.Errorf("full-text grouped count = %v, %v (in SQL %v)", n, err, inSQL)
		}

		// An unrelated stale row still needs checking before SQL can
		// exclude it. Upgrading the index restores native execution.
		if _, err := db.Exec(ctx, "update "+database.Table+" set search_words = null where slug = ?", "other"); err != nil {
			t.Fatal(err)
		}
		check(query, "blue", false)
		if n, err := entries.Reindex(ctx, "structured"); err != nil || n != 1 {
			t.Fatalf("reindex = %d, %v, want 1", n, err)
		}
		check(query, "blue", true)
		if err := store.Blueprints().Save(ctx, withField("blocks", nil)); err != nil {
			t.Fatal(err)
		}
		check(query, "", false)
		if n, err := entries.Reindex(ctx, "structured"); err != nil || n != 2 {
			t.Fatalf("reindex = %d, %v, want 2", n, err)
		}
		check(query, "", true)

		// SQL engine limits never truncate the query.
		var many strings.Builder
		for i := range 65 {
			fmt.Fprintf(&many, "word%d ", i)
		}
		e, err := entries.FindBySlug(ctx, "structured", "blue")
		if err != nil {
			t.Fatal(err)
		}
		e.Data["title"] = many.String()
		if err := entries.Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		check(base.WithSearch(many.String()), "blue", false)
		check(base.WithSearch(many.String()+"missing"), "", false)

		// Oversized documents stay searchable, even at their tail.
		for i := 65; i < 8000; i++ {
			fmt.Fprintf(&many, "word%d ", i)
		}
		e.Data["title"] = many.String()
		if err := entries.Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		check(base.WithSearch("word7999"), "blue", false)
		e.Data["title"] = "Short"
		if err := entries.Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		check(base.WithSearch("word7999"), "", true)
		check(base.WithSearch("short"), "blue", true)
	})
}

func TestFullTextUncommittedEntry(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		q := content.NewQuery("blog").WithFullText(true).WithSearch("uncommitted")
		if err := db.Transaction(ctx, func(tx context.Context) error {
			if err := store.Entries().Save(tx, &content.Entry{Collection: "blog", Slug: "post", Data: map[string]any{"title": "Uncommitted"}}); err != nil {
				return err
			}
			// InnoDB only indexes committed changes.
			wantSQL := conn.Dialect() != db.MySQL && conn.Dialect() != db.MariaDB
			if n, err := store.Entries().Count(tx, q); err != nil || n != 1 || inSQL != wantSQL {
				return fmt.Errorf("uncommitted count = %d, %v (in SQL %v, want %v)", n, err, inSQL, wantSQL)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if n, err := store.Entries().Count(ctx, q); err != nil || n != 1 || !inSQL {
			t.Errorf("committed count = %d, %v (in SQL %v)", n, err, inSQL)
		}
	})
}
