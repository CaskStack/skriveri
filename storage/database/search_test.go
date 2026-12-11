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

// withField returns the compound blueprint with the field handle made
// into f, or left out when f is nil.
func withField(handle string, f *content.Field) *content.Blueprint {
	bp := storagetest.CompoundBlueprint()
	var fields []content.Field
	for _, g := range bp.Fields {
		switch {
		case g.Handle != handle:
			fields = append(fields, g)
		case f != nil:
			fields = append(fields, *f)
		}
	}
	bp.Fields = fields
	return bp
}

// TestSearchAFieldThatStoppedBeingCompound checks rows indexed while a
// field was a replicator, whose search column still holds the nested text
// under the field's key: once the field is a text field, or is gone, a
// search naming it runs in memory and finds what the evaluator finds
// (nothing, since the value is a list), until a save or Reindex drops the
// stale strings and the search runs in SQL again.
func TestSearchAFieldThatStoppedBeingCompound(t *testing.T) {
	for name, f := range map[string]*content.Field{"now text": {Handle: "blocks", Type: "text"}, "removed": nil} {
		t.Run(name, func(t *testing.T) {
			dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
				var inSQL bool
				store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
				entries := store.Entries().(*database.Entries)
				configureStructured(t, ctx, store)
				for _, slug := range []string{"alpha", "beta"} {
					data := storagetest.CompoundData()
					if slug == "beta" {
						delete(data, "blocks")
					}
					if err := entries.Save(ctx, &content.Entry{Collection: "structured", Slug: slug, Data: data}); err != nil {
						t.Fatal(err)
					}
				}
				q := content.NewQuery("structured").WithSearch("night manager", "title", "blocks")
				check := func(when string, wantSQL bool) {
					t.Helper()
					got, err := entries.Query(ctx, q)
					if err != nil || len(got) != 0 || inSQL != wantSQL {
						t.Errorf("%s: search %q = %s, %v (in SQL %v); want [] (in SQL %v)", when, q.Search, slugList(got), err, inSQL, wantSQL)
					}
					if n, err := entries.Count(ctx, q); err != nil || n != 0 {
						t.Errorf("%s: Count = %d, %v", when, n, err)
					}
				}
				if got, err := entries.Query(ctx, q); err != nil || slugList(got) != "[alpha]" || !inSQL {
					t.Fatalf("as a replicator: %s, %v (in SQL %v)", slugList(got), err, inSQL)
				}
				if err := store.Blueprints().Save(ctx, withField("blocks", f)); err != nil {
					t.Fatal(err)
				}
				check("after the change", false)
				// Both rows hold a fingerprint for blocks, which beta
				// left empty.
				if n, err := entries.Reindex(ctx, "structured"); err != nil || n != 2 {
					t.Errorf("Reindex = %d, %v; want 2 rows changed", n, err)
				}
				check("after reindexing", true)
			})
		})
	}
}

// TestReindexNoticesABlueprintChangedWhileItRuns checks that a blueprint
// changed under a running Reindex is reported, not passed over: the rows
// indexed with the old definition still search correctly, in memory, and
// a second run catches them up.
func TestReindexNoticesABlueprintChangedWhileItRuns(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		var change func()
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }), database.WithReindexBatchHook(func() {
			if change != nil {
				change()
				change = nil
			}
		}))
		entries := store.Entries().(*database.Entries)
		configureStructured(t, ctx, store)
		if err := entries.Save(ctx, &content.Entry{Collection: "structured", Slug: "alpha", Data: storagetest.CompoundData()}); err != nil {
			t.Fatal(err)
		}
		// Make the row stale, then change the blueprint again while the
		// run that would catch it up is going.
		bp := storagetest.CompoundBlueprint()
		bp.Fields[1].Fields = append(bp.Fields[1].Fields, content.Field{Handle: "zip", Type: "text"})
		if err := store.Blueprints().Save(ctx, bp); err != nil {
			t.Fatal(err)
		}
		change = func() {
			bp.Fields[1].Fields = append(bp.Fields[1].Fields, content.Field{Handle: "region", Type: "text"})
			if err := store.Blueprints().Save(ctx, bp); err != nil {
				t.Error(err)
			}
		}
		n, err := entries.Reindex(ctx, "structured")
		var changed *database.BlueprintChangedError
		if !errors.As(err, &changed) || changed.Collection != "structured" || n != 1 {
			t.Fatalf("Reindex = %d, %v; want 1 and a *BlueprintChangedError for structured", n, err)
		}
		q := content.NewQuery("structured").WithSearch("oslo", "address")
		if got, err := entries.Query(ctx, q); err != nil || slugList(got) != "[alpha]" || inSQL {
			t.Errorf("after the interrupted run: %s, %v (in SQL %v); want [alpha] in memory", slugList(got), err, inSQL)
		}
		if n, err := entries.Reindex(ctx, "structured"); err != nil || n != 1 {
			t.Errorf("Reindex again = %d, %v; want 1", n, err)
		}
		if got, err := entries.Query(ctx, q); err != nil || slugList(got) != "[alpha]" || !inSQL {
			t.Errorf("after the second run: %s, %v (in SQL %v); want [alpha] in SQL", slugList(got), err, inSQL)
		}
	})
}
