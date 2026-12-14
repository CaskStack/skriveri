package storagetest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func testNavigations(t *testing.T, store storage.Store, ctx context.Context) {
	repo := store.Navigations()
	n := &content.Navigation{Handle: "main", Title: "Menu", Items: []content.NavigationItem{
		{Label: "Home", URL: "/", Children: []content.NavigationItem{{Entry: content.NewID(), Data: map[string]any{"badge": "new"}}}},
		{Label: "Contact", URL: "#contact"},
	}}
	fr := n.Clone()
	fr.Site = "fr"
	fr.Items[0].Label = "Accueil"
	for _, m := range []*content.Navigation{fr, n} {
		if err := repo.Save(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	all, err := repo.All(ctx)
	if err != nil || !reflect.DeepEqual(all, []*content.Navigation{n, fr}) {
		t.Fatalf("All() = %+v, %v", all, err)
	}
	all[0].Items[0].Children[0].Data["badge"] = "changed"
	for range 2 {
		got, err := repo.Find(ctx, "main", "")
		if err != nil || !reflect.DeepEqual(got, n) {
			t.Fatalf("Find() = %+v, %v", got, err)
		}
		got.Items[0].Children[0].Data["badge"] = "changed"
	}
	bad := fr.Clone()
	bad.Items[0].URL = "javascript:void(0)"
	var invalid *content.ConfigError
	if err := repo.Save(ctx, bad); !errors.As(err, &invalid) {
		t.Fatalf("unsafe save: %v", err)
	}
	if err := repo.Delete(ctx, "main", ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, "main", ""); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := repo.Find(ctx, "main", ""); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("deleted menu: %v", err)
	}
	if got, err := repo.Find(ctx, "main", "fr"); err != nil || !reflect.DeepEqual(got, fr) {
		t.Fatalf("other site changed: %+v, %v", got, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := repo.Delete(canceled, "main", "fr"); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled delete: %v", err)
	}
}
