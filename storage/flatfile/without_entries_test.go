package flatfile_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestWithoutEntries(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	full := open(t, dir)
	if err := full.Collections().Save(ctx, &content.Collection{Handle: "pages"}); err != nil {
		t.Fatal(err)
	}
	if err := full.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "about"}); err != nil {
		t.Fatal(err)
	}
	// A broken entry file would be a problem for a store that reads entries.
	if err := os.WriteFile(filepath.Join(dir, "collections", "pages", "broken.md"), []byte("---\nid: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := flatfile.Open(dir, flatfile.WithoutEntries(), flatfile.WithDebounce(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if p := s.Problems(); len(p) != 0 {
		t.Errorf("Problems = %v, want none: entry files are not read", p)
	}
	if _, err := s.Collections().Find(ctx, "pages"); err != nil {
		t.Errorf("collection: %v", err)
	}
	if n, err := s.Entries().Count(ctx, content.NewQuery("pages")); err != nil || n != 0 {
		t.Errorf("Count = %d, %v; want 0", n, err)
	}
	if _, err := s.Entries().FindBySlug(ctx, "pages", "about"); err == nil {
		t.Errorf("FindBySlug found an entry file")
	}
	err = s.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "new"})
	if err == nil || !strings.Contains(err.Error(), "WithoutEntries") {
		t.Errorf("Save = %v, want an error naming WithoutEntries", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "new.md")); !os.IsNotExist(err) {
		t.Errorf("Save wrote a file")
	}
	if err := s.Entries().Delete(ctx, content.NewID()); err == nil || !strings.Contains(err.Error(), "WithoutEntries") {
		t.Errorf("Delete = %v, want an error naming WithoutEntries", err)
	}

	// Configuration changes are still watched.
	if err := os.WriteFile(filepath.Join(dir, "collections", "news.yaml"), []byte("title: News\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := s.Collections().Find(ctx, "news"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the watcher did not pick up a new collection file")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if p := s.Problems(); len(p) != 0 {
		t.Errorf("Problems after reload = %v, want none", p)
	}
}

// A handle or slug that could leave the content directory never reaches a
// file path, whatever validation ran before.
func TestNamesThatLeaveTheContentDirectoryAreRefused(t *testing.T) {
	root := t.TempDir()
	store, err := flatfile.Open(filepath.Join(root, "content"), flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := t.Context()

	for _, handle := range []string{"../escape", "a/b", `a\b`, "..", ""} {
		if err := store.Collections().Save(ctx, &content.Collection{Handle: handle, Title: "Escape"}); err == nil {
			t.Errorf("saving a collection with the handle %q succeeded", handle)
		}
		if err := store.Blueprints().Save(ctx, &content.Blueprint{Handle: handle, Title: "Escape"}); err == nil {
			t.Errorf("saving a blueprint with the handle %q succeeded", handle)
		}
	}
	if err := store.Collections().Save(ctx, &content.Collection{Handle: "blog", Title: "Blog"}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"../../escape", "a/b", `a\b`, ".."} {
		if err := store.Entries().Save(ctx, &content.Entry{Collection: "blog", Slug: slug}); err == nil {
			t.Errorf("saving an entry with the slug %q succeeded", slug)
		}
	}

	var found []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			found = append(found, rel)
		}
		return nil
	})
	want := []string{filepath.Join("content", "collections", "blog.yaml")}
	if !slices.Equal(found, want) {
		t.Fatalf("files written: %v, want %v", found, want)
	}
}
