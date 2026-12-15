package database_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// Two application instances have no shared Go locks or connection pool.
// Pin their clocks to the same second to exercise content-based checks.
func TestVersionsAcrossConnections(t *testing.T) {
	cfg := db.Config{URL: "sqlite://" + filepath.Join(t.TempDir(), "shared.sqlite")}
	_, a := openMigrated(t, cfg, sqlite.Driver)
	b, err := db.Open(cfg, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	clock := database.WithClock(func() time.Time { return time.Unix(1800000000, 0) })
	ctx := []context.Context{bind(t, a), bind(t, b)}
	stores := []storage.Store{newStore(t, ctx[0], clock), newStore(t, ctx[1], clock)}
	e := &content.Entry{Collection: "pages", Slug: "shared", Data: map[string]any{"title": "Initial"}}
	if err := stores[0].Entries().Save(ctx[0], e); err != nil {
		t.Fatal(err)
	}
	for i, s := range stores {
		if err := s.GlobalSets().Save(ctx[i], &content.GlobalSet{Handle: "footer", Blueprint: "page"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"create global", "edit global", "edit entry"} {
		t.Run(kind, func(t *testing.T) {
			write := make([]func() error, 2)
			for i, s := range stores {
				data := map[string]any{"title": []string{"First", "Second"}[i] + kind}
				if kind == "edit entry" {
					next, err := s.Entries().Find(ctx[i], e.ID)
					if err != nil {
						t.Fatal(err)
					}
					guarded := storage.WithExpectedVersion(ctx[i], storage.EntryVersion(next))
					next.Data = data
					write[i] = func() error { return s.Entries().Save(guarded, next) }
				} else {
					next, err := s.Globals().Find(ctx[i], "footer")
					if err != nil {
						t.Fatal(err)
					}
					guarded := storage.WithExpectedVersion(ctx[i], storage.GlobalVersion(next))
					next.Data = data
					write[i] = func() error { return s.Globals().Save(guarded, next) }
				}
			}
			done := make(chan error, 2)
			for _, save := range write {
				go func() { done <- save() }()
			}
			x, y := <-done, <-done
			if x != nil {
				x, y = y, x
			}
			if x != nil || !errors.Is(y, storage.ErrVersionConflict) {
				t.Fatalf("want a success and a version conflict, got %v, %v", x, y)
			}
		})
	}
}
