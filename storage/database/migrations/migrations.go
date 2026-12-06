// Package migrations holds the migrations of Skriveri's database storage
// driver. An application that stores entries in its database registers
// them in a package's Register method, or in its own list:
//
//	app.Migrations(migrations.All...)
//
// and creates the table with its migrate command.
package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// All are the driver's migrations, which migrate runs in name order. Laravel
// Go migrations run forward only: a later change to the table comes as a
// new migration at the end of the list.
var All = []db.Migration{
	{Name: "2026_12_06_000000_create_skriveri_entries_table", Run: createSkriveriEntriesTable},
}

// createSkriveriEntriesTable creates the skriveri_entries table. On
// PostgreSQL the text columns use the "C" collation, so they compare and
// sort byte-wise as Skriveri's queries do, and their indexes serve that
// order; SQLite compares text byte-wise by default.
func createSkriveriEntriesTable(ctx context.Context) error {
	postgres := db.From(ctx).Dialect() == db.Postgres
	text := func(c *db.Column) *db.Column {
		if postgres {
			c.Collation("C")
		}
		return c
	}
	return schema.Create(ctx, "skriveri_entries", func(table *schema.Blueprint) {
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
