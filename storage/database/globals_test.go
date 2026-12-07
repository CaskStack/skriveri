package database_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// TestGlobalsRoundTrip copies global sets and their values from flat files
// to the database and back, and gets the same values file back, byte for
// byte, on every database.
func TestGlobalsRoundTrip(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		dir := t.TempDir()
		src, err := flatfile.Open(dir, flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		bp := storagetest.SiteBlueprint()
		if err := src.Blueprints().Save(ctx, bp); err != nil {
			t.Fatal(err)
		}
		for _, g := range []*content.GlobalSet{{Handle: "site", Title: "Site"}, {Handle: "empty"}} {
			if err := src.GlobalSets().Save(ctx, g); err != nil {
				t.Fatal(err)
			}
		}
		data, err := bp.Validate(content.NewFieldTypes(), map[string]any{
			"site_name":      "Ünïcode & <html>",
			"footer":         "Line one.\n\nLine two, with `code`.",
			"maintenance":    false,
			"socials":        []any{"github", "bluesky"},
			"launched_on":    "2024-05-01",
			"opens_at":       "2024-05-01T09:30:00+02:00",
			"posts_per_page": 9007199254740993,
			"logo":           []any{"images/logo.png"},
		})
		if err != nil {
			t.Fatal(err)
		}
		data["legacy"] = map[string]any{"kept": true}
		if err := src.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Data: data}); err != nil {
			t.Fatal(err)
		}

		dbStore := database.NewStore(newConfig(t, t.TempDir()))
		if _, err := storage.Copy(ctx, dbStore, src); err != nil {
			t.Fatal(err)
		}
		if rows, err := db.SelectOne[int64](ctx, "select count(*) from "+database.GlobalsTable); err != nil || rows != 1 {
			t.Errorf("the globals table has %d rows (%v), want 1: a set without values has none", rows, err)
		}
		got, err := dbStore.Globals().Find(ctx, "site")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Data, data) {
			t.Errorf("values in the database:\ngot  %#v\nwant %#v", got.Data, data)
		}
		if empty, err := dbStore.Globals().Find(ctx, "empty"); err != nil || len(empty.Data) != 0 {
			t.Errorf("the empty set reads %+v, %v", empty, err)
		}

		out := t.TempDir()
		back, err := flatfile.Open(out, flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		defer back.Close()
		if _, err := storage.Copy(ctx, back, dbStore); err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(dir, "globals", "site", "values.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(out, "globals", "site", "values.yaml")); err != nil || string(b) != string(want) {
			t.Errorf("the values file after the round trip:\n%s\nwant:\n%s (%v)", b, want, err)
		}
		if _, err := os.Stat(filepath.Join(out, "globals", "empty")); !os.IsNotExist(err) {
			t.Errorf("a set without values got a values directory: %v", err)
		}
	})
}
