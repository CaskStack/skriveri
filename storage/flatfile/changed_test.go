package flatfile_test

import (
	"os"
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

// The store's own saves update the index themselves, so the watcher must not
// reload the whole tree again for the events they cause.
func TestOwnWritesDoNotTriggerReload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "content")
	ctx := t.Context()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	s, err := flatfile.Open(dir, flatfile.WithDebounce(20*time.Millisecond), flatfile.WithContentChanged(func() { calls.Add(1) }))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Collections().Save(ctx, &content.Collection{Handle: "pages", Title: "Pages"}); err != nil {
		t.Fatal(err)
	}
	e := &content.Entry{Collection: "pages", Slug: "first", Data: map[string]any{"title": "First"}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := s.Entries().Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if got := calls.Load(); got != 3 {
		t.Fatalf("got %d notifications, want 3 (one per save or delete, none from the watcher)", got)
	}

	// An external edit is still seen.
	write(t, filepath.Join(dir, "collections", "pages.yaml"), "title: Changed\n")
	eventually(t, "the external edit", func() bool {
		col, err := s.Collections().Find(ctx, "pages")
		return err == nil && col.Title == "Changed"
	})
}

// An own write's events can be split over several quiet periods on a busy
// machine, so a path still explains its events after the watch loop has
// looked once, until the file changes under it.
func TestOwnWritesExplainLateEvents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "content")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := flatfile.Open(dir, flatfile.WithDebounce(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Collections().Save(t.Context(), &content.Collection{Handle: "pages", Title: "Pages"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "collections", "pages.yaml")
	if !flatfile.ExplainsOwnEvent(s, path) {
		t.Fatal("the store's own write was not explained")
	}
	if !flatfile.ExplainsOwnEvent(s, path) {
		t.Fatal("a late event for the store's own write was not explained once the watch loop had looked")
	}
	// Change the size, so the edit shows whatever the clock's resolution.
	write(t, path, "title: Changed by hand\n")
	if flatfile.ExplainsOwnEvent(s, path) {
		t.Fatal("an external edit after the store's write was taken for the store's own")
	}
}
