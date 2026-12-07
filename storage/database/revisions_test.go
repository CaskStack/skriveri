package database_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// TestRevisionContract runs the revision contract suite as an application
// uses the driver, with the application's context.
func TestRevisionContract(t *testing.T) {
	storagetest.RunRevisions(t, func(t *testing.T) (storage.RevisionRepository, context.Context) {
		client := newApp(t)
		return database.NewRevisions(), client.Context()
	})
}

// TestRevisionContractDialects runs the revision contract suite on SQLite
// and on PostgreSQL, MySQL, and MariaDB when they are configured.
func TestRevisionContractDialects(t *testing.T) {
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
				t.Skipf("set %s to run the revision contract suite on %s", tc.env, tc.name)
			}
			storagetest.RunRevisions(t, func(t *testing.T) (storage.RevisionRepository, context.Context) {
				return database.NewRevisions(), bind(t, tc.open(t))
			})
		})
	}
}

// TestRevisionCheck checks that a row that cannot be read is reported,
// once, and no longer once it is gone.
func TestRevisionCheck(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		r := database.NewRevisions()
		good := &content.Revision{Subject: content.GlobalSubject("site"), Action: content.RevisionUpdated, Data: map[string]any{"a": "b"}}
		if err := r.Add(ctx, good); err != nil {
			t.Fatal(err)
		}
		if problems, err := r.CheckRevisions(ctx); err != nil || len(problems) != 0 {
			t.Fatalf("CheckRevisions = %v, %v; want none", problems, err)
		}
		bad := content.NewID()
		d := conn.Dialect()
		if _, err := db.Exec(ctx, "insert into "+d.Quote(database.RevisionsTable)+" ("+d.Quote("id")+", "+d.Quote("subject")+", "+d.Quote("handle")+", "+d.Quote("entry")+", "+d.Quote("action")+", "+d.Quote("actor_id")+", "+d.Quote("actor_name")+", "+d.Quote("message")+", "+d.Quote("snapshot")+", "+d.Quote("created_at")+") values (?, 'global', 'site', '', 'archived', '', '', '', ?, ?)",
			bad, `{"data": {}}`, good.CreatedAt); err != nil {
			t.Fatal(err)
		}
		problems, err := r.CheckRevisions(ctx)
		if err != nil || len(problems) != 1 || !strings.Contains(problems[0].Path, bad) || !strings.Contains(problems[0].Err.Error(), "archived") {
			t.Fatalf("CheckRevisions = %+v, %v; want the bad row", problems, err)
		}
		if _, err := r.List(ctx, content.GlobalSubject("site"), storage.RevisionPage{}); err == nil {
			t.Fatal("List with an unreadable row: no error")
		}
		if _, err := db.Exec(ctx, "delete from "+d.Quote(database.RevisionsTable)+" where "+d.Quote("id")+" = ?", bad); err != nil {
			t.Fatal(err)
		}
		if problems, err := r.CheckRevisions(ctx); err != nil || len(problems) != 0 {
			t.Fatalf("after deleting the bad row, CheckRevisions = %v, %v", problems, err)
		}
	})
}

// TestRevisionsWithoutTable checks that a database without the revisions
// table fails with an error a person can act on.
func TestRevisionsWithoutTable(t *testing.T) {
	_, conn := openSQLite(t, db.Config{})
	ctx := bind(t, conn)
	if _, err := db.Exec(ctx, "drop table "+database.RevisionsTable); err != nil {
		t.Fatal(err)
	}
	r := database.NewRevisions()
	if _, err := r.CheckRevisions(ctx); err == nil {
		t.Fatal("CheckRevisions without the table: no error")
	}
	if err := r.Add(ctx, &content.Revision{Subject: content.GlobalSubject("site"), Action: content.RevisionUpdated}); err == nil || !strings.Contains(err.Error(), "revision") {
		t.Fatalf("Add without the table = %v", err)
	}
}
