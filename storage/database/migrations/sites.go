package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// addSitesToSkriveriTables gives entries, global values, and revisions a
// site, for installations that serve several sites from one database.
//
// The default site is stored as an empty string rather than by its handle, so every row
// that exists when the migration runs belongs to the default site with no
// data to move, and the default site's handle can change later (an
// extension that adds sites to an installation that had none) without touching a
// row. The site columns compare byte-wise, as the other text columns do.
//
//   - skriveri_entries gains site (default empty) and origin (the ULID of the
//     entry a localisation translates; null for an original, so it is
//     missing to queries as an empty origin is), an index on origin, and a
//     unique index on (collection, site, slug) instead of (collection,
//     slug): a slug is unique per collection and site.
//   - skriveri_globals gains site, and its primary key becomes (handle,
//     site): one row per set and site.
//   - skriveri_revisions gains site, the site of a global set's values (empty for
//     entries, whose site is in the snapshot), and its subject index
//     includes it.
func addSitesToSkriveriTables(ctx context.Context) error {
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
	if err := schema.Alter(ctx, "skriveri_entries", func(table *schema.Blueprint) {
		text(table.String("site").Length(64).Default(""))
		text(table.ULID("origin").Nullable())
	}); err != nil {
		return err
	}
	if err := schema.Alter(ctx, "skriveri_entries", func(table *schema.Blueprint) {
		table.DropUnique("skriveri_entries_collection_slug_unique")
		table.Unique("collection", "site", "slug")
		table.Index("origin")
	}); err != nil {
		return err
	}
	if err := schema.Alter(ctx, "skriveri_globals", func(table *schema.Blueprint) {
		text(table.String("site").Length(64).Default(""))
	}); err != nil {
		return err
	}
	if err := schema.Alter(ctx, "skriveri_globals", func(table *schema.Blueprint) {
		table.DropPrimary()
		table.Primary("handle", "site")
	}); err != nil {
		return err
	}
	if err := schema.Alter(ctx, "skriveri_revisions", func(table *schema.Blueprint) {
		text(table.String("site").Length(64).Default(""))
	}); err != nil {
		return err
	}
	return schema.Alter(ctx, "skriveri_revisions", func(table *schema.Blueprint) {
		table.DropIndex("skriveri_revisions_subject_handle_entry_id_index")
		table.Index("subject", "handle", "entry", "site", "id")
	})
}
