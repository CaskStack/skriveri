package database_test

import (
	"context"
	"errors"
	"testing"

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
