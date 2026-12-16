package database

import (
	"context"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/copyscan"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/internal/workingcopy"
)

const copyTable = "skriveri_working_copies"
const copyTime = "2006-01-02T15:04:05.000000000Z"

var _ storage.WorkingCopyRepository = (*Entries)(nil)

// SaveWorkingCopy inserts or conditionally replaces a private snapshot.
func (r *Entries) SaveWorkingCopy(ctx context.Context, w *content.WorkingCopy, expected string) error {
	data, err := workingcopy.Encode(w, expected)
	if err != nil {
		return err
	}
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return err
	}
	var at any
	if !w.PublishAt.IsZero() {
		at = w.PublishAt.UTC().Format(copyTime)
	}
	if expected == "" {
		insert := func(ctx context.Context) error {
			_, err := db.Exec(ctx, "insert into "+copyTable+" (entry_id, copy_version, publish_at, snapshot) values (?, ?, ?, ?)", w.Entry.ID, w.Version, at, string(data))
			return err
		}
		if db.InTransaction(ctx) {
			err = db.Transaction(ctx, insert)
		} else {
			err = insert(ctx)
		}
		if db.IsUniqueViolation(err) {
			return storage.ErrWorkingCopyConflict
		}
		return err
	}
	return changeCopy(ctx, d, "update "+copyTable+" set copy_version = ?, publish_at = ?, snapshot = ?", w.Version, at, string(data), w.Entry.ID, expected)
}

// DeleteWorkingCopy removes only the selected snapshot.
func (r *Entries) DeleteWorkingCopy(ctx context.Context, id, expected string) error {
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return err
	}
	if !content.ValidID(id) {
		return storage.ErrWorkingCopyConflict
	}
	return changeCopy(ctx, d, "delete from "+copyTable, id, expected)
}

func changeCopy(ctx context.Context, d sqlDialect, statement string, args ...any) error {
	result, err := db.Exec(ctx, statement+" where entry_id = ? and "+d.bin("copy_version")+" = "+d.binParam(), args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return storage.ErrWorkingCopyConflict
	}
	return err
}

// FindWorkingCopy reads a single private snapshot.
func (r *Entries) FindWorkingCopy(ctx context.Context, id string) (*content.WorkingCopy, error) {
	if content.ValidID(id) {
		rows, err := r.readCopies(ctx, "entry_id = ?", id)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			return workingcopy.Decode(rows[0].ID, []byte(rows[0].Snapshot))
		}
	}
	return nil, &storage.NotFoundError{Kind: "working copy", Key: id}
}

// DueWorkingCopies lists scheduled snapshots whose time has arrived.
func (r *Entries) DueWorkingCopies(ctx context.Context, now time.Time) ([]*content.WorkingCopy, error) {
	rows, err := r.readCopies(ctx, "publish_at <= ? order by publish_at, entry_id", now.UTC().Format(copyTime))
	if err != nil {
		return nil, err
	}
	out := make([]*content.WorkingCopy, 0, len(rows))
	var unreadable copyscan.Unreadable
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w, err := workingcopy.Decode(row.ID, []byte(row.Snapshot))
		if err != nil {
			unreadable = append(unreadable, row.ID)
			continue
		}
		out = append(out, w)
	}
	return out, unreadable.Err()
}

type copyRow struct {
	ID       string `db:"entry_id"`
	Snapshot string `db:"snapshot"`
}

func (r *Entries) readCopies(ctx context.Context, where string, arg any) ([]copyRow, error) {
	ctx, _, err := r.conn(ctx)
	if err != nil {
		return nil, err
	}
	return db.Select[copyRow](reading(ctx), "select entry_id, snapshot from "+copyTable+" where "+where, arg)
}

// CommitWorkingCopy consumes a snapshot and publishes it in one transaction.
// A failed callback rolls back the conditional delete as well as its writes.
func (r *Entries) CommitWorkingCopy(ctx context.Context, id, expected string, publish func(context.Context) error) error {
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(tx context.Context) error {
		if err := r.DeleteWorkingCopy(tx, id, expected); err != nil {
			return err
		}
		// Take the live row lock before the callback checks its fingerprint.
		// SQLite already has the writer lock from the conditional deletion.
		if d.mysql() || d.postgres() {
			if _, err := db.Select[string](reading(tx), "select id from "+d.q(Table)+" where id = ? for update", id); err != nil {
				return err
			}
		}
		return publish(tx)
	})
}
