// Package migrations holds the migrations of Skriveri's database storage
// driver: the skriveri_entries, skriveri_terms, skriveri_globals,
// skriveri_revisions, skriveri_submissions, skriveri_form_locks and skriveri_working_copies tables, and the site columns
// multi-site adds. An
// application that stores content in its database registers them in a
// package's Register method, or in its own list:
//
//	app.Migrations(migrations.All...)
//
// and creates the table with its migrate command.
package migrations

import (
	"context"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/caskstack/skriveri/storage/database/internal/searchindex"
)

// All are the driver's migrations, which migrate runs in name order. Laravel
// Go migrations run forward only: a later change to the table comes as a
// new migration at the end of the list.
var All = []db.Migration{
	{Name: "2026_12_06_000000_create_skriveri_entries_table", Run: createSkriveriEntriesTable},
	{Name: "2026_12_07_000000_add_search_to_skriveri_entries_table", Run: addSearchToSkriveriEntriesTable},
	{Name: "2026_12_08_000000_create_skriveri_terms_table", Run: createSkriveriTermsTable},
	{Name: "2026_12_08_000100_create_skriveri_globals_table", Run: createSkriveriGlobalsTable},
	{Name: "2026_12_09_000200_create_skriveri_revisions_table", Run: createSkriveriRevisionsTable},
	{Name: "2026_12_10_000000_add_sites_to_skriveri_tables", Run: addSitesToSkriveriTables},
	{Name: "2026_12_11_000000_create_skriveri_submissions_table", Run: createSkriveriSubmissionsTable},
	{Name: "2026_12_15_000000_create_skriveri_working_copies_table", Run: createSkriveriWorkingCopiesTable},
	{Name: "2026_12_16_000000_add_skriveri_entry_full_text", Run: addEntryFullText},
	{Name: "2026_12_16_000100_create_skriveri_form_locks_table", Run: createSkriveriFormLocksTable},
	{Name: "2026_12_17_000000_add_dispatched_to_skriveri_submissions_table", Run: addDispatchedToSkriveriSubmissionsTable},
}

// createSkriveriEntriesTable creates the skriveri_entries table. Its text
// columns compare and sort byte-wise, as Skriveri's queries do, and their
// indexes serve that order: SQLite compares text byte-wise by default; on
// PostgreSQL they use the "C" collation; on MySQL and MariaDB they are
// utf8mb4 with a binary collation that does not ignore trailing spaces
// (utf8mb4_0900_bin and utf8mb4_nopad_bin), so slugs are unique and
// compared case-sensitively there too.
func createSkriveriEntriesTable(ctx context.Context) error {
	dialect := db.From(ctx).Dialect()
	collation := map[db.Dialect]string{
		db.Postgres: "C",
		db.MySQL:    "utf8mb4_0900_bin",
		db.MariaDB:  "utf8mb4_nopad_bin",
	}[dialect]
	text := func(c *db.Column) *db.Column {
		if collation != "" {
			c.Collation(collation)
		}
		return c
	}
	return schema.Create(ctx, "skriveri_entries", func(table *schema.Blueprint) {
		if dialect == db.MySQL || dialect == db.MariaDB {
			table.Charset("utf8mb4")
		}
		text(table.ULID("id")).Primary()
		text(table.String("collection").Length(64))
		text(table.String("slug").Length(200))
		text(table.String("status").Length(16))
		table.Timestamp("date").Nullable()
		table.JSONB("data")
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Unique("collection", "slug")
		table.Index("collection", "status", "date")
	})
}

// createSkriveriTermsTable creates the skriveri_terms table, which holds
// the stored data of terms: one row per term that has a title or field
// values, keyed by taxonomy and slug. Its text columns compare byte-wise,
// as the entries table's do.
func createSkriveriTermsTable(ctx context.Context) error {
	dialect := db.From(ctx).Dialect()
	collation := map[db.Dialect]string{
		db.Postgres: "C",
		db.MySQL:    "utf8mb4_0900_bin",
		db.MariaDB:  "utf8mb4_nopad_bin",
	}[dialect]
	text := func(c *db.Column) *db.Column {
		if collation != "" {
			c.Collation(collation)
		}
		return c
	}
	return schema.Create(ctx, "skriveri_terms", func(table *schema.Blueprint) {
		if dialect == db.MySQL || dialect == db.MariaDB {
			table.Charset("utf8mb4")
		}
		text(table.String("taxonomy").Length(64))
		text(table.String("slug").Length(200))
		text(table.String("title").Length(255))
		table.JSONB("data")
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Primary("taxonomy", "slug")
	})
}

// addSearchToSkriveriEntriesTable adds the search column, which holds each
// entry's string field values lowercased (see the searchindex package), and
// fills it for the entries already there.
func addSearchToSkriveriEntriesTable(ctx context.Context) error {
	if err := schema.Alter(ctx, "skriveri_entries", func(table *schema.Blueprint) {
		table.JSONB("search").Nullable()
	}); err != nil {
		return err
	}
	d := db.From(ctx).Dialect()
	table, id, data, search := d.Quote("skriveri_entries"), d.Quote("id"), d.Quote("data"), d.Quote("search")
	type row struct {
		ID   string `db:"id"`
		Data string `db:"data"`
	}
	after := ""
	for {
		rows, err := db.Select[row](context.WithoutCancel(ctx), "select "+id+", "+data+" from "+table+" where "+id+" > ? order by "+id+" limit 500", after)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, r := range rows {
			index, err := searchindex.Build(r.Data, nil)
			if err != nil {
				return fmt.Errorf("skriveri: entry %s has data that is not a JSON object: %w", r.ID, err)
			}
			if _, err := db.Exec(ctx, "update "+table+" set "+search+" = ? where "+id+" = ?", index, r.ID); err != nil {
				return err
			}
		}
		after = rows[len(rows)-1].ID
	}
}

// createSkriveriGlobalsTable creates the skriveri_globals table, which
// holds the values of global sets: one row per set, keyed by the set's
// handle, with its values as a JSON object. The handle compares byte-wise,
// as the entries table's text columns do.
func createSkriveriGlobalsTable(ctx context.Context) error {
	dialect := db.From(ctx).Dialect()
	collation := map[db.Dialect]string{
		db.Postgres: "C",
		db.MySQL:    "utf8mb4_0900_bin",
		db.MariaDB:  "utf8mb4_nopad_bin",
	}[dialect]

	return schema.Create(ctx, "skriveri_globals", func(table *schema.Blueprint) {
		if dialect == db.MySQL || dialect == db.MariaDB {
			table.Charset("utf8mb4")
		}
		handle := table.String("handle").Length(64)
		if collation != "" {
			handle.Collation(collation)
		}
		handle.Primary()
		table.JSONB("data")
		table.Timestamp("updated_at")
	})
}
