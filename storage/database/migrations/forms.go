package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// createSkriveriSubmissionsTable creates the skriveri_submissions table,
// which holds what visitors sent to forms: one row per submission. The text
// columns that identify a submission compare byte-wise, as the entries
// table's do, and one index serves listing a form's submissions in a site,
// by status, newest first. The site is empty for the default site.
func createSkriveriSubmissionsTable(ctx context.Context) error {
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

	return schema.Create(ctx, "skriveri_submissions", func(table *schema.Blueprint) {
		if dialect == db.MySQL || dialect == db.MariaDB {
			table.Charset("utf8mb4")
		}
		text(table.ULID("id")).Primary()
		text(table.String("form").Length(64))
		// Empty for the default site.
		text(table.String("site").Length(64).Default(""))
		// submitted or spam.
		text(table.String("status").Length(16))
		table.Boolean("fake").Default(false)
		table.JSONB("data")
		table.Timestamp("created_at")
		table.Timestamp("finalized_at").Nullable()

		table.Index("form", "site", "status", "id")
	})
}

// A row per limited form gives concurrent submissions a common lock even
// when no one has submitted yet. No counter needs to be reconciled on
// deletions, imports, moderation or the start of a new limit period.
func createSkriveriFormLocksTable(ctx context.Context) error {
	return schema.Create(ctx, "skriveri_form_locks", func(table *schema.Blueprint) {
		table.String("handle").Length(64).Primary()
	})
}

// addDispatchedToSkriveriSubmissionsTable adds the column that holds the IDs
// of the connections already dispatched, as a JSON list, for a submission
// that is not finalized.
func addDispatchedToSkriveriSubmissionsTable(ctx context.Context) error {
	return schema.Alter(ctx, "skriveri_submissions", func(table *schema.Blueprint) {
		table.Text("dispatched").Nullable()
	})
}
