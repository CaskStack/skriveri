package database_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
)

// Roll back both the snapshot deletion and any writes made by the callback.
func TestWorkingCopyTransaction(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		r := database.NewEntries(nil, nil)
		id := content.NewID()
		w := &content.WorkingCopy{Entry: &content.Entry{ID: id}, Base: "live", Version: "old"}
		if err := r.SaveWorkingCopy(ctx, w, ""); err != nil {
			t.Fatal(err)
		}
		rejected := errors.New("after write")
		err := r.CommitWorkingCopy(ctx, id, "old", func(tx context.Context) error {
			w.Version = "new"
			if err := r.SaveWorkingCopy(tx, w, ""); err != nil {
				return err
			}
			return rejected
		})
		if !errors.Is(err, rejected) {
			t.Fatal(err)
		}
		old, err := r.FindWorkingCopy(ctx, id)
		if err != nil || old.Version != "old" {
			t.Fatalf("after rollback got %v, %v", old, err)
		}
	})
}

// A syntactically valid JSON snapshot can still have the wrong shape.
// Exercise the JSON columns on each server as well as SQLite.
func TestWorkingCopyScanKeepsHealthyRows(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		r := database.NewEntries(nil, nil)
		now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
		ids := []string{content.NewID(), content.NewID(), content.NewID()}
		for i, id := range ids {
			w := &content.WorkingCopy{Entry: &content.Entry{ID: id}, Base: "live", Version: "old", PublishAt: now.Add(time.Duration(i-2) * time.Hour)}
			if err := r.SaveWorkingCopy(ctx, w, ""); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(ctx, "update skriveri_working_copies set snapshot = '{}' where entry_id = ?", ids[1]); err != nil {
			t.Fatal(err)
		}
		due, err := r.DueWorkingCopies(ctx, now)
		if err == nil || !strings.Contains(err.Error(), ids[1]) || len(due) != 2 || due[0].Entry.ID != ids[0] || due[1].Entry.ID != ids[2] {
			t.Fatalf("scan after damage: %v %v", due, err)
		}
		if _, err := r.FindWorkingCopy(ctx, ids[1]); err == nil {
			t.Fatal("read damaged snapshot")
		}
	})
}
