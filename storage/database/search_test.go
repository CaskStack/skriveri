package database_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/internal/searchindex"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// TestSearchExistingRows checks the search column of rows written before
// it held compound fields' strings, as the migration that added it filled
// it, and of rows saved before their blueprint changed a compound field: a
// search inside a compound field still finds what the evaluator finds, in
// memory, until Reindex (or a save) brings the rows up to date, and then
// runs in SQL.
func TestSearchExistingRows(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		entries := store.Entries().(*database.Entries)
		configureStructured(t, ctx, store)
		for i, title := range []string{"Alpha", "Beta", "Gamma"} {
			data := storagetest.CompoundData()
			data["title"] = title
			if i == 1 {
				data["address"] = map[string]any{"city": "Bergen"}
			}
			if err := entries.Save(ctx, &content.Entry{Collection: "structured", Slug: map[int]string{0: "alpha", 1: "beta", 2: "gamma"}[i], Data: data}); err != nil {
				t.Fatal(err)
			}
		}
		// What the rows held before: top-level strings only.
		type stored struct {
			ID   string `db:"id"`
			Data string `db:"data"`
		}
		rows, err := db.Select[stored](ctx, "select id, data from "+database.Table)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			old, err := searchindex.Build(r.Data, nil)
			if err == nil {
				_, err = db.Exec(ctx, "update "+database.Table+" set search = ? where id = ?", old, r.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
		}

		bergen := content.NewQuery("structured").WithSearch("BERGEN", "title", "address")
		newsletter := content.NewQuery("structured").WithSearch("newsletter", "blocks").WithSearchHidden(true)
		check := func(when string, q content.EntryQuery, want string, wantSQL bool) {
			t.Helper()
			got, err := entries.Query(ctx, q)
			if err != nil {
				t.Fatalf("%s: search %q: %v", when, q.Search, err)
			}
			if slugList(got) != "["+want+"]" || inSQL != wantSQL {
				t.Errorf("%s: search %q in %v = %s (in SQL %v), want [%s] (in SQL %v)", when, q.Search, q.SearchFields, slugList(got), inSQL, want, wantSQL)
			}
			n, err := entries.Count(ctx, q)
			if err != nil || n != len(got) || inSQL != wantSQL {
				t.Errorf("%s: Count of search %q in %v = %d, %v (in SQL %v)", when, q.Search, q.SearchFields, n, err, inSQL)
			}
		}
		check("before reindexing", bergen, "beta", false)
		check("before reindexing", newsletter, "alpha beta gamma", false)
		check("before reindexing", content.NewQuery("structured").WithSearch("gamma"), "gamma", true)

		n, err := entries.Reindex(ctx, "")
		if err != nil || n != 3 {
			t.Fatalf("Reindex = %d, %v; want 3", n, err)
		}
		check("after reindexing", bergen, "beta", true)
		check("after reindexing", newsletter, "alpha beta gamma", true)
		check("after reindexing", newsletter.WithSearchHidden(false), "", true)
		if n, err := entries.Reindex(ctx, "structured"); err != nil || n != 0 {
			t.Errorf("Reindex again = %d, %v; want 0", n, err)
		}
		if _, err := entries.Reindex(ctx, "nope"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Reindex of an unknown collection: %v", err)
		}

		// A label changes nothing a search finds.
		bp := storagetest.CompoundBlueprint()
		bp.Fields[1].Display = "Where"
		if err := store.Blueprints().Save(ctx, bp); err != nil {
			t.Fatal(err)
		}
		check("after relabelling", bergen, "beta", true)

		// A new field in the group does: the rows were indexed with the
		// old definition, so the search runs in memory until each row is
		// saved or reindexed.
		bp.Fields[1].Fields = append(bp.Fields[1].Fields, content.Field{Handle: "zip", Type: "text"})
		if err := store.Blueprints().Save(ctx, bp); err != nil {
			t.Fatal(err)
		}
		check("after a blueprint change", bergen, "beta", false)
		check("after a blueprint change", newsletter, "alpha beta gamma", true)
		beta, err := entries.FindBySlug(ctx, "structured", "beta")
		if err != nil {
			t.Fatal(err)
		}
		if err := entries.Save(ctx, beta); err != nil {
			t.Fatal(err)
		}
		if again, err := entries.Find(ctx, beta.ID); err != nil || !again.UpdatedAt.Equal(beta.UpdatedAt) {
			t.Errorf("saving an unchanged entry changed it: %v", err)
		}
		check("after saving one entry", bergen, "beta", false)
		if n, err := entries.Reindex(ctx, "structured"); err != nil || n != 2 {
			t.Errorf("Reindex after the change = %d, %v; want 2", n, err)
		}
		check("after reindexing again", bergen, "beta", true)
	})
}
