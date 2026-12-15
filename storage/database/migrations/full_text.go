package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// NULL means this row has no usable word document yet. Only the running
// application has the blueprints to build documents for existing entries.
func addEntryFullText(ctx context.Context) error {
	if err := schema.Alter(ctx, "skriveri_entries", func(t *schema.Blueprint) {
		t.MediumText("search_words").Nullable()
		t.Index("collection", "site", "status", "date", "id")
	}); err != nil {
		return err
	}
	switch db.From(ctx).Dialect() {
	case db.Postgres:
		_, err := db.Exec(ctx, "create index skriveri_entries_words on skriveri_entries using gin (to_tsvector('simple', search_words))")
		return err
	case db.MySQL, db.MariaDB:
		return schema.Alter(ctx, "skriveri_entries", func(t *schema.Blueprint) {
			t.FullText("search_words")
		})
	}

	// Use each entry's immutable ULID for lookups. SQLite can change
	// implicit rowids on VACUUM, so the FTS table owns its own rowids.
	for _, statement := range []string{
		"create virtual table skriveri_entries_fts using fts5(entry_id, search_words, tokenize='ascii')",
		`create trigger skriveri_words_insert after insert on skriveri_entries
		when new.search_words is not null begin
			insert into skriveri_entries_fts(entry_id, search_words) values(new.id, new.search_words);
		end`,
		`create trigger skriveri_words_update after update of search_words on skriveri_entries
		when old.search_words is not new.search_words begin
			delete from skriveri_entries_fts where entry_id match old.id;
			insert into skriveri_entries_fts(entry_id, search_words)
				select new.id, new.search_words where new.search_words is not null;
		end`,
		`create trigger skriveri_words_delete after delete on skriveri_entries
		when old.search_words is not null begin
			delete from skriveri_entries_fts where entry_id match old.id;
		end`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
