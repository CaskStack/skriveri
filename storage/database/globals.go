package database

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// GlobalsTable is the name of the table that holds the values of global
// sets: one row per set and site that has values, with columns handle (the
// set's handle), site (empty for the default site; with handle, the primary
// key), data (the values as a JSON object, jsonb on PostgreSQL), and
// updated_at.
const GlobalsTable = "skriveri_globals"

// Globals is the database repository of global sets' values. It implements
// [storage.GlobalRepository]; its methods are safe for concurrent use. The
// set definitions and blueprints stay in files, as collections do.
//
// Like [Entries], it runs each query on the database that the context it is
// called with carries, and decodes the data column through the set's
// blueprint.
type Globals struct {
	sets       storage.GlobalSetRepository
	blueprints storage.BlueprintRepository
	// r supplies the connection, the clock, and the field types.
	r *Entries
}

var _ storage.GlobalRepository = (*Globals)(nil)

// NewGlobals returns a database repository of global sets' values. It
// checks that a set is defined in sets before saving its values, and reads
// its blueprint from blueprints to normalise them. Both are normally a
// flat-file store's repositories. It takes the options [NewEntries] takes.
func NewGlobals(sets storage.GlobalSetRepository, blueprints storage.BlueprintRepository, opts ...Option) *Globals {
	return &Globals{sets: sets, blueprints: blueprints, r: NewEntries(nil, blueprints, opts...)}
}

// globalRow is one row of the globals table.
type globalRow struct {
	Handle    string    `db:"handle"`
	Site      string    `db:"site"`
	Data      string    `db:"data"`
	UpdatedAt time.Time `db:"updated_at"`
}

func globalColumns(d sqlDialect) string {
	return d.q("handle") + ", " + d.q("site") + ", " + d.q("data") + ", " + d.q("updated_at")
}

// set returns a defined global set and its blueprint (nil when the
// blueprint is not defined).
func (g *Globals) set(ctx context.Context, handle string) (*content.GlobalSet, *content.Blueprint, error) {
	set, err := g.sets.Find(ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	bp, err := g.blueprints.Find(ctx, set.BlueprintHandle())
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, nil, err
	}

	return set, bp, nil
}

// values decodes a row.
func (g *Globals) values(rw globalRow, bp *content.Blueprint) (*content.GlobalValues, error) {
	data, err := decodeData(rw.Data)
	if err != nil {
		return nil, fmt.Errorf("skriveri: the values of global set %q are not a JSON object: %w", rw.Handle, err)
	}
	normalise(data, rw.Data, bp, g.r.types)

	return &content.GlobalValues{Handle: rw.Handle, Site: rw.Site, Data: data, UpdatedAt: rw.UpdatedAt.UTC()}, nil
}

// Find returns a global set's values in the default site: empty values
// when the set has none stored, or a *storage.NotFoundError when it is not
// defined.
func (g *Globals) Find(ctx context.Context, handle string) (*content.GlobalValues, error) {
	return g.FindInSite(ctx, handle, "")
}

// FindInSite returns a global set's values in a site, as Find does.
func (g *Globals) FindInSite(ctx context.Context, handle, site string) (*content.GlobalValues, error) {
	ctx, d, err := g.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	_, bp, err := g.set(ctx, handle)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[globalRow](reading(ctx), "select "+globalColumns(d)+" from "+d.q(GlobalsTable)+" where "+d.q("handle")+" = ? and "+d.q("site")+" = ?", handle, site)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read the values of global set %q: %w", handle, err)
	}
	if len(rows) == 0 {
		return &content.GlobalValues{Handle: handle, Site: site, Data: map[string]any{}}, nil
	}

	return g.values(rows[0], bp)
}

// All returns the stored values of every defined global set that has any,
// sorted by handle.
func (g *Globals) All(ctx context.Context) ([]*content.GlobalValues, error) {
	ctx, d, err := g.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[globalRow](reading(ctx), "select "+globalColumns(d)+" from "+d.q(GlobalsTable))
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read the values of the global sets: %w", err)
	}
	out := make([]*content.GlobalValues, 0, len(rows))
	for _, rw := range rows {
		_, bp, err := g.set(ctx, rw.Handle)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		v, err := g.values(rw, bp)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b *content.GlobalValues) int {
		return cmp.Or(cmp.Compare(a.Handle, b.Handle), cmp.Compare(a.Site, b.Site))
	})

	return out, nil
}

// Save stores a global set's values, as [storage.GlobalRepository.Save]
// describes. When ctx is in a transaction, Save runs in a savepoint of it.
func (g *Globals) Save(ctx context.Context, values *content.GlobalValues) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if values == nil {
		return errors.New("skriveri: cannot save nil global values")
	}
	v := values.Clone()
	if v.Data == nil {
		v.Data = map[string]any{}
	}
	if err := v.Check(); err != nil {
		return err
	}
	ctx, d, err := g.r.conn(ctx)
	if err != nil {
		return err
	}
	_, bp, err := g.set(ctx, v.Handle)
	if err != nil {
		return err
	}
	data, err := encodeData(v.Data)
	if err != nil {
		return fmt.Errorf("skriveri: the values of global set %q cannot be stored as JSON: %w", v.Handle, err)
	}
	now := g.r.clock(ctx)
	var updated time.Time
	write := func(ctx context.Context) error {
		var err error
		updated, err = g.write(ctx, d, v.Handle, v.Site, data, now, bp)
		return err
	}
	expected, guarded := storage.ExpectedVersion(ctx)
	for attempt := 0; ; attempt++ {
		if guarded || db.InTransaction(ctx) {
			err = db.Transaction(ctx, write)
		} else {
			err = write(ctx)
		}
		if guarded && db.IsUniqueViolation(err) {
			// A concurrent first save won. Never retry it as an update.
			current, _ := g.FindInSite(ctx, v.Handle, v.Site)
			return &storage.VersionConflictError{Expected: expected, Actual: storage.GlobalVersion(current)}
		}
		// Two first saves of a set at once: one inserts, and the other,
		// refused by the primary key, updates.
		if err == nil || !db.IsUniqueViolation(err) || attempt > 0 {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("skriveri: cannot save the values of global set %q: %w", v.Handle, err)
	}
	values.UpdatedAt = updated

	return nil
}

// write inserts or updates a set's row and returns its updated_at. It
// writes nothing when the stored values are the same, and stores no row
// for empty values when there is none.
func (g *Globals) write(ctx context.Context, d sqlDialect, handle, site, data string, now time.Time, bp *content.Blueprint) (time.Time, error) {
	table := d.q(GlobalsTable)
	expected, guarded := storage.ExpectedVersion(ctx)
	empty := &content.GlobalValues{Handle: handle, Site: site}
	// For the first nonempty save, use the primary key as the compare
	// and insert. Locking a missing row can deadlock two InnoDB writers.
	if guarded && data != "{}" && expected == storage.GlobalVersion(empty) {
		return g.insert(ctx, d, handle, site, data, now)
	}
	existing, err := db.Select[globalRow](d.lockingRead(ctx), "select "+globalColumns(d)+" from "+table+" where "+d.q("handle")+" = ? and "+d.q("site")+" = ?"+d.versionLock(ctx), handle, site)
	if err != nil {
		return time.Time{}, err
	}
	if guarded {
		current := empty
		if len(existing) > 0 {
			current, err = g.values(existing[0], bp)
			if err != nil {
				return time.Time{}, err
			}
		}
		if err := storage.CheckVersion(ctx, storage.GlobalVersion(current)); err != nil {
			return time.Time{}, err
		}
	}
	if len(existing) == 0 {
		if data == "{}" {
			return time.Time{}, nil
		}
		return g.insert(ctx, d, handle, site, data, now)
	}
	old := existing[0]
	if sameStored(old.Data, data) {
		return old.UpdatedAt.UTC(), nil
	}
	_, err = db.Exec(ctx, "update "+table+" set "+d.q("data")+" = ?, "+d.q("updated_at")+" = ? where "+d.q("handle")+" = ? and "+d.q("site")+" = ?", data, now, handle, site)

	return now, g.r.changed(ctx, err)
}

func (g *Globals) insert(ctx context.Context, d sqlDialect, handle, site, data string, now time.Time) (time.Time, error) {
	_, err := db.Exec(ctx, "insert into "+d.q(GlobalsTable)+" ("+globalColumns(d)+") values (?, ?, ?, ?)", handle, site, data, now)
	return now, g.r.changed(ctx, err)
}
