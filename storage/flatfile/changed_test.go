package flatfile_test

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// Notification must work without a Git observer, including when the
// database driver uses only the configuration half of the store.
func TestContentChanged(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "content")
	ctx := t.Context()
	calls := 0
	s, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithContentChanged(func() { calls++ }))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check := func(err error, want int) {
		t.Helper()
		if err != nil || calls != want {
			t.Fatalf("got %d notifications, %v, want %d", calls, err, want)
		}
	}
	check(nil, 0)
	check(s.Collections().Save(ctx, &content.Collection{Handle: "pages", Title: "Pages"}), 1)
	e := &content.Entry{Collection: "pages", Slug: "first", Data: map[string]any{"title": "First"}}
	check(s.Entries().Save(ctx, e), 2)
	_, err = s.Entries().Find(ctx, e.ID)
	check(err, 2)
	w := &content.WorkingCopy{Entry: e, Base: "live", Version: "first"}
	copies := s.Entries().(storage.WorkingCopyRepository)
	check(copies.SaveWorkingCopy(ctx, w, ""), 2)
	check(copies.DeleteWorkingCopy(ctx, e.ID, w.Version), 2)
	check(s.Entries().Delete(ctx, e.ID), 3)
	check(s.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "tags", Title: "Tags"}), 4)
	check(s.Terms().Save(ctx, &content.Term{Taxonomy: "tags", Slug: "red", Title: "Red"}), 5)
	check(s.Terms().Delete(ctx, "tags", "red"), 6)
	check(s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site"}), 7)
	check(s.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": "First"}}), 8)

	var notified atomic.Bool
	config, err := flatfile.Open(dir, flatfile.WithoutEntries(), flatfile.WithDebounce(10*time.Millisecond), flatfile.WithContentChanged(func() { notified.Store(true) }))
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	write(t, filepath.Join(dir, "collections", "pages.yaml"), "title: Changed\n")
	eventually(t, "a configuration reload notification", func() bool {
		col, err := config.Collections().Find(ctx, "pages")
		return err == nil && col.Title == "Changed" && notified.Load()
	})
}
