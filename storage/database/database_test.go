package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/migrations"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// configure saves the contract suite's blueprints and its blog and pages
// collections in store.
func configure(t testing.TB, ctx context.Context, store storage.Store) {
	t.Helper()
	for _, b := range []*content.Blueprint{storagetest.BlogBlueprint(), storagetest.PageBlueprint()} {
		if err := store.Blueprints().Save(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []*content.Collection{
		{Handle: "blog", Title: "Blog", Dated: true},
		{Handle: "pages", Title: "Pages", Blueprint: "page"},
	} {
		if err := store.Collections().Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
}

// newStore returns a configured database store.
func newStore(t testing.TB, ctx context.Context, opts ...database.Option) storage.Store {
	t.Helper()
	store := database.NewStore(newConfig(t, t.TempDir()), opts...)
	configure(t, ctx, store)
	return store
}

func validData(t testing.TB, collection string, data map[string]any) map[string]any {
	t.Helper()
	bp := storagetest.BlogBlueprint()
	if collection == "pages" {
		bp = storagetest.PageBlueprint()
	}
	out, err := bp.Validate(content.NewFieldTypes(), data)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMigrations(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		has, err := schema.HasTable(ctx, database.Table)
		if err != nil || !has {
			t.Fatalf("HasTable = %v, %v; want the migration to create %s", has, err, database.Table)
		}
		has, err = schema.HasColumns(ctx, database.Table, "id", "collection", "site", "origin", "slug", "status", "date", "data", "created_at", "updated_at", "search_words")
		if err != nil || !has {
			t.Errorf("HasColumns = %v, %v", has, err)
		}
		if has, err := schema.HasUnique(ctx, database.Table, "collection", "site", "slug"); err != nil || !has {
			t.Errorf("unique index on (collection, site, slug): %v, %v", has, err)
		}
		if has, err := schema.HasUnique(ctx, database.Table, "collection", "slug"); err != nil || has {
			t.Errorf("unique index on (collection, slug) is still there: %v, %v", has, err)
		}
		if has, err := schema.HasIndex(ctx, database.Table, "origin"); err != nil || !has {
			t.Errorf("index on origin: %v, %v", has, err)
		}
		if has, err := schema.HasIndex(ctx, database.Table, "collection", "status", "date"); err != nil || !has {
			t.Errorf("index on (collection, status, date): %v, %v", has, err)
		}
		cols, err := schema.Columns(ctx, database.Table)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cols {
			nullable := c.Name == "date" || c.Name == "search" || c.Name == "search_words" || c.Name == "origin"
			if nullable && !c.Nullable {
				t.Errorf("%s is not nullable", c.Name)
			}
			if !nullable && c.Nullable {
				t.Errorf("%s is nullable", c.Name)
			}
			if conn.Dialect() == db.Postgres && c.Name == "data" && c.Type != "jsonb" {
				t.Errorf("data is %s, want jsonb", c.Type)
			}
		}
		if conn.Dialect() == db.Postgres {
			collations, err := db.Select[string](ctx, "select column_name || '=' || coalesce(collation_name, '') from information_schema.columns where table_schema = current_schema() and table_name = ? and column_name in ('id', 'collection', 'site', 'origin', 'slug', 'status') order by column_name", database.Table)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(collations, " "); got != "collection=C id=C origin=C site=C slug=C status=C" {
				t.Errorf("text column collations: %s, want C for each", got)
			}
		}
		if d := conn.Dialect(); d == db.MySQL || d == db.MariaDB {
			collations, err := db.Select[string](ctx, "select concat(column_name, '=', coalesce(collation_name, '')) from information_schema.columns where table_schema = database() and table_name = ? and column_name in ('id', 'collection', 'site', 'origin', 'slug', 'status') order by column_name", database.Table)
			if err != nil {
				t.Fatal(err)
			}
			c := map[db.Dialect]string{db.MySQL: "utf8mb4_0900_bin", db.MariaDB: "utf8mb4_nopad_bin"}[d]
			if got, want := strings.Join(collations, " "), "collection="+c+" id="+c+" origin="+c+" site="+c+" slug="+c+" status="+c; got != want {
				t.Errorf("text column collations: %s, want %s", got, want)
			}
		}

		// Migrations run once: a second migrate finds nothing to do.
		migrator := db.Migrator{DB: conn, Migrations: migrations.All}
		if n, err := migrator.Migrate(ctx); err != nil || n != 0 {
			t.Errorf("second Migrate ran %d migrations, %v; want 0", n, err)
		}
		// Laravel Go migrations have no down step; migrate:fresh drops the
		// table and runs the migrations again.
		q := conn.Dialect().Quote
		if _, err := db.Exec(ctx, "insert into "+database.Table+" ("+q("id")+", "+q("collection")+", "+q("slug")+", "+q("status")+", "+q("data")+", "+q("created_at")+", "+q("updated_at")+") values (?, 'blog', 'x', 'published', '{}', ?, ?)", content.NewID(), time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
		if n, err := migrator.Fresh(ctx); err != nil || n != len(migrations.All) {
			t.Fatalf("Fresh ran %d migrations, %v", n, err)
		}
		if n, err := db.SelectOne[int64](ctx, "select count(*) from "+database.Table); err != nil || n != 0 {
			t.Errorf("after Fresh the table has %d rows, %v; want 0", n, err)
		}
		if err := schema.Drop(ctx, database.Table); err != nil {
			t.Fatal(err)
		}
		if has, _ := schema.HasTable(ctx, database.Table); has {
			t.Errorf("table still exists after dropping it")
		}
	})
}

func TestMigrateCommand(t *testing.T) {
	client := newApp(t)
	client.Command("migrate:status").AssertSuccessful().AssertOutputContains("2026_12_06_000000_create_skriveri_entries_table")
	if has, err := schema.HasTable(client.Context(), database.Table); err != nil || !has {
		t.Fatalf("migrate did not create %s: %v", database.Table, err)
	}
}

func TestSlugRace(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		store := newStore(t, ctx)
		for round := range 20 {
			slug := fmt.Sprintf("race-%d", round)
			var wg sync.WaitGroup
			saved := make([]*content.Entry, 2)
			errs := make([]error, 2)
			for i := range 2 {
				wg.Go(func() {
					e := &content.Entry{Collection: "pages", Slug: slug, Data: map[string]any{"title": fmt.Sprint(i)}}
					errs[i] = store.Entries().Save(ctx, e)
					saved[i] = e
				})
			}
			wg.Wait()
			winner, loser := 0, 1
			if errs[0] != nil {
				winner, loser = 1, 0
			}
			if errs[winner] != nil {
				t.Fatalf("round %d: both saves failed: %v; %v", round, errs[0], errs[1])
			}
			var st *storage.SlugTakenError
			if !errors.As(errs[loser], &st) {
				t.Fatalf("round %d: the losing save returned %v, want a *storage.SlugTakenError", round, errs[loser])
			}
			if st.Collection != "pages" || st.Slug != slug || st.ID != saved[winner].ID {
				t.Errorf("round %d: SlugTakenError %+v, want pages/%s held by %s", round, st, slug, saved[winner].ID)
			}
			if n, _ := store.Entries().Count(ctx, content.NewQuery("pages").Where("slug", content.Eq, slug)); n != 1 {
				t.Errorf("round %d: %d entries have the slug", round, n)
			}
		}
	})
}

// TestSaveInTransaction checks that a refused save inside the caller's
// transaction leaves the transaction usable (on PostgreSQL a failed
// statement would otherwise abort it), and that the entry rolls back with
// it.
func TestSaveInTransaction(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		store := newStore(t, ctx)
		var kept, rolledBack string
		err := db.Transaction(ctx, func(ctx context.Context) error {
			first := &content.Entry{Collection: "pages", Slug: "first", Data: map[string]any{"title": "First"}}
			if err := store.Entries().Save(ctx, first); err != nil {
				return err
			}
			kept = first.ID
			dup := &content.Entry{Collection: "pages", Slug: "first"}
			if err := store.Entries().Save(ctx, dup); !errors.Is(err, storage.ErrSlugTaken) {
				return fmt.Errorf("duplicate in transaction: got %v, want ErrSlugTaken", err)
			}
			second := &content.Entry{Collection: "pages", Slug: "second"}
			if err := store.Entries().Save(ctx, second); err != nil {
				return fmt.Errorf("save after a refused save: %w", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Entries().Find(ctx, kept); err != nil {
			t.Errorf("committed entry: %v", err)
		}
		_ = db.Transaction(ctx, func(ctx context.Context) error {
			e := &content.Entry{Collection: "pages", Slug: "gone"}
			if err := store.Entries().Save(ctx, e); err != nil {
				t.Error(err)
			}
			rolledBack = e.ID
			return errors.New("roll back")
		})
		if _, err := store.Entries().Find(ctx, rolledBack); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("entry saved in a rolled-back transaction: Find returned %v", err)
		}
	})
}

// TestRefreshDatabase uses the driver as an application's tests do: inside
// laraveltest.RefreshDatabase's transaction.
func TestRefreshDatabase(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
	ctx := client.Context()
	store := newStore(t, ctx)
	e := &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}}
	if err := store.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := store.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "about"}); !errors.Is(err, storage.ErrSlugTaken) {
		t.Errorf("duplicate slug: got %v, want ErrSlugTaken", err)
	}
	client.AssertDatabaseHas(database.Table, db.Values{"id": e.ID, "collection": "pages", "slug": "about", "status": "published"})
	client.AssertDatabaseCount(database.Table, 1)
}

func TestWithConnection(t *testing.T) {
	url := "sqlite://" + filepath.Join(t.TempDir(), "content.sqlite")
	client := laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Configure: func(cfg *config.Config, env *config.Env) {
			cfg.Database.Connections = map[string]config.Connection{"content": {URL: url}}
		},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite://" + filepath.Join(t.TempDir(), "app.sqlite")}))
	client.Command("migrate --force --database content").AssertSuccessful()
	ctx := client.Context()
	store := newStore(t, ctx, database.WithConnection("content"))
	if err := store.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "about"}); err != nil {
		t.Fatal(err)
	}
	if n, err := db.SelectOne[int64](db.Connection(ctx, "content"), "select count(*) from "+database.Table); err != nil || n != 1 {
		t.Errorf("the content connection holds %d entries, %v; want 1", n, err)
	}
	if has, _ := schema.HasTable(ctx, database.Table); has {
		t.Errorf("the default database has the entries table too")
	}
}

func TestContextWithoutDatabase(t *testing.T) {
	store := database.NewStore(newConfig(t, t.TempDir()))
	_, err := store.Entries().Find(context.Background(), content.NewID())
	if err == nil || !strings.Contains(err.Error(), "needs a context that carries the Laravel application") {
		t.Errorf("Find with a bare context: got %v, want an error that explains the context", err)
	}
	if err := store.Entries().Save(context.Background(), &content.Entry{Collection: "pages", Slug: "x"}); err == nil || !strings.HasPrefix(err.Error(), "skriveri:") {
		t.Errorf("Save with a bare context: got %v", err)
	}
}

// writes counts the statements that change rows.
type writes struct {
	mu sync.Mutex
	n  int
}

func (w *writes) listen(_ context.Context, q db.ExecutedQuery) {
	sql := strings.ToLower(strings.TrimSpace(q.SQL))
	if strings.HasPrefix(sql, "insert") || strings.HasPrefix(sql, "update") || strings.HasPrefix(sql, "delete") {
		w.mu.Lock()
		w.n++
		w.mu.Unlock()
	}
}

func (w *writes) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n
}

func TestUnchangedSaveWritesNothing(t *testing.T) {
	var w *writes
	dialectsWith(t, func() db.Config { w = &writes{}; return db.Config{Listener: w.listen} }, func(t *testing.T, ctx context.Context, conn *db.DB) {
		clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		store := newStore(t, ctx, database.WithClock(func() time.Time { return clock }))
		data := validData(t, "blog", map[string]any{
			"title": "Same", "tags": []any{"go", "cms"}, "published_on": "2024-01-02",
			"event_at": "2024-01-02T10:00:00+01:00", "views": 3, "featured": true,
		})
		data["extra"] = map[string]any{"nested": []any{int64(1), "two"}}
		e := &content.Entry{Collection: "blog", Slug: "same", Date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), Data: data}
		if err := store.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		before := w.count()
		clock = clock.Add(time.Hour)
		found, err := store.Entries().Find(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		// A time in another zone is the same instant.
		found.Data["event_at"] = found.Data["event_at"].(time.Time).In(time.FixedZone("x", 7200))
		if err := store.Entries().Save(ctx, found); err != nil {
			t.Fatal(err)
		}
		if n := w.count() - before; n != 0 {
			t.Errorf("saving an unchanged entry ran %d writes, want 0", n)
		}
		if !found.UpdatedAt.Equal(e.UpdatedAt) {
			t.Errorf("unchanged save wrote UpdatedAt %v back, want %v", found.UpdatedAt, e.UpdatedAt)
		}
		found.Status = content.StatusDraft
		if err := store.Entries().Save(ctx, found); err != nil {
			t.Fatal(err)
		}
		if n := w.count() - before; n != 1 {
			t.Errorf("saving a changed entry ran %d writes, want 1", n)
		}
		if got, _ := store.Entries().Find(ctx, e.ID); !got.UpdatedAt.Equal(clock) || !got.CreatedAt.Equal(e.CreatedAt) {
			t.Errorf("timestamps after update: %v / %v, want %v / %v", got.CreatedAt, got.UpdatedAt, e.CreatedAt, clock)
		}
	})
}

func TestDataRoundTrip(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		store := newStore(t, ctx)
		want := validData(t, "blog", map[string]any{
			"title":        `Quotes " and <html> & unicode ✓`,
			"summary":      "2024-05-01",
			"content":      "# Body\n\nText",
			"featured":     false,
			"tags":         []any{},
			"published_on": "2024-02-29",
			"event_at":     "2024-05-01T14:30:00+02:00",
			"views":        int64(1) << 62,
			"handle":       "123",
			"related":      []any{content.NewID()},
		})
		extras := map[string]any{
			"x_int":     int64(-7),
			"x_big":     int64(9007199254740993), // Not exact as a float64.
			"x_float":   2.5,
			"x_bool":    true,
			"x_null":    nil,
			"x_strings": []string{"a", "b"},
			"x_mixed":   []any{int64(1), "two", false},
			"x_map":     map[string]any{"k": "v", "n": int64(2), "list": []string{}},
			"x_date":    "2024-05-01",
		}
		for k, v := range extras {
			want[k] = v
		}
		e := &content.Entry{Collection: "blog", Slug: "round-trip", Data: want}
		if err := store.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		got, err := store.Entries().Find(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		for k, w := range want {
			g, ok := got.Data[k]
			if !ok {
				t.Errorf("%s: missing", k)
				continue
			}
			if wt, isTime := w.(time.Time); isTime {
				if gt, ok := g.(time.Time); !ok || !gt.Equal(wt) {
					t.Errorf("%s: got %T %v, want %v", k, g, g, wt)
				}
				continue
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("%s: got %T %#v, want %T %#v", k, g, g, w, w)
			}
		}
		if len(got.Data) != len(want) {
			t.Errorf("got %d keys, want %d", len(got.Data), len(want))
		}

		// The documented lossy cases for keys outside the blueprint.
		lossy := &content.Entry{Collection: "blog", Slug: "lossy", Data: map[string]any{
			"x_time":  time.Date(2024, 5, 1, 12, 0, 0, 500, time.FixedZone("x", 3600)),
			"x_whole": 25.0,
		}}
		if err := store.Entries().Save(ctx, lossy); err != nil {
			t.Fatal(err)
		}
		got, _ = store.Entries().Find(ctx, lossy.ID)
		if got.Data["x_time"] != "2024-05-01T11:00:00Z" || got.Data["x_whole"] != int64(25) {
			t.Errorf("lossy values: %#v", got.Data)
		}

		// The column holds plain JSON with the values' natural JSON types.
		raw, err := db.SelectOne[string](ctx, "select data from "+database.Table+" where id = ?", e.ID)
		if err != nil {
			t.Fatal(err)
		}
		var plain map[string]any
		if err := json.Unmarshal([]byte(raw), &plain); err != nil {
			t.Fatalf("data column is not JSON: %v: %s", err, raw)
		}
		if plain["views"] != float64(int64(1)<<62) || plain["published_on"] != "2024-02-29T00:00:00Z" || plain["featured"] != false {
			t.Errorf("data column: %s", raw)
		}
	})
}

func TestBlueprintChanges(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		store := newStore(t, ctx)
		e := &content.Entry{Collection: "blog", Slug: "x", Data: validData(t, "blog", map[string]any{"title": "T", "published_on": "2024-01-02", "views": 4})}
		if err := store.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		// views becomes a text field: the stored number is kept as decoded.
		bp := storagetest.BlogBlueprint()
		for i, f := range bp.Fields {
			if f.Handle == "views" {
				bp.Fields[i] = content.Field{Handle: "views", Type: "text"}
			}
		}
		if err := store.Blueprints().Save(ctx, bp); err != nil {
			t.Fatal(err)
		}
		got, _ := store.Entries().Find(ctx, e.ID)
		if got.Data["views"] != int64(4) || got.Data["published_on"] != time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC) {
			t.Errorf("after the blueprint changed: %#v", got.Data)
		}
		// Without a blueprint, values decode generically: the date stays a string.
		if err := store.Collections().Save(ctx, &content.Collection{Handle: "blog", Blueprint: "missing"}); err != nil {
			t.Fatal(err)
		}
		got, _ = store.Entries().Find(ctx, e.ID)
		if got.Data["published_on"] != "2024-01-02T00:00:00Z" || got.Data["views"] != int64(4) {
			t.Errorf("without a blueprint: %#v", got.Data)
		}
	})
}

func TestComposedStore(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		dir := t.TempDir()
		store := database.NewStore(newConfig(t, dir))
		configure(t, ctx, store)
		e := &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}}
		if err := store.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		err := store.Collections().Delete(ctx, "pages")
		if !errors.Is(err, storage.ErrCollectionNotEmpty) || !strings.Contains(err.Error(), `"pages" still has 1 entries`) {
			t.Errorf("deleting a collection with entries: got %v, want ErrCollectionNotEmpty", err)
		}
		if _, err := store.Collections().Find(ctx, "pages"); err != nil {
			t.Errorf("the refused delete removed the collection: %v", err)
		}
		if err := store.Blueprints().Delete(ctx, "page"); !errors.Is(err, storage.ErrBlueprintInUse) {
			t.Errorf("deleting a blueprint in use: got %v", err)
		}
		if err := store.Collections().Delete(ctx, "nope"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("deleting an unknown collection: got %v", err)
		}
		// Entries are not written as files.
		if _, err := os.Stat(filepath.Join(dir, "collections", "pages")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("an entry directory was created in the configuration directory: %v", err)
		}
		if err := store.Entries().Delete(ctx, e.ID); err != nil {
			t.Fatal(err)
		}
		if err := store.Collections().Delete(ctx, "pages"); err != nil {
			t.Fatalf("deleting an empty collection: %v", err)
		}
		err = store.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "again"})
		var nf *storage.NotFoundError
		if !errors.As(err, &nf) || nf.Kind != "collection" {
			t.Errorf("saving into the deleted collection: got %v, want a collection *storage.NotFoundError", err)
		}
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
}

// TestFlatFileRoundTrip copies entries from flat files to the database and
// back through the storage interfaces only.
func TestFlatFileRoundTrip(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		src, err := flatfile.Open(t.TempDir(), flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		configure(t, ctx, src)
		var originals []*content.Entry
		for i := range 30 {
			collection := "blog"
			data := map[string]any{"title": fmt.Sprintf("Post %d", i), "views": i, "tags": []any{"go"}, "published_on": "2024-03-01", "content": "Body\n\nof " + fmt.Sprint(i)}
			if i%3 == 0 {
				collection = "pages"
				data = map[string]any{"title": fmt.Sprintf("Page %d", i)}
			}
			e := &content.Entry{
				Collection: collection, Slug: fmt.Sprintf("entry-%d", i),
				Data:      validData(t, collection, data),
				CreatedAt: time.Date(2020, 1, 1, 0, 0, i, 0, time.UTC),
			}
			if i%2 == 0 {
				e.Status = content.StatusDraft
				e.Date = time.Date(2024, 1, i+1, 9, 30, 0, 0, time.UTC)
			}
			if i%5 == 0 {
				e.Data["extra"] = "outside the blueprint"
			}
			if err := src.Entries().Save(ctx, e); err != nil {
				t.Fatal(err)
			}
			originals = append(originals, e)
		}

		dbStore := database.NewStore(newConfig(t, t.TempDir()))
		n, err := storage.Copy(ctx, dbStore, src)
		if err != nil || n != len(originals) {
			t.Fatalf("Copy to the database = %d, %v; want %d", n, err, len(originals))
		}
		// Copying again updates the same entries.
		if n, err := storage.Copy(ctx, dbStore, src); err != nil || n != len(originals) {
			t.Fatalf("second Copy = %d, %v", n, err)
		}
		back, err := flatfile.Open(t.TempDir(), flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		defer back.Close()
		if n, err := storage.Copy(ctx, back, dbStore); err != nil || n != len(originals) {
			t.Fatalf("Copy back to flat files = %d, %v", n, err)
		}
		for _, store := range []storage.Store{dbStore, back} {
			for _, want := range originals {
				got, err := store.Entries().Find(ctx, want.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.Collection != want.Collection || got.Slug != want.Slug || got.Status != want.Status ||
					!got.Date.Equal(want.Date) || !got.CreatedAt.Equal(want.CreatedAt) || !reflect.DeepEqual(got.Data, want.Data) {
					t.Errorf("entry %s did not survive the round trip:\ngot  %+v\nwant %+v", want.ID, got, want)
				}
			}
			for _, c := range []string{"blog", "pages"} {
				a, _ := src.Entries().Count(ctx, content.NewQuery(c))
				b, _ := store.Entries().Count(ctx, content.NewQuery(c))
				if a != b {
					t.Errorf("%s: %d entries, want %d", c, b, a)
				}
			}
		}
		if got, err := back.Blueprints().Find(ctx, "blog"); err != nil || len(got.Fields) != len(storagetest.BlogBlueprint().Fields) {
			t.Errorf("blueprint after the round trip: %v, %v", got, err)
		}
	})
}

// RefreshDatabase makes the transaction the application's default connection
// without binding it to the context. InnoDB cannot index the new row yet.
func TestFullTextInDefaultTransaction(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		client := laraveltest.New(t, laravel.Options{DB: tx.AsCommitted()})
		app := client.Context()
		if db.InTransaction(app) || !db.From(app).InTransaction() {
			t.Fatal("expected the transaction only on the default connection")
		}
		entries := newStore(t, app).Entries()
		e := &content.Entry{Collection: "pages", Slug: "ridge", Data: map[string]any{"title": "Harvest"}}
		if err := entries.Save(app, e); err != nil {
			t.Fatal(err)
		}
		q := content.NewQuery("pages").WithFullText(true).WithSearch("ridge harvest", "slug", "title")
		if n, err := entries.Count(app, q); err != nil || n != 1 {
			t.Fatalf("full-text count before commit = %d, %v, want 1", n, err)
		}
	})
}
