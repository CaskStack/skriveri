package database

import (
	"context"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// SupportsVersionedWrites reports support for atomic entry version checks.
func (*Entries) SupportsVersionedWrites() bool { return true }

// SupportsVersionedWrites reports support for atomic global version checks.
func (*Globals) SupportsVersionedWrites() bool { return true }

// Protected writes run in a transaction. Laravel Go's SQLite driver uses
// BEGIN IMMEDIATE. On other databases a locking read must obtain the latest
// committed version and retain the lock until the write commits.
func (d sqlDialect) versionLock(ctx context.Context) string {
	if _, guarded := storage.ExpectedVersion(ctx); guarded && (d.mysql() || d.postgres()) {
		return " for update"
	}
	return ""
}

// lockingRead returns the context to run a read with versionLock with: ctx
// itself when the read takes a row lock, so that a save waiting for a lock
// another transaction holds gives up when ctx ends; otherwise reading(ctx).
// A wait for a lock has no bound of its own short of the server's lock
// timeout, so it must stay cancelable. The lost wakeup reading works
// around is fixed in Go 1.27.1, the floor go.mod's go directive sets for
// every module that builds Skriveri; keep that directive at 1.27.1 or later
// while this read is cancelable.
func (d sqlDialect) lockingRead(ctx context.Context) context.Context {
	if d.versionLock(ctx) != "" {
		return ctx
	}
	return reading(ctx)
}

// readForWrite also rejects a protected update if a concurrent delete
// removed the row. Such an update must never recreate the entry.
func (r *Entries) readForWrite(ctx context.Context, d sqlDialect, id string) ([]row, error) {
	rows, err := db.Select[row](d.lockingRead(ctx), "select "+d.columns()+" from "+d.q(Table)+" where "+d.q("id")+" = ?"+d.versionLock(ctx), id)
	if err != nil {
		return nil, err
	}
	if _, guarded := storage.ExpectedVersion(ctx); guarded {
		var current *content.Entry
		if len(rows) > 0 {
			current, err = r.decoder().entry(ctx, rows[0])
			if err != nil {
				return nil, err
			}
		}
		if err := storage.CheckVersion(ctx, storage.EntryVersion(current)); err != nil {
			return nil, err
		}
	}
	return rows, nil
}
