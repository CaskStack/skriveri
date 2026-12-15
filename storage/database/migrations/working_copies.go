package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func createSkriveriWorkingCopiesTable(ctx context.Context) error {
	dialect := db.From(ctx).Dialect()
	return schema.Create(ctx, "skriveri_working_copies", func(t *schema.Blueprint) {
		if dialect == db.MySQL || dialect == db.MariaDB {
			t.Charset("utf8mb4")
		}
		t.ULID("entry_id").Primary()
		t.String("copy_version").Length(128)
		// Fixed-width UTC text keeps nanosecond precision and avoids the
		// 2038 limit on MySQL timestamps.
		t.String("publish_at").Length(30).Nullable()
		t.JSONB("snapshot")
		t.Index("publish_at", "entry_id")
	})
}
