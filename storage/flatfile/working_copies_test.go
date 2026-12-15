package flatfile_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestWorkingCopyLockAcrossStores(t *testing.T) {
	root := filepath.Join(t.TempDir(), "content")
	open := func() storage.WorkingCopyRepository {
		s, err := flatfile.Open(root, flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s.Entries().(storage.WorkingCopyRepository)
	}
	a, b := open(), open()
	ctx, id := t.Context(), content.NewID()
	w := &content.WorkingCopy{Entry: &content.Entry{ID: id}, Base: "live", Version: "first"}
	if err := a.SaveWorkingCopy(ctx, w, ""); err != nil {
		t.Fatal(err)
	}
	err := b.CommitWorkingCopy(ctx, id, "first", func(tx context.Context) error {
		w.Version = "second"
		if err := a.SaveWorkingCopy(tx, w, "first"); !errors.Is(err, storage.ErrWorkingCopyConflict) {
			t.Fatalf("edit during publication: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.FindWorkingCopy(ctx, id); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("after commit: %v", err)
	}
}
