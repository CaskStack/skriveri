package database

import (
	"context"
	"fmt"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// CheckSchema inspects the live entry, search, scheduling and form schema without
// writing a probe entry or relying on the migration ledger. In particular,
// counting entries succeeds even when a save would fail on search_words.
func (r *Entries) CheckSchema(ctx context.Context) error {
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return err
	}
	columns, err := schema.Columns(ctx, Table)
	if err != nil {
		return err
	}
	if len(columns) == 0 {
		return fmt.Errorf("skriveri: missing or inaccessible table %s", Table)
	}
	for _, name := range []string{"id", "collection", "site", "origin", "slug", "status", "date", "data", "created_at", "updated_at", "search", "search_words"} {
		if !slices.ContainsFunc(columns, func(c db.ColumnInfo) bool { return c.Name == name }) {
			return fmt.Errorf("skriveri: missing %s.%s required for entry saves and searches", Table, name)
		}
	}
	if ok, err := schema.HasColumns(ctx, copyTable, "entry_id", "copy_version", "publish_at", "snapshot"); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("skriveri: missing or incomplete %s required for scheduled publication", copyTable)
	}

	if ok, err := schema.HasColumns(ctx, formLocksTable, "handle"); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("skriveri: missing or incomplete %s required for form submission limits", formLocksTable)
	}

	if ok, err := schema.HasColumns(ctx, SubmissionsTable, "dispatched"); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("skriveri: missing %s.dispatched required for redelivering form submissions: run migrate", SubmissionsTable)
	}

	// Detect a partially applied full-text migration, even if the column exists.
	var ready bool
	switch d.Dialect {
	case db.SQLite:
		var n int
		n, err = db.SelectOne[int](ctx, `select count(*) from sqlite_master where
			(type='table' and name='skriveri_entries_fts') or
			(type='trigger' and tbl_name='skriveri_entries' and name in ('skriveri_words_insert','skriveri_words_update','skriveri_words_delete'))`)
		ready = n == 4
	case db.Postgres:
		ready, err = schema.HasIndex(ctx, Table, "skriveri_entries_words")
	case db.MySQL, db.MariaDB:
		var n int
		n, err = db.SelectOne[int](ctx, `select count(*) from information_schema.statistics
			where table_schema=database() and table_name='skriveri_entries'
			and column_name='search_words' and index_type='FULLTEXT'`)
		ready = n > 0
	}
	if err != nil {
		return err
	}
	if !ready {
		return fmt.Errorf("skriveri: incomplete full-text index for %s.search_words; restore the pre-migration snapshot before retrying a partial migration", Table)
	}
	return nil
}
