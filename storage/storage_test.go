package storage_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// countingEntries is an entry repository that only counts.
type countingEntries struct {
	storage.EntryRepository
	n      int
	err    error
	closed bool
}

func (r *countingEntries) Count(ctx context.Context, q content.EntryQuery) (int, error) {
	return r.n, r.err
}

func (r *countingEntries) Close() error {
	r.closed = true
	return nil
}

func openFlat(t *testing.T, opts ...flatfile.Option) *flatfile.Store {
	t.Helper()
	s, err := flatfile.Open(t.TempDir(), append([]flatfile.Option{flatfile.WithoutWatching()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCompose(t *testing.T) {
	ctx := t.Context()
	config := openFlat(t, flatfile.WithoutEntries())
	entries := &countingEntries{n: 2}
	store := storage.Compose(config, entries)
	if err := store.Collections().Save(ctx, &content.Collection{Handle: "pages"}); err != nil {
		t.Fatal(err)
	}
	if store.Entries() != entries {
		t.Errorf("Entries() is not the given repository")
	}
	if err := store.Blueprints().Save(ctx, storagetest.PageBlueprint()); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Blueprints().Find(ctx, "page"); err != nil {
		t.Errorf("Blueprints() does not write to the config store: %v", err)
	}

	err := store.Collections().Delete(ctx, "pages")
	if !errors.Is(err, storage.ErrCollectionNotEmpty) {
		t.Errorf("Delete with entries: got %v, want ErrCollectionNotEmpty", err)
	}
	entries.n, entries.err = 0, errors.New("database down")
	if err := store.Collections().Delete(ctx, "pages"); err == nil || errors.Is(err, storage.ErrCollectionNotEmpty) {
		t.Errorf("Delete when counting fails: got %v", err)
	}
	if _, err := store.Collections().Find(ctx, "pages"); err != nil {
		t.Fatalf("a refused Delete removed the collection: %v", err)
	}
	entries.err = nil
	if err := store.Collections().Delete(ctx, "pages"); err != nil {
		t.Errorf("Delete without entries: %v", err)
	}
	if err := store.Collections().Delete(ctx, "pages"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("Delete twice: got %v, want ErrNotFound", err)
	}
	if err := store.Close(); err != nil || !entries.closed {
		t.Errorf("Close = %v, closed entries = %v", err, entries.closed)
	}
}

func TestCopy(t *testing.T) {
	ctx := t.Context()
	src := openFlat(t)
	for _, b := range []*content.Blueprint{storagetest.BlogBlueprint(), storagetest.PageBlueprint()} {
		if err := src.Blueprints().Save(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []*content.Collection{{Handle: "blog", Dated: true}, {Handle: "pages", Blueprint: "page"}, {Handle: "empty", Blueprint: "page"}} {
		if err := src.Collections().Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	const blogPosts = 520 // More than one page of Copy's reads.
	want := map[string]*content.Entry{}
	for i := range blogPosts + 3 {
		e := &content.Entry{Collection: "blog", Slug: fmt.Sprintf("post-%d", i), Data: map[string]any{"title": fmt.Sprint(i), "views": int64(i)}, CreatedAt: time.Date(2021, 1, 1, 0, 0, i, 0, time.UTC)}
		if i >= blogPosts {
			e.Collection, e.Status, e.Data = "pages", content.StatusDraft, map[string]any{"title": "Page"}
		}
		if err := src.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		want[e.ID] = e
	}

	dst := openFlat(t)
	n, err := storage.Copy(ctx, dst, src)
	if err != nil || n != len(want) {
		t.Fatalf("Copy = %d, %v; want %d", n, err, len(want))
	}
	for id, w := range want {
		got, err := dst.Entries().Find(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Slug != w.Slug || got.Collection != w.Collection || got.Status != w.Status || !got.CreatedAt.Equal(w.CreatedAt) || !reflect.DeepEqual(got.Data, w.Data) {
			t.Fatalf("copied entry %s = %+v, want %+v", id, got, w)
		}
	}
	for _, h := range []string{"blog", "pages", "empty"} {
		if _, err := dst.Collections().Find(ctx, h); err != nil {
			t.Errorf("collection %s was not copied: %v", h, err)
		}
	}
	// Copying again updates the same entries.
	if n, err := storage.Copy(ctx, dst, src); err != nil || n != len(want) {
		t.Fatalf("second Copy = %d, %v", n, err)
	}
	if c, _ := dst.Entries().Count(ctx, content.NewQuery("blog")); c != blogPosts {
		t.Errorf("blog has %d entries after copying twice, want %d", c, blogPosts)
	}

	// A slug that another entry holds in dst stops the copy.
	clash := openFlat(t)
	if _, err := storage.Copy(ctx, clash, openFlat(t)); err != nil {
		t.Fatal(err)
	}
	if err := clash.Collections().Save(ctx, &content.Collection{Handle: "pages", Blueprint: "page"}); err != nil {
		t.Fatal(err)
	}
	if err := clash.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "post-520"}); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Copy(ctx, clash, src); !errors.Is(err, storage.ErrSlugTaken) {
		t.Errorf("Copy onto a taken slug: got %v, want ErrSlugTaken", err)
	}
}

// TestComposeForms checks that a composed store's forms are the
// configuration store's.
func TestComposeForms(t *testing.T) {
	ctx := t.Context()
	config := openFlat(t, flatfile.WithoutEntries())
	store := storage.Compose(config, openFlat(t).Entries())
	form, err := content.ParseForm("contact", []byte("title: Contact\nfields:\n  - handle: name\n    type: text\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Forms().Save(ctx, form); err != nil {
		t.Fatal(err)
	}
	if got, err := config.Forms().Find(ctx, "contact"); err != nil || got.Title != "Contact" {
		t.Fatalf("the configuration store's form = %+v, %v", got, err)
	}
	if err := store.Forms().Delete(ctx, "contact"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Forms().Find(ctx, "contact"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("after deleting through the composed store, the configuration store has the form: %v", err)
	}
}

// TestCopyForms checks that Copy copies form definitions, replaces ones
// with the same handle, leaves others alone, and does not copy
// submissions.
func TestCopyForms(t *testing.T) {
	ctx := t.Context()
	src, dst := openFlat(t), openFlat(t)
	for handle, text := range map[string]string{
		"contact":    "title: Contact\nfields:\n  - handle: name\n    type: text\n",
		"newsletter": "title: Newsletter\nsections:\n  - display: Sign up\n    fields:\n      - handle: email\n        type: email\n",
	} {
		form, err := content.ParseForm(handle, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if err := src.Forms().Save(ctx, form); err != nil {
			t.Fatal(err)
		}
	}
	old, _ := content.ParseForm("contact", []byte("title: Old\n"))
	other, _ := content.ParseForm("other", []byte("title: Other\n"))
	for _, f := range []*content.Form{old, other} {
		if err := dst.Forms().Save(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := storage.Copy(ctx, dst, src); err != nil {
		t.Fatal(err)
	}
	all, err := dst.Forms().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range all {
		got = append(got, f.Handle+":"+f.Title)
	}
	if !reflect.DeepEqual(got, []string{"contact:Contact", "newsletter:Newsletter", "other:Other"}) {
		t.Errorf("forms after Copy = %v", got)
	}
	want, _ := src.Forms().Find(ctx, "newsletter")
	have, _ := dst.Forms().Find(ctx, "newsletter")
	a, _ := want.EncodeYAML()
	b, _ := have.EncodeYAML()
	if string(a) != string(b) {
		t.Errorf("a copied form differs:\n%s\nwant\n%s", b, a)
	}
}
