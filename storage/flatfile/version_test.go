package flatfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// A protected write checks the file on disk, so a change another process
// made since the last scan is a conflict, not silently replaced.
func TestEntryVersionChecksFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := t.Context()
	e := &content.Entry{Collection: "blog", Slug: "hello", Date: fixedNow, Data: map[string]any{"title": "Hello"}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	found, err := s.Entries().Find(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	version := storage.EntryVersion(found)
	path := filepath.Join(dir, "collections", "blog", "hello.md")
	raw := read(t, path)
	if !strings.Contains(raw, "title: Hello") {
		t.Fatalf("unexpected file at %s:\n%s", path, raw)
	}

	// The same bytes, unchanged on disk: the protected save passes.
	edit := found.Clone()
	edit.Data["title"] = "Mine"
	protected := storage.WithExpectedVersion(ctx, version)
	if err := s.Entries().Save(protected, edit.Clone()); err != nil {
		t.Fatalf("protected save of an unchanged file: %v", err)
	}
	found, err = s.Entries().Find(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	version = storage.EntryVersion(found)
	protected = storage.WithExpectedVersion(ctx, version)

	// Another process edits the file; this store has not rescanned.
	theirs := strings.Replace(read(t, path), "title: Mine", "title: Theirs", 1)
	write(t, path, theirs)
	edit = found.Clone()
	edit.Data["title"] = "Mine again"
	if err := s.Entries().Save(protected, edit); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("save over another writer's change: got %v, want a version conflict", err)
	}
	if got := read(t, path); got != theirs {
		t.Fatalf("the other writer's file was replaced:\n%s", got)
	}
	if err := s.Entries().Delete(protected, e.ID); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("delete after another writer's change: got %v, want a version conflict", err)
	}

	// Another process removes the file.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.Entries().Save(protected, found.Clone()); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("save after another writer removed the file: got %v, want a version conflict", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the removed file was written again: %v", err)
	}
}

// Terms and global values check their files on disk too.
func TestTermAndGlobalVersionsCheckFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := openTaxonomies(t, dir)
	ctx := t.Context()
	if err := s.Terms().Save(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"}); err != nil {
		t.Fatal(err)
	}
	term, err := s.Terms().Find(ctx, "tags", "go")
	if err != nil {
		t.Fatal(err)
	}
	protected := storage.WithExpectedVersion(ctx, storage.TermVersion(term))
	path := filepath.Join(dir, "taxonomies", "tags", "go.md")
	theirs := strings.Replace(read(t, path), "title: Go", "title: Theirs", 1)
	write(t, path, theirs)
	mine := term.Clone()
	mine.Title = "Mine"
	if err := s.Terms().Save(protected, mine); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("term save over another writer's change: got %v, want a version conflict", err)
	}
	if err := s.Terms().Delete(protected, "tags", "go"); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("term delete after another writer's change: got %v, want a version conflict", err)
	}
	if got := read(t, path); got != theirs {
		t.Fatalf("the other writer's term file was replaced:\n%s", got)
	}

	gdir := t.TempDir()
	g := openGlobals(t, gdir)
	if err := g.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": "Mine"}}); err != nil {
		t.Fatal(err)
	}
	values, err := g.Globals().Find(ctx, "site")
	if err != nil {
		t.Fatal(err)
	}
	protected = storage.WithExpectedVersion(ctx, storage.GlobalVersion(values))
	unchanged := values.Clone()
	unchanged.Data["site_name"] = "Mine, edited"
	if err := g.Globals().Save(protected, unchanged); err != nil {
		t.Fatalf("protected global save of an unchanged file: %v", err)
	}
	values, err = g.Globals().Find(ctx, "site")
	if err != nil {
		t.Fatal(err)
	}
	protected = storage.WithExpectedVersion(ctx, storage.GlobalVersion(values))
	gpath := filepath.Join(gdir, "globals", "site", "values.yaml")
	write(t, gpath, "site_name: Theirs\n")
	edit := values.Clone()
	edit.Data["site_name"] = "Mine again"
	if err := g.Globals().Save(protected, edit); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("global save over another writer's change: got %v, want a version conflict", err)
	}
	if got := read(t, gpath); got != "site_name: Theirs\n" {
		t.Fatalf("the other writer's values file was replaced:\n%s", got)
	}
}
