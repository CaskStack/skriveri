package database_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/migrations"
)

// TestSitesMigration checks that a database made before sites keeps its
// rows through the migration that adds them, each in the default site
// (stored as an empty string), with no data to move: entries, global values, and
// revisions read back as they were, and the same slug is then free in
// another site.
func TestSitesMigration(t *testing.T) {
	// The migrations before the sites migration, then the sites migration
	// and any after it.
	at := slices.IndexFunc(migrations.All, func(m db.Migration) bool { return m.Name == "2026_12_10_000000_add_sites_to_skriveri_tables" })
	if at < 1 || migrations.All[at-1].Name != "2026_12_09_000200_create_skriveri_revisions_table" {
		t.Fatalf("the sites migration is not where this test expects it: update this test")
	}
	before := migrations.All[:at]
	after := len(migrations.All) - at
	run := func(t *testing.T, conn *db.DB) {
		ctx := conn.Context(t.Context())
		if _, err := (db.Migrator{DB: conn, Migrations: before}).Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		q := conn.Dialect().Quote
		id, revID := content.NewID(), content.NewID()
		now := time.Now().UTC().Truncate(time.Second)
		if _, err := db.Exec(ctx, "insert into "+database.Table+" ("+q("id")+", "+q("collection")+", "+q("slug")+", "+q("status")+", "+q("data")+", "+q("search")+", "+q("created_at")+", "+q("updated_at")+") values (?, 'blog', 'hello', 'published', ?, ?, ?, ?)", id, `{"title":"Hello"}`, `{"title":"hello"}`, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "insert into "+database.GlobalsTable+" ("+q("handle")+", "+q("data")+", "+q("updated_at")+") values ('site', ?, ?)", `{"site_name":"Old"}`, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "insert into "+database.RevisionsTable+" ("+q("id")+", "+q("subject")+", "+q("handle")+", "+q("entry")+", "+q("action")+", "+q("actor_id")+", "+q("actor_name")+", "+q("message")+", "+q("snapshot")+", "+q("created_at")+") values (?, 'global', 'site', '', 'updated', '', '', '', ?, ?)", revID, `{"data":{"site_name":"Old"}}`, now); err != nil {
			t.Fatal(err)
		}
		if n, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil || n != after {
			t.Fatalf("Migrate ran %d migrations, %v; want the sites migration and those after it (%d)", n, err, after)
		}
		if has, err := schema.HasColumns(ctx, database.GlobalsTable, "handle", "site"); err != nil || !has {
			t.Errorf("globals site column: %v, %v", has, err)
		}

		store := newStore(t, ctx)
		setUpSite(t, ctx, store)
		e, err := store.Entries().Find(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if e.Site != "" || e.Origin != "" || e.Data["title"] != "Hello" {
			t.Errorf("entry after the migration: site %q, origin %q, data %v", e.Site, e.Origin, e.Data)
		}
		if found, err := store.Entries().FindBySlug(ctx, "blog", "hello"); err != nil || found.ID != id {
			t.Errorf("FindBySlug after the migration: %v, %v", found, err)
		}
		g, err := store.Globals().Find(ctx, "site")
		if err != nil || g.Data["site_name"] != "Old" {
			t.Errorf("global values after the migration: %+v, %v", g, err)
		}
		revs := database.NewRevisions()
		rev, err := revs.Find(ctx, revID)
		if err != nil || rev.Subject != content.GlobalSubject("site") {
			t.Errorf("revision after the migration: %+v, %v", rev, err)
		}
		if list, err := revs.List(ctx, content.GlobalSubject("site"), storage.RevisionPage{}); err != nil || len(list) != 1 {
			t.Errorf("history after the migration: %v, %v", list, err)
		}

		// The same slug is free in another site, and values are per site.
		loc := &content.Entry{Collection: "blog", Site: "no", Origin: id, Slug: "hello", Data: map[string]any{"title": "Hei"}}
		if err := store.Entries().Save(ctx, loc); err != nil {
			t.Fatalf("saving a localisation with the same slug: %v", err)
		}
		if err := store.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Site: "no", Data: map[string]any{"site_name": "Ny"}}); err != nil {
			t.Fatalf("saving another site's values: %v", err)
		}
		if g, _ := store.Globals().Find(ctx, "site"); g.Data["site_name"] != "Old" {
			t.Errorf("the default site's values after saving no's: %v", g.Data)
		}
	}
	t.Run("sqlite", func(t *testing.T) {
		conn, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(t.TempDir(), "database.sqlite")}, sqlite.Driver)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		// Exercise the same reset as the server drivers so new tables
		// missing from openEmpty are caught in local runs too.
		ctx := conn.Context(t.Context())
		if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		run(t, openEmpty(t, func(testing.TB) (context.Context, *db.DB) { return ctx, conn }))
	})
	t.Run("postgres", func(t *testing.T) {
		run(t, openEmpty(t, func(t testing.TB) (context.Context, *db.DB) { return openPostgres(t, db.Config{}) }))
	})
	t.Run("mysql", func(t *testing.T) {
		run(t, openEmpty(t, func(t testing.TB) (context.Context, *db.DB) { return openMySQL(t, mysqlURL, db.Config{}) }))
	})
	t.Run("mariadb", func(t *testing.T) {
		run(t, openEmpty(t, func(t testing.TB) (context.Context, *db.DB) { return openMySQL(t, mariadbURL, db.Config{}) }))
	})
}

// openEmpty opens a database with open, which migrates it, and drops
// Skriveri's tables and the migrations table again, so the test can
// migrate it step by step.
func openEmpty(t *testing.T, open func(t testing.TB) (context.Context, *db.DB)) *db.DB {
	t.Helper()
	ctx, conn := open(t)
	for _, table := range []string{database.Table, "skriveri_terms", database.GlobalsTable, database.RevisionsTable, database.SubmissionsTable, "skriveri_form_locks", "skriveri_working_copies", "skriveri_entries_fts", "migrations"} {
		if err := schema.DropIfExists(ctx, table); err != nil {
			t.Fatal(err)
		}
	}
	return conn
}

// setUpSite defines the "site" global set, with no blueprint.
func setUpSite(t *testing.T, ctx context.Context, store storage.Store) {
	t.Helper()
	if err := store.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site"}); err != nil {
		t.Fatal(err)
	}
}

// TestSiteQueriesRunInSQL checks that a site in a query, and conditions,
// orders, and searches on origin, keep it in SQL, and that every answer
// is the evaluator's.
func TestSiteQueriesRunInSQL(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		var origins []string
		for i, title := range []string{"Alpha post", "Beta Ærlig", "gamma 50%"} {
			e := &content.Entry{Collection: "blog", Slug: fmt.Sprintf("e%d", i), Data: validData(t, "blog", map[string]any{"title": title, "views": 10 * i, "tags": []any{"go"}})}
			if err := store.Entries().Save(ctx, e); err != nil {
				t.Fatal(err)
			}
			origins = append(origins, e.ID)
			if i == 2 {
				continue
			}
			loc := &content.Entry{Collection: "blog", Site: "no", Origin: e.ID, Slug: fmt.Sprintf("e%d", i), Data: validData(t, "blog", map[string]any{"title": title + " på norsk", "views": 10*i + 1})}
			if err := store.Entries().Save(ctx, loc); err != nil {
				t.Fatal(err)
			}
		}
		all, err := store.Entries().Query(ctx, content.NewQuery("blog").WithSite(content.AllSites))
		if err != nil {
			t.Fatal(err)
		}
		for _, site := range []string{"", "no", content.AllSites} {
			base := content.NewQuery("blog").WithSite(site)
			for _, q := range []content.EntryQuery{
				base,
				base.Where("title", content.Contains, "a"),
				base.Where("views", content.Gte, 10).OrderBy("views", content.Desc),
				base.WithSearch("ÆRLIG"),
				base.WithSearch("norsk").WithLimit(1),
				base.Where("origin", content.Eq, origins[0]),
				base.Where("origin", content.Ne, origins[0]).OrderBy("origin", content.Desc),
				base.Where("origin", content.In, []string{origins[1], "x"}),
				base.Where("tags", content.Contains, "go").OrderBy("origin", content.Asc),
				base.WithSearch(strings.ToLower(origins[1][:12]), "origin"),
			} {
				got, err := store.Entries().Query(ctx, q)
				if err != nil {
					t.Fatalf("%s: %v", describe(q), err)
				}
				if !inSQL {
					t.Errorf("site %q, %s: ran in memory, want SQL", site, describe(q))
				}
				if want := q.Apply(all); ids(got) != ids(want) {
					t.Errorf("site %q, %s:\ngot  %s\nwant %s", site, describe(q), slugList(got), slugList(want))
				}
				n, err := store.Entries().Count(ctx, q)
				q.Limit, q.Offset = 0, 0
				if want := len(q.Apply(all)); err != nil || n != want || !inSQL {
					t.Errorf("site %q, %s: Count = %d, %v (in SQL %v); want %d", site, describe(q), n, err, inSQL, want)
				}
			}
		}
	})
}
