package database_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/storagetest"
)

func TestContentChangedAfterCommit(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		calls := 0
		s := newStore(t, ctx, database.WithContentChanged(func() { calls++ }))
		check := func(err error, want int) {
			t.Helper()
			if err != nil || calls != want {
				t.Fatalf("got %d notifications, %v, want %d", calls, err, want)
			}
		}
		e := &content.Entry{Collection: "pages", Slug: "first", Data: map[string]any{"title": "First"}}
		check(s.Entries().Save(ctx, e), 1)
		check(s.Entries().Save(ctx, e), 1)
		w := &content.WorkingCopy{Entry: e, Base: "live", Version: "first"}
		copies := s.Entries().(storage.WorkingCopyRepository)
		check(copies.SaveWorkingCopy(ctx, w, ""), 1)
		check(copies.DeleteWorkingCopy(ctx, e.ID, w.Version), 1)

		// Evicting when the savepoint ends is too early. Another request
		// could repopulate the cache before the publication becomes visible.
		rollback := errors.New("roll back the change")
		err := db.Transaction(ctx, func(tx context.Context) error {
			check(s.Entries().Delete(tx, e.ID), 1)
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
		check(nil, 1)
		e.Data["title"] = "Second"
		check(db.Transaction(ctx, func(tx context.Context) error {
			check(s.Entries().Save(tx, e), 1)
			return nil
		}), 2)
		check(s.Entries().Delete(ctx, e.ID), 3)
		if err := s.Entries().Delete(ctx, e.ID); !errors.Is(err, storage.ErrNotFound) {
			t.Fatal(err)
		}
		check(nil, 3)

		check(s.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "tags", Title: "Tags"}), 3)
		term := &content.Term{Taxonomy: "tags", Slug: "red", Title: "Red"}
		check(s.Terms().Save(ctx, term), 4)
		check(s.Terms().Save(ctx, term), 4)
		term.Title = "Crimson"
		check(s.Terms().Save(ctx, term), 5)
		check(s.Terms().Delete(ctx, "tags", "red"), 6)
		check(s.Blueprints().Save(ctx, storagetest.SiteBlueprint()), 6)
		check(s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site"}), 6)
		g := &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": "First"}}
		check(s.Globals().Save(ctx, g), 7)
		check(s.Globals().Save(ctx, g), 7)
		g.Data["site_name"] = "Second"
		check(s.Globals().Save(ctx, g), 8)
	})
}
