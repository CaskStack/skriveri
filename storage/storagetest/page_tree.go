package storagetest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func testPageTrees(t *testing.T, store storage.Store, ctx context.Context) {
	repo := store.PageTrees()
	tree := &content.PageTree{Collection: "pages", Items: []content.PageTreeItem{
		{Entry: content.NewID(), Children: []content.PageTreeItem{{Entry: content.NewID()}}},
		{Entry: content.NewID()},
	}}
	fr := tree.Clone()
	fr.Site = "fr"
	fr.Items[0].Entry = content.NewID()
	for _, definition := range []*content.PageTree{fr, tree} {
		if err := repo.Save(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}
	all, err := repo.All(ctx)
	if err != nil || !reflect.DeepEqual(all, []*content.PageTree{tree, fr}) {
		t.Fatalf("All() = %+v, %v", all, err)
	}
	all[0].Items[0].Children[0].Entry = "changed"
	for range 2 {
		got, err := repo.Find(ctx, "pages", "")
		if err != nil || !reflect.DeepEqual(got, tree) {
			t.Fatalf("Find() = %+v, %v", got, err)
		}
		got.Items[0].Children[0].Entry = "changed"
	}
	bad := fr.Clone()
	bad.Items[0].Children[0].Entry = bad.Items[0].Entry
	var invalid *content.ConfigError
	if err := repo.Save(ctx, bad); !errors.As(err, &invalid) {
		t.Fatalf("duplicate save: %v", err)
	}
	if err := repo.Delete(ctx, "pages", ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, "pages", ""); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := repo.Find(ctx, "pages", ""); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("deleted tree: %v", err)
	}
	if got, err := repo.Find(ctx, "pages", "fr"); err != nil || !reflect.DeepEqual(got, fr) {
		t.Fatalf("other site changed: %+v, %v", got, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.Delete(canceled, "pages", "fr"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled delete: %v", err)
	}
}
