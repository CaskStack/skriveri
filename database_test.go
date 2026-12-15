package skriveri_test

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// rootDatabaseURL names the environment variable that runs this package's
// database-driver tests on a database server instead of in-memory SQLite:
// a postgres://, mysql://, or mariadb:// URL, such as
// postgres://postgres@127.0.0.1/skriveri_test. Each test then works in a
// database of its own on that server, which serverDatabase creates beside
// the one the URL names and drops, so the user must be allowed to create
// and drop databases.
const rootDatabaseURL = "SKRIVERI_TEST_DATABASE_URL"

// withSQLite lists the SQLite driver, as an application with a SQLite
// database does.
var withSQLite = laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
	options.Drivers = append(options.Drivers, sqlite.Driver)
})

// withServerDrivers lists the drivers of the database servers.
var withServerDrivers = laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
	options.Drivers = append(options.Drivers, postgres.Driver, mysql.Driver)
})

// onDatabase runs Skriveri with the database driver, migrated and wrapped in
// a transaction, as an application's tests would: on an in-memory SQLite
// database of the test's own, with RefreshDatabase, or on a database of the
// test's own on the server SKRIVERI_TEST_DATABASE_URL names.
func onDatabase() []laraveltest.Option {
	options := []laraveltest.Option{withSQLite, withServerDrivers}
	server := os.Getenv(rootDatabaseURL)
	if server == "" {
		return append(options,
			laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "DATABASE_URL": "sqlite::memory:"}),
			laraveltest.RefreshDatabase)
	}

	return append(options,
		laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "DATABASE_URL": server}),
		serverDatabase(server))
}

// serverDatabase does what RefreshDatabase does, but with a database of
// the test's own on the server at server, named uniquely beside the one the
// URL names (skriveri_test_01k...): it creates and migrates the database,
// runs the test in a transaction on it that is never committed, and drops
// the database when the test ends.
//
// RefreshDatabase would give every test of the package one database on the
// server, each test in a transaction, and tests that run at once and save
// entries then deadlock: on MySQL and MariaDB, InnoDB's gap and
// insert-intention locks do it even when the keys differ (error 1213); on
// PostgreSQL, two tests that save the same slugs in a different order do it
// (40P01). They passed only with -parallel 1.
func serverDatabase(server string) laraveltest.Option {
	return laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
		t.Helper()
		u, err := url.Parse(server)
		if err != nil {
			t.Fatalf("%s: %v", rootDatabaseURL, err)
		}
		base := cmp.Or(strings.TrimPrefix(u.Path, "/"), "skriveri_test")
		name := base + "_" + strings.ToLower(content.NewID())
		u.Path = "/" // the server, as db.CreateDatabase connects to it
		if strings.HasPrefix(strings.ToLower(u.Scheme), "postgres") {
			u.Path = "/postgres"
		}
		admin, err := db.Open(db.Config{URL: u.String(), MaxConnections: 1}, options.Drivers...)
		if err != nil {
			t.Fatal(err)
		}
		actx := admin.Context(context.Background())
		create := "create database " + name
		if admin.Dialect() != db.Postgres {
			create += " character set utf8mb4 collate utf8mb4_unicode_ci"
		}
		if _, err := db.Exec(actx, create); err != nil {
			admin.Close()
			t.Fatalf("creating the test database %s: %v", name, err)
		}
		// Cleanups run last first, so the database is dropped after the
		// transaction, the pool, and the application have closed.
		t.Cleanup(func() {
			defer admin.Close()
			if _, err := db.Exec(actx, "drop database "+name); err != nil {
				t.Errorf("dropping the test database %s: %v", name, err)
			}
		})

		u.Path = "/" + name
		databaseURL := u.String()
		migrations, err := laravel.Migrations(*options)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := db.Open(db.Config{URL: databaseURL, Logger: options.Logger, Listener: options.QueryListener, StatementSavepoints: true}, options.Drivers...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := (db.Migrator{DB: conn, Migrations: migrations}).Migrate(conn.Context(context.Background())); err != nil {
			t.Fatalf("migrating the test database %s: %v", name, err)
		}

		// As RefreshDatabase's, the transaction outlives the test's context,
		// and the application's own transactions are savepoints in it that
		// count as committed once released.
		tx, err := conn.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		cfg := *options.Config
		cfg.Database.URL = databaseURL
		options.Config = &cfg
		options.DB = tx.AsCommitted()
	})
}

// forEachDriver runs a test with the flat-file driver and with the
// database driver; driver holds the options that choose it.
func forEachDriver(t *testing.T, test func(t *testing.T, driver []laraveltest.Option)) {
	t.Helper()
	t.Run("flatfile", func(t *testing.T) {
		t.Parallel()
		test(t, nil)
	})
	t.Run("database", func(t *testing.T) {
		t.Parallel()
		test(t, onDatabase())
	})
}

func TestTheDatabaseDriverKeepsEntriesInTheDatabase(t *testing.T) {
	t.Parallel()
	s := newSite(t, onDatabase()...)
	e := s.post(t, "hello", "Hello", "")

	s.AssertDatabaseHas(database.Table, db.Values{"id": e.ID, "collection": "blog", "slug": "hello", "status": "published"})
	if _, err := os.Stat(filepath.Join(s.dir, "collections", "blog", "hello.md")); !os.IsNotExist(err) {
		t.Errorf("the database driver wrote an entry file: %v", err)
	}
	if s.cms.Config().Driver != skriveri.DriverDatabase {
		t.Errorf("Driver = %q", s.cms.Config().Driver)
	}

	// The commands read the same entries.
	got := decode[[]map[string]any](t, s.Command("skriveri:collections --json").AssertSuccessful())
	if got[0]["handle"] != "blog" || got[0]["count"] != float64(1) {
		t.Fatalf("collections = %v", got)
	}
	s.Command("skriveri:entry " + e.ID).AssertSuccessful().AssertOutputContains("hello")
	s.Command("skriveri:doctor").AssertSuccessful()
}

func TestTheDriverSettingIsChecked(t *testing.T) {
	t.Parallel()
	start := func(env map[string]string, configure func(*config.Config, *config.Env)) error {
		_, err := laravel.New(laravel.Options{
			Config:    laraveltest.Config(),
			Env:       config.NewEnv(env),
			Configure: configure,
			Drivers:   []db.Driver{sqlite.Driver},
			Packages:  []laravel.Package{skriveri.New()},
		})
		return err
	}

	err := start(map[string]string{"SKRIVERI_DRIVER": "database", "SKRIVERI_GIT_ENABLED": "true"}, nil)
	if err == nil || !strings.Contains(err.Error(), "SKRIVERI_GIT_ENABLED") {
		t.Errorf("database with Git: got %v, want a flat-file configuration error", err)
	}
	err = start(map[string]string{"SKRIVERI_DRIVER": "mongo"}, nil)
	if err == nil || !strings.Contains(err.Error(), `SKRIVERI_DRIVER is "mongo"`) || !strings.Contains(err.Error(), "flatfile") || !strings.Contains(err.Error(), "database") {
		t.Errorf("an unknown driver: got %v, want an error naming flatfile and database", err)
	}
	err = start(map[string]string{"SKRIVERI_DRIVER": "database", "SKRIVERI_DB_CONNECTION": "content"}, nil)
	if err == nil || !strings.Contains(err.Error(), "SKRIVERI_DB_CONNECTION") {
		t.Errorf("an unknown connection: got %v, want an error about SKRIVERI_DB_CONNECTION", err)
	}
	err = start(map[string]string{"SKRIVERI_DRIVER": " Database ", "SKRIVERI_DB_CONNECTION": "content"}, func(cfg *config.Config, _ *config.Env) {
		cfg.Database.Connections = map[string]config.Connection{"content": {URL: "sqlite::memory:"}}
	})
	if err != nil {
		t.Errorf("a defined connection: %v", err)
	}
	// The connection setting means nothing to the flat-file driver.
	if err := start(map[string]string{"SKRIVERI_DB_CONNECTION": "content"}, nil); err != nil {
		t.Errorf("flat files with a connection set: %v", err)
	}
}

func TestTheEntriesMigrationIsRegisteredWithEitherDriver(t *testing.T) {
	t.Parallel()
	for _, driver := range []string{"flatfile", "database"} {
		all, err := laravel.Migrations(laravel.Options{
			Config:   laraveltest.Config(),
			Env:      config.NewEnv(map[string]string{"SKRIVERI_DRIVER": driver}),
			Packages: []laravel.Package{skriveri.New()},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(all, func(m db.Migration) bool { return strings.Contains(m.Name, database.Table) }) {
			t.Errorf("%s: the migrations %v lack the entries table's", driver, all)
		}
	}
}

func TestANamedConnectionHoldsTheEntries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	url := "sqlite://" + filepath.Join(t.TempDir(), "content.sqlite")
	client, cms := newCMS(t, dir, nil, local, withSQLite,
		laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "SKRIVERI_DB_CONNECTION": "content"}),
		laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
			options.Configure = func(cfg *config.Config, _ *config.Env) {
				cfg.Database.Connections = map[string]config.Connection{"content": {URL: url}}
			}
		}))
	client.Command("migrate --force --database content").AssertSuccessful()
	s := &site{Client: client, cms: cms, dir: dir}
	s.post(t, "hello", "Hello", "")

	n, err := db.SelectOne[int64](db.Connection(s.ctx(), "content"), "select count(*) from "+database.Table)
	if err != nil || n != 1 {
		t.Errorf("the content connection holds %d entries, %v; want 1", n, err)
	}
}

// An application whose database lacks the entries table still shows the
// panel, and the dashboard and doctor say to run migrate.
func TestAnUnmigratedDatabaseIsReportedNotFatal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	client, _ := newCMS(t, dir, nil, local, withSQLite, laraveltest.Env(map[string]string{
		"SKRIVERI_DRIVER": "database",
		"DATABASE_URL":    "sqlite://" + filepath.Join(t.TempDir(), "app.sqlite"),
	}))

	page := client.Get("/cp").AssertOK().AssertInertia("Dashboard").
		AssertProp("collections.0.count", 0).
		AssertProp("nav.collections.0.handle", "blog")
	problems := page.Prop[[]map[string]string]("problems")
	if len(problems) != 1 || !strings.Contains(problems[0]["message"], "run migrate") || !strings.Contains(problems[0]["path"], database.Table) {
		t.Fatalf("problems = %v, want one that says to run migrate", problems)
	}
	client.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("run migrate")

	client.Command("migrate --force").AssertSuccessful()
	client.Command("skriveri:doctor").AssertSuccessful()
	client.Get("/cp").AssertOK().AssertProp("problems", []any{})
}

// With the database driver the files are configuration only: problems in
// collection and blueprint files are reported, and entry files are not
// read at all.
func TestDatabaseModeReportsConfigurationProblems(t *testing.T) {
	t.Parallel()
	s := newSite(t, onDatabase()...)
	writeFile(t, s.dir, "collections/blog/broken.md", "---\ntitle: [unclosed\n---\n")
	writeFile(t, s.dir, "collections/notes.yaml", "title: [unclosed\n")
	writeFile(t, s.dir, "collections/news.yaml", "title: News\nblueprint: missing\n")
	// The store opens on first use, after the files are written.

	got := decode[[]skriveri.Problem](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
	var paths []string
	for _, p := range got {
		paths = append(paths, p.Path)
	}
	want := []string{filepath.Join(s.dir, "collections", "notes.yaml"), filepath.Join(s.dir, "blueprints", "missing.yaml")}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("problems at %v, want %v", paths, want)
	}
}

// When the content store cannot open, every panel page still has its
// shared props, and the dashboard explains what is wrong.
func TestThePanelExplainsAStoreThatCannotOpen(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, filepath.Dir(file), "file", "not a directory")
	client := newAppWith(t, func(cfg *skriveri.Config) { cfg.ContentPath = filepath.Join(file, "content") }, local)

	page := client.Get("/cp").AssertOK().AssertInertia("Dashboard").
		AssertProp("collections", []any{}).
		AssertProp("nav.collections", []any{}).
		AssertProp("skriveri.version", skriveri.Version)
	problems := page.Prop[[]map[string]string]("problems")
	if len(problems) != 1 || !strings.Contains(problems[0]["message"], "cannot open the content store") || !strings.Contains(problems[0]["message"], "SKRIVERI_CONTENT_PATH") {
		t.Fatalf("problems = %v, want the open error", problems)
	}
	if problems[0]["kind"] != "unreadable" {
		t.Errorf("kind = %q, want unreadable", problems[0]["kind"])
	}

	// The other pages go to the dashboard, saying why, rather than failing.
	for _, path := range []string{"/cp/collections/blog", "/cp/collections/blog/create", "/cp/collections/blog/01HZY3N7Q8V9W0X1Y2Z3A4B5C6"} {
		client.WithoutRedirects().Get(path).AssertRedirect("/cp")
		asInertia(client).Get(path).
			AssertOK().
			AssertInertia("Dashboard").
			AssertFlash("error", "The content can't be read right now, so that page can't be shown. The dashboard lists what to fix.")
	}
}

// With the database driver and no entries table, the entries pages go to
// the dashboard, which says to run migrate.
func TestThePanelExplainsAnUnmigratedDatabase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	client, _ := newCMS(t, dir, nil, local, withSQLite, laraveltest.Env(map[string]string{"SKRIVERI_DRIVER": "database", "DATABASE_URL": "sqlite::memory:"}))

	client.WithoutRedirects().Get("/cp/collections/blog").AssertRedirect("/cp")
	problems := asInertia(client).Get("/cp/collections/blog").
		AssertInertia("Dashboard").
		Prop[[]map[string]string]("problems")
	if len(problems) == 0 || !strings.Contains(problems[0]["message"], "run migrate") {
		t.Fatalf("problems = %v", problems)
	}
}

// importReport is skriveri:import's JSON output.
type importReport struct {
	Path        string `json:"path"`
	DryRun      bool   `json:"dry_run"`
	Collections int    `json:"collections"`
	Blueprints  int    `json:"blueprints"`
	Entries     struct {
		Total, Created, Updated, Unchanged int
	} `json:"entries"`
	Conflicts []struct {
		ID, Collection, Slug, Message string
		TakenBy                       string `json:"taken_by"`
	} `json:"conflicts"`
}

// The documented move: flat files to the database with skriveri:import,
// and back out with skriveri:export, losing nothing but updated_at.
func TestImportingAndExportingRoundTrip(t *testing.T) {
	t.Parallel()
	files := newSite(t)
	created := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	files.Travel(time.Until(created))
	var originals []*content.Entry
	originals = append(originals,
		files.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusDraft, Date: time.Date(2024, 5, 1, 12, 30, 0, 0, time.UTC), Data: map[string]any{
			"title": "Hello", "views": 9007199254740993, "published_on": "2024-05-01", "tags": []any{"go", "cms"}, "featured": true, "content": "# Hi\n\nThere.",
		}}),
		files.post(t, "second", "Second", ""),
		files.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}}),
	)
	originals = append(originals, files.save(t, &content.Entry{Collection: "blog", Slug: "linked", Data: map[string]any{"title": "Linked", "related": []any{originals[0].ID}}}))

	// The same content directory, now with the database driver.
	client, cms := newCMS(t, files.dir, nil, onDatabase()...)
	dbSite := &site{Client: client, cms: cms, dir: files.dir}
	if n, _ := cms.CountEntries(dbSite.ctx(), content.NewQuery("blog")); n != 0 {
		t.Fatalf("the database starts with %d blog entries", n)
	}

	// Importing the active content directory leaves its collection and
	// blueprint files as they are written.
	blogYAML := filepath.Join(files.dir, "collections", "blog.yaml")
	raw, err := os.ReadFile(blogYAML)
	if err != nil {
		t.Fatal(err)
	}
	handWritten := append([]byte("# Written by hand.\n"), raw...)
	writeFile(t, files.dir, "collections/blog.yaml", string(handWritten))

	dry := decode[importReport](t, dbSite.Command("skriveri:import "+files.dir+" --dry-run --json").AssertSuccessful())
	if !dry.DryRun || dry.Entries.Total != 4 || dry.Entries.Created != 4 || dry.Collections != 0 || dry.Blueprints != 0 || len(dry.Conflicts) != 0 {
		t.Fatalf("dry run = %+v", dry)
	}
	dbSite.AssertDatabaseCount(database.Table, 0)

	dbSite.Command("skriveri:import " + files.dir).AssertSuccessful().AssertOutputContains("created").AssertErrorOutputContains("Imported 4 entries")
	dbSite.AssertDatabaseCount(database.Table, 4)
	if got, _ := os.ReadFile(blogYAML); string(got) != string(handWritten) {
		t.Errorf("the import rewrote collections/blog.yaml:\n%s", got)
	}
	again := decode[importReport](t, dbSite.Command("skriveri:import "+files.dir+" --json").AssertSuccessful())
	if again.Entries.Unchanged != 4 || again.Entries.Created != 0 || again.Entries.Updated != 0 {
		t.Fatalf("a second import = %+v, want every entry unchanged", again.Entries)
	}

	// A change in the database shows up as an update when the files are
	// imported again.
	changed := originals[1].Clone()
	changed.Data["title"] = "Changed"
	dbSite.save(t, changed)
	third := decode[importReport](t, dbSite.Command("skriveri:import "+files.dir+" --dry-run --json").AssertSuccessful())
	if third.Entries.Updated != 1 || third.Entries.Unchanged != 3 {
		t.Fatalf("after a change = %+v, want one update", third.Entries)
	}
	dbSite.Command("skriveri:import " + files.dir).AssertSuccessful()

	out := filepath.Join(t.TempDir(), "export")
	var exported map[string]any
	if err := json.Unmarshal([]byte(dbSite.Command("skriveri:export "+out+" --json").AssertSuccessful().Stdout), &exported); err != nil {
		t.Fatal(err)
	}
	if exported["entries"] != float64(4) || exported["collections"] != float64(2) || exported["blueprints"] != float64(2) || exported["path"] != out {
		t.Fatalf("export = %v", exported)
	}

	back, err := flatfile.Open(out, flatfile.WithoutWatching(), flatfile.WithFieldTypes(cms.FieldTypes()))
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if p := back.Problems(); len(p) != 0 {
		t.Fatalf("the export has problems: %v", p)
	}
	for _, want := range originals {
		got, err := back.Entries().Find(dbSite.ctx(), want.ID)
		if err != nil {
			t.Fatalf("entry %s/%s was not exported: %v", want.Collection, want.Slug, err)
		}
		if got.Collection != want.Collection || got.Slug != want.Slug || got.Status != want.Status ||
			!got.Date.Equal(want.Date) || !got.CreatedAt.Equal(want.CreatedAt) || !reflect.DeepEqual(got.Data, want.Data) {
			t.Errorf("entry %s changed on the round trip:\ngot  %+v\nwant %+v", want.ID, got, want)
		}
	}
	for _, path := range []string{"collections/blog.yaml", "collections/pages.yaml", "blueprints/blog.yaml", "blueprints/page.yaml"} {
		if _, err := os.Stat(filepath.Join(out, path)); err != nil {
			t.Errorf("the export lacks %s: %v", path, err)
		}
	}
}

func TestImportStopsOnASlugConflict(t *testing.T) {
	t.Parallel()
	files := newSite(t)
	theirs := files.post(t, "hello", "Hello from files", "")
	files.post(t, "other", "Other", "")

	s := newSite(t, onDatabase()...)
	ours := s.post(t, "hello", "Hello from the database", "")

	res := s.Command("skriveri:import " + files.dir).AssertExitCode(1)
	res.AssertErrorOutputContains(theirs.ID).AssertErrorOutputContains(ours.ID).AssertErrorOutputContains(`slug "hello"`).AssertErrorOutputContains("Nothing was imported")
	s.AssertDatabaseCount(database.Table, 1)

	got := decode[importReport](t, s.Command("skriveri:import "+files.dir+" --json").AssertExitCode(1))
	if len(got.Conflicts) != 1 || got.Conflicts[0].ID != theirs.ID || got.Conflicts[0].TakenBy != ours.ID || got.Conflicts[0].Slug != "hello" {
		t.Fatalf("conflicts = %+v", got.Conflicts)
	}
}

func TestExportAndImportRefuseTheActiveDirectory(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.post(t, "hello", "Hello", "")

	s.Command("skriveri:export " + s.dir).AssertExitCode(2).AssertErrorOutputContains("active content directory")
	s.Command("skriveri:import " + s.dir).AssertExitCode(2).AssertErrorOutputContains("active content directory")
	s.Command("skriveri:import " + filepath.Join(s.dir, "missing")).AssertExitCode(2).AssertErrorOutputContains("not a directory")

	// Flat files export to another directory, too.
	out := t.TempDir()
	s.Command("skriveri:export " + out).AssertSuccessful().AssertErrorOutputContains("Exported 1 entries")
	if _, err := os.Stat(filepath.Join(out, "collections", "blog", "hello.md")); err != nil {
		t.Fatal(err)
	}
}

// An agent writes through the MCP route into the database, and its
// problems tool reports the database's state.
func TestAnAgentWritesEntriesToTheDatabase(t *testing.T) {
	t.Parallel()
	s := newSite(t, append(onDatabase(), mcpOn)...)
	agent := s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18")

	res := rpc(agent, mcpToken, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_entry","arguments":{"collection":"blog","data":{"title":"From an agent","views":3}}}}`).AssertOK()
	if strings.Contains(res.Body, `"isError":true`) {
		t.Fatalf("create_entry failed: %s", res.Body)
	}
	e, err := s.cms.EntryBySlug(s.ctx(), "blog", "from-an-agent")
	if err != nil || e.Status != content.StatusDraft || e.Data["views"] != int64(3) {
		t.Fatalf("the agent's entry = %+v, %v", e, err)
	}
	s.AssertDatabaseHas(database.Table, db.Values{"id": e.ID, "slug": "from-an-agent", "status": "draft"})

	res = rpc(agent, mcpToken, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"update_entry","arguments":{"if_version":"`+skriveri.EntryVersion(e)+`","id":"`+e.ID+`","status":"published"}}}`).AssertOK()
	if strings.Contains(res.Body, `"isError":true`) {
		t.Fatalf("update_entry failed: %s", res.Body)
	}
	s.AssertDatabaseHas(database.Table, db.Values{"id": e.ID, "status": "published"})

	res = rpc(agent, mcpToken, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"content_problems","arguments":{}}}`).AssertOK()
	if strings.Contains(res.Body, `"isError":true`) || strings.Contains(res.Body, "migrate") {
		t.Fatalf("content_problems = %s", res.Body)
	}

	rpc(agent, mcpToken, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"delete_entry","arguments":{"id":"`+e.ID+`"}}}`).AssertOK()
	s.AssertDatabaseMissing(database.Table, db.Values{"id": e.ID})
}

// Importing another content directory brings its collections and
// blueprints along, so its entries have somewhere to go.
func TestImportBringsCollectionsAlong(t *testing.T) {
	t.Parallel()
	files := newSite(t)
	writeFile(t, files.dir, "collections/news.yaml", "title: News\nblueprint: page\n")
	reloadStore(t, files)
	files.save(t, &content.Entry{Collection: "news", Slug: "launch", Data: map[string]any{"title": "Launch"}})

	s := newSite(t, onDatabase()...)
	got := decode[importReport](t, s.Command("skriveri:import "+files.dir+" --json").AssertSuccessful())
	if got.Collections != 3 || got.Blueprints != 2 || got.Entries.Created != 1 {
		t.Fatalf("import = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "collections", "news.yaml")); err != nil {
		t.Fatalf("the news collection was not imported: %v", err)
	}
	if e, err := s.cms.EntryBySlug(s.ctx(), "news", "launch"); err != nil || e.Data["title"] != "Launch" {
		t.Fatalf("the news entry = %v, %v", e, err)
	}
}

// With SKRIVERI_TEST_DATABASE_URL set, each test works in a database of its
// own on the server, which is gone when the test ends.
func TestEachTestOnAServerHasADatabaseOfItsOwn(t *testing.T) {
	server := os.Getenv(rootDatabaseURL)
	if server == "" {
		t.Skipf("set %s to run the database-driver tests on a server", rootDatabaseURL)
	}
	t.Parallel()
	current := func(s *site) string {
		query := "select database()"
		if db.From(s.ctx()).Dialect() == db.Postgres {
			query = "select current_database()"
		}
		name, err := db.SelectOne[string](s.ctx(), query)
		if err != nil {
			t.Fatal(err)
		}
		return name
	}
	var names []string
	for _, slug := range []string{"one", "two"} {
		t.Run(slug, func(t *testing.T) {
			s := newSite(t, onDatabase()...)
			s.post(t, "hello", "Hello", "")
			s.AssertDatabaseCount(database.Table, 1)
			names = append(names, current(s))
		})
	}
	if len(names) != 2 || names[0] == names[1] {
		t.Fatalf("the tests' databases are %q, want two of their own", names)
	}

	admin, err := db.Open(db.Config{URL: server}, postgres.Driver, mysql.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx := admin.Context(t.Context())
	query := "select count(*) from information_schema.schemata where schema_name in (?, ?)"
	if admin.Dialect() == db.Postgres {
		query = "select count(*) from pg_database where datname in (?, ?)"
	}
	if n, err := db.SelectOne[int64](ctx, query, names[0], names[1]); err != nil || n != 0 {
		t.Errorf("%d of the databases %q are left after their tests, %v; want none", n, names, err)
	}
}
