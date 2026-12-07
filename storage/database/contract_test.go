package database_test

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/migrations"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// postgresURL names the PostgreSQL database the PostgreSQL tests use. Each
// test works in a schema of its own in it, which it drops when it ends.
const postgresURL = "SKRIVERI_TEST_POSTGRES_URL"

// mysqlURL and mariadbURL name a MySQL and a MariaDB server, as
// mysql://root@127.0.0.1:3306/skriveri_test and
// mariadb://root@127.0.0.1:3307/skriveri_test. Each test works in a
// database of its own on the server, which it drops when it ends, so the
// user must be allowed to create databases.
const (
	mysqlURL   = "SKRIVERI_TEST_MYSQL_URL"
	mariadbURL = "SKRIVERI_TEST_MARIADB_URL"
)

// newConfig opens a flat-file store for configuration only.
func newConfig(t testing.TB, dir string) *flatfile.Store {
	t.Helper()
	config, err := flatfile.Open(dir, flatfile.WithoutEntries(), flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { config.Close() })
	return config
}

// newApp builds an application whose default database is a new SQLite file,
// migrated with the application's migrate command, as an application that
// installs Skriveri would be.
func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	url := "sqlite://" + filepath.Join(t.TempDir(), "database.sqlite")
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{"DATABASE_URL": url})}, with...)
	client := laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
	}, with...)
	client.Command("migrate --force").AssertSuccessful()
	return client
}

// openSQLite opens a new, migrated SQLite file outside any application and
// returns a context bound to it.
func openSQLite(t testing.TB, cfg db.Config) (context.Context, *db.DB) {
	t.Helper()
	cfg.URL = "sqlite://" + filepath.Join(t.TempDir(), "database.sqlite")
	return openMigrated(t, cfg, sqlite.Driver)
}

// openPostgres opens the PostgreSQL database that SKRIVERI_TEST_POSTGRES_URL
// names, in a new schema, migrated, and returns a context bound to it. It
// skips the test when the variable is not set.
func openPostgres(t testing.TB, cfg db.Config) (context.Context, *db.DB) {
	t.Helper()
	url := os.Getenv(postgresURL)
	if url == "" {
		t.Skipf("set %s to a PostgreSQL database URL, such as postgres://postgres@127.0.0.1/skriveri_test, to run the PostgreSQL tests", postgresURL)
	}
	admin, err := db.Open(db.Config{URL: url}, postgres.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "skriveri_test_" + strings.ToLower(content.NewID())
	actx := admin.Context(context.Background())
	if _, err := db.Exec(actx, "create schema "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(actx, "drop schema "+schema+" cascade"); err != nil {
			t.Errorf("dropping schema %s: %v", schema, err)
		}
	})
	cfg.URL = url
	cfg.Init = append(cfg.Init, "set search_path to "+schema)
	return openMigrated(t, cfg, postgres.Driver)
}

// openMySQL opens a new database on the MySQL or MariaDB server that the
// environment variable env names, migrated, and returns a context bound to
// it. It skips the test when the variable is not set.
func openMySQL(t testing.TB, env string, cfg db.Config) (context.Context, *db.DB) {
	t.Helper()
	raw := os.Getenv(env)
	if raw == "" {
		t.Skipf("set %s to a database URL, such as mysql://root@127.0.0.1:3306/skriveri_test (mariadb:// for MariaDB), to run these tests on it", env)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("%s: %v", env, err)
	}
	admin, err := db.Open(db.Config{URL: raw}, mysql.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	name := "skriveri_test_" + strings.ToLower(content.NewID())
	actx := admin.Context(context.Background())
	if _, err := db.Exec(actx, "create database "+name+" character set utf8mb4"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(actx, "drop database "+name); err != nil {
			t.Errorf("dropping database %s: %v", name, err)
		}
	})
	u.Path = "/" + name
	cfg.URL = u.String()
	return openMigrated(t, cfg, mysql.Driver)
}

func openMigrated(t testing.TB, cfg db.Config, driver db.Driver) (context.Context, *db.DB) {
	t.Helper()
	conn, err := db.Open(cfg, driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx := conn.Context(context.Background())
	if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
		t.Fatalf("migrating: %v", err)
	}
	return ctx, conn
}

// bind returns a context for t's lifetime whose queries run on conn.
func bind(t testing.TB, conn *db.DB) context.Context {
	return conn.Context(t.Context())
}

// TestContract runs the contract suite as an application uses the driver:
// each call carries the application's context, whose default database is
// SQLite.
func TestContract(t *testing.T) {
	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		client := newApp(t)
		return database.NewStore(newConfig(t, t.TempDir())), client.Context()
	})
}

// TestContractWithoutAContentDirectory runs the contract suite with a
// configuration directory that does not exist yet, as in a new application:
// the first save creates it.
func TestContractWithoutAContentDirectory(t *testing.T) {
	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		client := newApp(t)
		return database.NewStore(newConfig(t, filepath.Join(t.TempDir(), "content"))), client.Context()
	})
}

// TestContractConnection runs the contract suite with a context bound to a
// database opened outside any application.
func TestContractConnection(t *testing.T) {
	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		_, conn := openSQLite(t, db.Config{})
		return database.NewStore(newConfig(t, t.TempDir())), bind(t, conn)
	})
}

// TestContractPostgres runs the contract suite on PostgreSQL when
// SKRIVERI_TEST_POSTGRES_URL is set.
func TestContractPostgres(t *testing.T) {
	if os.Getenv(postgresURL) == "" {
		t.Skipf("set %s to a PostgreSQL database URL, such as postgres://postgres@127.0.0.1/skriveri_test, to run the contract suite on PostgreSQL", postgresURL)
	}
	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		_, conn := openPostgres(t, db.Config{})
		return database.NewStore(newConfig(t, t.TempDir())), bind(t, conn)
	})
}

// TestContractMySQL runs the contract suite on MySQL when
// SKRIVERI_TEST_MYSQL_URL is set.
func TestContractMySQL(t *testing.T) {
	if os.Getenv(mysqlURL) == "" {
		t.Skipf("set %s to a MySQL database URL, such as mysql://root@127.0.0.1:3306/skriveri_test, to run the contract suite on MySQL", mysqlURL)
	}
	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		_, conn := openMySQL(t, mysqlURL, db.Config{})
		return database.NewStore(newConfig(t, t.TempDir())), bind(t, conn)
	})
}

// TestContractMariaDB runs the contract suite on MariaDB when
// SKRIVERI_TEST_MARIADB_URL is set.
func TestContractMariaDB(t *testing.T) {
	if os.Getenv(mariadbURL) == "" {
		t.Skipf("set %s to a MariaDB database URL, such as mariadb://root@127.0.0.1:3306/skriveri_test, to run the contract suite on MariaDB", mariadbURL)
	}
	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		_, conn := openMySQL(t, mariadbURL, db.Config{})
		return database.NewStore(newConfig(t, t.TempDir())), bind(t, conn)
	})
}

// dialects runs a test on SQLite and, when configured, PostgreSQL, MySQL,
// and MariaDB, with a context bound to a new, migrated database.
func dialects(t *testing.T, test func(t *testing.T, ctx context.Context, conn *db.DB)) {
	dialectsWith(t, func() db.Config { return db.Config{} }, test)
}

// dialectsWith is dialects with a database configuration, such as a query
// listener.
func dialectsWith(t *testing.T, cfg func() db.Config, test func(t *testing.T, ctx context.Context, conn *db.DB)) {
	t.Run("sqlite", func(t *testing.T) {
		_, conn := openSQLite(t, cfg())
		test(t, bind(t, conn), conn)
	})
	t.Run("postgres", func(t *testing.T) {
		_, conn := openPostgres(t, cfg())
		test(t, bind(t, conn), conn)
	})
	t.Run("mysql", func(t *testing.T) {
		_, conn := openMySQL(t, mysqlURL, cfg())
		test(t, bind(t, conn), conn)
	})
	t.Run("mariadb", func(t *testing.T) {
		_, conn := openMySQL(t, mariadbURL, cfg())
		test(t, bind(t, conn), conn)
	})
}
