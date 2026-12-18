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

// A protected write that waits for another transaction's row lock gives up
// when its context ends, instead of waiting for the lock however long it
// is held. SQLite takes no row locks, so only the server databases run it.
func TestAWriteWaitingForARowLockCanBeCanceled(t *testing.T) {
	for name, open := range map[string]func(t *testing.T) *db.DB{
		"postgres": func(t *testing.T) *db.DB { _, conn := openPostgres(t, db.Config{}); return conn },
		"mysql":    func(t *testing.T) *db.DB { _, conn := openMySQL(t, mysqlURL, db.Config{}); return conn },
		"mariadb":  func(t *testing.T) *db.DB { _, conn := openMySQL(t, mariadbURL, db.Config{}); return conn },
	} {
		t.Run(name, func(t *testing.T) {
			conn := open(t)
			ctx := bind(t, conn)
			store := newStore(t, ctx)
			e := &content.Entry{Collection: "pages", Slug: "locked", Data: map[string]any{"title": "Locked"}}
			if err := store.Entries().Save(ctx, e); err != nil {
				t.Fatal(err)
			}
			if err := store.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "footer", Blueprint: "page"}); err != nil {
				t.Fatal(err)
			}
			if err := store.Globals().Save(ctx, &content.GlobalValues{Handle: "footer", Data: map[string]any{"title": "Footer"}}); err != nil {
				t.Fatal(err)
			}
			g, err := store.Globals().Find(ctx, "footer")
			if err != nil {
				t.Fatal(err)
			}

			locked, release, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			go func() {
				held <- db.Transaction(ctx, func(tx context.Context) error {
					if _, err := db.Exec(tx, "update skriveri_entries set slug = slug where id = ?", e.ID); err != nil {
						return err
					}
					if _, err := db.Exec(tx, "update skriveri_globals set handle = handle where handle = ?", "footer"); err != nil {
						return err
					}
					close(locked)
					<-release
					return nil
				})
			}()
			select {
			case <-locked:
			case err := <-held:
				t.Fatalf("locking the rows: %v", err)
			}
			defer func() {
				close(release)
				if err := <-held; err != nil {
					t.Errorf("the locking transaction: %v", err)
				}
			}()

			for kind, save := range map[string]func(ctx context.Context) error{
				"entry": func(ctx context.Context) error {
					next := e.Clone()
					next.Data = map[string]any{"title": "Changed"}
					return store.Entries().Save(storage.WithExpectedVersion(ctx, storage.EntryVersion(e)), next)
				},
				"global": func(ctx context.Context) error {
					next := *g
					next.Data = map[string]any{"title": "Changed"}
					return store.Globals().Save(storage.WithExpectedVersion(ctx, storage.GlobalVersion(g)), &next)
				},
			} {
				wait, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
				done := make(chan error, 1)
				go func() { done <- save(wait) }()
				select {
				case err := <-done:
					if err == nil {
						t.Errorf("%s: saved while another transaction held the row", kind)
					}
				case <-time.After(5 * time.Second):
					cancel()
					t.Fatalf("%s: the save still waits for the lock 5 seconds after its context ended", kind)
				}
				cancel()
			}
		})
	}
}
