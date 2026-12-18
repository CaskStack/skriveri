package database_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/database/migrations"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// TestSubmissionContract runs the submission contract suite as an
// application uses the driver, with the application's context.
func TestSubmissionContract(t *testing.T) {
	storagetest.RunSubmissions(t, func(t *testing.T) (storage.SubmissionRepository, context.Context) {
		client := newApp(t)
		return database.NewSubmissions(), client.Context()
	})
}

// TestSubmissionContractDialects runs the submission contract suite on
// SQLite and on PostgreSQL, MySQL, and MariaDB when they are configured.
func TestSubmissionContractDialects(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  string
		open func(t *testing.T) *db.DB
	}{
		{"sqlite", "", func(t *testing.T) *db.DB { _, conn := openSQLite(t, db.Config{}); return conn }},
		{"postgres", postgresURL, func(t *testing.T) *db.DB { _, conn := openPostgres(t, db.Config{}); return conn }},
		{"mysql", mysqlURL, func(t *testing.T) *db.DB { _, conn := openMySQL(t, mysqlURL, db.Config{}); return conn }},
		{"mariadb", mariadbURL, func(t *testing.T) *db.DB { _, conn := openMySQL(t, mariadbURL, db.Config{}); return conn }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.env != "" && os.Getenv(tc.env) == "" {
				t.Skipf("set %s to run the submission contract suite on %s", tc.env, tc.name)
			}
			storagetest.RunSubmissions(t, func(t *testing.T) (storage.SubmissionRepository, context.Context) {
				return database.NewSubmissions(), bind(t, tc.open(t))
			})
		})
	}
}

// TestSubmissionsTable checks the table the migration creates.
func TestSubmissionsTable(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		if has, err := schema.HasColumns(ctx, database.SubmissionsTable, "id", "form", "site", "status", "fake", "data", "created_at", "finalized_at", "dispatched"); err != nil || !has {
			t.Fatalf("columns: %v, %v", has, err)
		}
		last := ""
		for _, m := range migrations.All {
			if strings.Contains(m.Name, "create_skriveri_submissions") {
				last = m.Name
			}
		}
		if last != "2026_12_11_000000_create_skriveri_submissions_table" {
			t.Errorf("the submissions migration is named %q", last)
		}
		// The site defaults to the default site, and a fake to real.
		d := conn.Dialect()
		id := content.NewID()
		if _, err := db.Exec(ctx, "insert into "+d.Quote(database.SubmissionsTable)+" ("+d.Quote("id")+", "+d.Quote("form")+", "+d.Quote("status")+", "+d.Quote("data")+", "+d.Quote("created_at")+") values (?, 'contact', 'submitted', ?, ?)",
			id, `{"name":"Ada"}`, time.Now().UTC().Truncate(time.Second)); err != nil {
			t.Fatal(err)
		}
		got, err := database.NewSubmissions().Find(ctx, "contact", id)
		if err != nil || got.Site != "" || got.Fake || got.FinalizedAt != nil || got.Data["name"] != "Ada" {
			t.Fatalf("Find of a row inserted with the defaults = %+v, %v", got, err)
		}
		// The ID is the primary key.
		if _, err := db.Exec(ctx, "insert into "+d.Quote(database.SubmissionsTable)+" ("+d.Quote("id")+", "+d.Quote("form")+", "+d.Quote("status")+", "+d.Quote("data")+", "+d.Quote("created_at")+") values (?, 'contact', 'submitted', ?, ?)",
			id, `{}`, time.Now().UTC().Truncate(time.Second)); err == nil || !db.IsUniqueViolation(err) {
			t.Errorf("inserting the same ID twice: %v, want a unique violation", err)
		}
	})
}

// TestSubmissionIDInAnotherForm checks that an ID another form's
// submission has is refused, not moved.
func TestSubmissionIDInAnotherForm(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		r := database.NewSubmissions()
		a := &content.Submission{Form: "alpha", Data: map[string]any{"n": "a"}}
		if err := r.Save(ctx, a); err != nil {
			t.Fatal(err)
		}
		err := r.Save(ctx, &content.Submission{ID: a.ID, Form: "beta"})
		if err == nil || !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "beta") {
			t.Fatalf("saving an ID that another form's submission has = %v; want an error naming both forms", err)
		}
		if got, err := r.Find(ctx, "alpha", a.ID); err != nil || got.Data["n"] != "a" {
			t.Fatalf("the refused save changed the submission: %+v, %v", got, err)
		}
	})
}

// TestSubmissionsInATransaction checks that a save in a rolled back
// transaction is rolled back, and that Save works inside one.
func TestSubmissionsInATransaction(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		r := database.NewSubmissions()
		s := &content.Submission{Form: "contact"}
		errRollback := os.ErrInvalid
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := r.Save(ctx, s); err != nil {
				return err
			}
			if n, err := r.Count(ctx, storage.SubmissionQuery{Form: "contact"}); err != nil || n != 1 {
				t.Errorf("Count inside the transaction = %d, %v", n, err)
			}
			return errRollback
		})
		if err != errRollback {
			t.Fatalf("Transaction = %v", err)
		}
		if n, err := r.Count(ctx, storage.SubmissionQuery{Form: "contact"}); err != nil || n != 0 {
			t.Fatalf("after the rollback, Count = %d, %v; want 0", n, err)
		}
	})
}

// TestSubmissionCheck checks that a row that cannot be read is reported,
// once, and no longer once it is gone.
func TestSubmissionCheck(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		r := database.NewSubmissions()
		good := &content.Submission{Form: "contact", Data: map[string]any{"a": "b"}}
		if err := r.Save(ctx, good); err != nil {
			t.Fatal(err)
		}
		if problems, err := r.CheckSubmissions(ctx); err != nil || len(problems) != 0 {
			t.Fatalf("CheckSubmissions = %v, %v; want none", problems, err)
		}
		bad := content.NewID()
		d := conn.Dialect()
		if _, err := db.Exec(ctx, "insert into "+d.Quote(database.SubmissionsTable)+" ("+d.Quote("id")+", "+d.Quote("form")+", "+d.Quote("status")+", "+d.Quote("data")+", "+d.Quote("created_at")+") values (?, 'contact', 'archived', ?, ?)",
			bad, `{}`, good.CreatedAt); err != nil {
			t.Fatal(err)
		}
		problems, err := r.CheckSubmissions(ctx)
		if err != nil || len(problems) != 1 || !strings.Contains(problems[0].Path, bad) || !strings.Contains(problems[0].Err.Error(), "archived") {
			t.Fatalf("CheckSubmissions = %+v, %v; want the bad row", problems, err)
		}
		if _, err := r.List(ctx, storage.SubmissionQuery{Form: "contact"}); err == nil {
			t.Fatal("List with an unreadable row: no error")
		}
		if _, err := db.Exec(ctx, "delete from "+d.Quote(database.SubmissionsTable)+" where "+d.Quote("id")+" = ?", bad); err != nil {
			t.Fatal(err)
		}
		if problems, err := r.CheckSubmissions(ctx); err != nil || len(problems) != 0 {
			t.Fatalf("after deleting the bad row, CheckSubmissions = %v, %v", problems, err)
		}
	})
}

// TestSubmissionsWithoutTable checks that a database without the
// submissions table fails with an error a person can act on.
func TestSubmissionsWithoutTable(t *testing.T) {
	_, conn := openSQLite(t, db.Config{})
	ctx := bind(t, conn)
	if _, err := db.Exec(ctx, "drop table "+database.SubmissionsTable); err != nil {
		t.Fatal(err)
	}
	r := database.NewSubmissions()
	if _, err := r.CheckSubmissions(ctx); err == nil {
		t.Fatal("CheckSubmissions without the table: no error")
	}
	if err := r.Save(ctx, &content.Submission{Form: "contact"}); err == nil || !strings.Contains(err.Error(), "submission") {
		t.Fatalf("Save without the table = %v", err)
	}
}

// TestSubmissionsWithoutAContext checks the error of a context that carries
// no database.
func TestSubmissionsWithoutAContext(t *testing.T) {
	r := database.NewSubmissions()
	if _, err := r.List(context.Background(), storage.SubmissionQuery{Form: "contact"}); err == nil || !strings.Contains(err.Error(), "database") {
		t.Fatalf("List without a database = %v", err)
	}
}

func TestFormLimitUpgrade(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		at := slices.IndexFunc(migrations.All, func(m db.Migration) bool {
			return m.Name == "2026_12_16_000100_create_skriveri_form_locks_table"
		})
		if at <= 0 {
			t.Fatal("missing form locks migration")
		}
		if _, err := (db.Migrator{DB: conn, Migrations: migrations.All[:at]}).Fresh(ctx); err != nil {
			t.Fatal(err)
		}
		repo := database.NewSubmissions()
		d := conn.Dialect()
		if _, err := db.Exec(ctx, "insert into "+d.Quote(database.SubmissionsTable)+" ("+d.Quote("id")+", "+d.Quote("form")+", "+d.Quote("status")+", "+d.Quote("data")+", "+d.Quote("created_at")+") values (?, 'contact', 'submitted', ?, ?)",
			content.NewID(), `{}`, time.Now().UTC().Truncate(time.Second)); err != nil {
			t.Fatal(err)
		}
		probe := newStore(t, ctx).Entries().(*database.Entries)
		if err := probe.CheckSchema(ctx); err == nil || !strings.Contains(err.Error(), "skriveri_form_locks") {
			t.Fatalf("schema check before migration: %v", err)
		}
		if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if err := probe.CheckSchema(ctx); err != nil {
			t.Fatal(err)
		}
		if saved, err := repo.SaveWithinLimit(ctx, &content.Submission{Form: "contact"}, time.Time{}, 1); err != nil || saved {
			t.Fatalf("admission to a form already full before migration: %v, %v", saved, err)
		}
	})
}
