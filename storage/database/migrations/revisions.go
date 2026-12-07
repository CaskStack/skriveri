package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// createSkriveriRevisionsTable creates the skriveri_revisions table, which
// holds revisions: one row per snapshot of an entry or a global set's
// values. Rows are only ever inserted and pruned, never changed. The text
// columns that identify a revision and its subject compare byte-wise, as
// the entries table's do, and one index serves listing a subject's
// revisions newest first.
func createSkriveriRevisionsTable(ctx context.Context) error {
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

	return schema.Create(ctx, "skriveri_revisions", func(table *schema.Blueprint) {
		if dialect == db.MySQL || dialect == db.MariaDB {
			table.Charset("utf8mb4")
		}
		text(table.ULID("id")).Primary()
		// entry or global.
		text(table.String("subject").Length(16))
		// The entry's collection, or the global set's handle.
		text(table.String("handle").Length(64))
		// The entry's ID; empty for a global set.
		text(table.String("entry").Length(26))
		text(table.String("action").Length(16))
		table.String("actor_id").Length(255)
		table.String("actor_name").Length(255)
		table.Text("message")
		// slug, status, date, entry_created_at, and data.
		table.JSONB("snapshot")
		table.Timestamp("created_at")

		table.Index("subject", "handle", "entry", "id")
	})
}
