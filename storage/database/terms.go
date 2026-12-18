package database

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// TermTable is the name of the table that holds the stored data of terms:
//
//	taxonomy    taxonomy handle    } primary key
//	slug        the term's slug    }
//	title       the term's title; "" when it has none
//	data        the values of the taxonomy blueprint's fields, as a JSON
//	            object (jsonb on PostgreSQL)
//	created_at, updated_at
const TermTable = "skriveri_terms"

// Terms is the database term repository. It implements
// [storage.TermRepository]; its methods are safe for concurrent use. Like
// [Entries], it runs each query on the database the context carries.
type Terms struct {
	taxonomies storage.TaxonomyRepository
	blueprints storage.BlueprintRepository
	// r supplies the options shared with Entries: field types,
	// connection, and clock.
	r *Entries
}

var _ storage.TermRepository = (*Terms)(nil)

// SupportsVersionedWrites reports support for atomic term version checks.
func (*Terms) SupportsVersionedWrites() bool { return true }

// NewTerms returns a database term repository. It checks that a term's
// taxonomy exists in taxonomies before saving it, and reads the
// taxonomy's blueprint from blueprints to normalise field values. Both are
// normally a flat-file store's repositories. It takes the same options as
// [NewEntries].
func NewTerms(taxonomies storage.TaxonomyRepository, blueprints storage.BlueprintRepository, opts ...Option) *Terms {
	return &Terms{taxonomies: taxonomies, blueprints: blueprints, r: NewEntries(nil, blueprints, opts...)}
}

// termRow is one row of the terms table.
type termRow struct {
	Taxonomy  string    `db:"taxonomy"`
	Slug      string    `db:"slug"`
	Title     string    `db:"title"`
	Data      string    `db:"data"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

func (d sqlDialect) termColumns() string {
	names := []string{"taxonomy", "slug", "title", "data", "created_at", "updated_at"}
	for i, n := range names {
		names[i] = d.q(n)
	}
	return strings.Join(names, ", ")
}

// blueprint returns a taxonomy's blueprint, or nil when it has none.
func (t *Terms) blueprint(ctx context.Context, tax *content.Taxonomy) (*content.Blueprint, error) {
	if tax.Blueprint == "" {
		return nil, nil
	}
	bp, err := t.blueprints.Find(ctx, tax.Blueprint)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	return bp, err
}

func (t *Terms) term(rw termRow, bp *content.Blueprint) (*content.Term, error) {
	data, err := decodeData(rw.Data)
	if err != nil {
		return nil, fmt.Errorf("skriveri: term %q of taxonomy %q has data that is not a JSON object: %w", rw.Slug, rw.Taxonomy, err)
	}
	normalise(data, rw.Data, bp, t.r.types)
	return &content.Term{
		Taxonomy:  rw.Taxonomy,
		Slug:      rw.Slug,
		Title:     rw.Title,
		Data:      data,
		CreatedAt: rw.CreatedAt.UTC(),
		UpdatedAt: rw.UpdatedAt.UTC(),
	}, nil
}

// Find returns the stored term with a slug in a taxonomy, or a
// *storage.NotFoundError.
func (t *Terms) Find(ctx context.Context, taxonomy, slug string) (*content.Term, error) {
	ctx, d, err := t.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[termRow](reading(ctx), "select "+d.termColumns()+" from "+d.q(TermTable)+" where "+d.q("taxonomy")+" = ? and "+d.q("slug")+" = ?", taxonomy, slug)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read term %q of taxonomy %q: %w", slug, taxonomy, err)
	}
	if len(rows) == 0 {
		return nil, &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
	}
	return t.decode(ctx, rows[0])
}

func (t *Terms) decode(ctx context.Context, row termRow) (*content.Term, error) {
	var bp *content.Blueprint
	if tax, err := t.taxonomies.Find(ctx, row.Taxonomy); err == nil {
		if bp, err = t.blueprint(ctx, tax); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return nil, err
	}
	return t.term(row, bp)
}

// All returns a taxonomy's stored terms, sorted by slug, or a
// *storage.NotFoundError when the taxonomy does not exist.
func (t *Terms) All(ctx context.Context, taxonomy string) ([]*content.Term, error) {
	ctx, d, err := t.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	tax, err := t.taxonomies.Find(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	bp, err := t.blueprint(ctx, tax)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[termRow](reading(ctx), "select "+d.termColumns()+" from "+d.q(TermTable)+" where "+d.q("taxonomy")+" = ?", taxonomy)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read the terms of taxonomy %q: %w", taxonomy, err)
	}
	out := make([]*content.Term, 0, len(rows))
	for _, rw := range rows {
		term, err := t.term(rw, bp)
		if err != nil {
			return nil, err
		}
		out = append(out, term)
	}
	slices.SortFunc(out, func(a, b *content.Term) int { return cmp.Compare(a.Slug, b.Slug) })
	return out, nil
}

// Save creates or updates a term's stored data, as
// [storage.TermRepository.Save] describes. When ctx is in a transaction,
// Save runs in a savepoint of it.
func (t *Terms) Save(ctx context.Context, term *content.Term) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if term == nil {
		return errors.New("skriveri: cannot save a nil term")
	}
	tm := term.Clone()
	if err := tm.Check(); err != nil {
		return err
	}
	ctx, d, err := t.r.conn(ctx)
	if err != nil {
		return err
	}
	if _, err := t.taxonomies.Find(ctx, tm.Taxonomy); err != nil {
		return err
	}
	data, err := encodeData(tm.Data)
	if err != nil {
		return fmt.Errorf("skriveri: the data of term %q in taxonomy %q cannot be stored as JSON: %w", tm.Slug, tm.Taxonomy, err)
	}
	now := t.r.clock(ctx)
	write := func(ctx context.Context) error { return t.write(ctx, d, tm, data, now) }
	expected, guarded := storage.ExpectedVersion(ctx)
	if guarded || db.InTransaction(ctx) {
		err = db.Transaction(ctx, write)
	} else {
		err = write(ctx)
	}
	if err != nil {
		if db.IsUniqueViolation(err) {
			if guarded {
				current, _ := t.Find(ctx, tm.Taxonomy, tm.Slug)
				return &storage.VersionConflictError{Expected: expected, Actual: storage.TermVersion(current)}
			}
			return fmt.Errorf("skriveri: cannot save term %q in taxonomy %q: it was created by another save at the same time; try again: %w", tm.Slug, tm.Taxonomy, err)
		}
		return fmt.Errorf("skriveri: cannot save term %q in taxonomy %q: %w", tm.Slug, tm.Taxonomy, err)
	}
	term.CreatedAt, term.UpdatedAt = tm.CreatedAt, tm.UpdatedAt
	return nil
}

// readForWrite locks protected snapshots until the save or delete commits.
func (t *Terms) readForWrite(ctx context.Context, d sqlDialect, taxonomy, slug string) ([]termRow, error) {
	rows, err := db.Select[termRow](d.lockingRead(ctx), "select "+d.termColumns()+" from "+d.q(TermTable)+" where "+d.q("taxonomy")+" = ? and "+d.q("slug")+" = ?"+d.versionLock(ctx), taxonomy, slug)
	if err != nil {
		return nil, err
	}
	if _, guarded := storage.ExpectedVersion(ctx); guarded {
		var current *content.Term
		if len(rows) > 0 {
			current, err = t.decode(ctx, rows[0])
			if err != nil {
				return nil, err
			}
		}
		if err := storage.CheckVersion(ctx, storage.TermVersion(current)); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// write inserts or updates tm, setting its timestamps. It writes nothing
// when the stored term is the same.
func (t *Terms) write(ctx context.Context, d sqlDialect, tm *content.Term, data string, now time.Time) error {
	table := d.q(TermTable)
	where := d.q("taxonomy") + " = ? and " + d.q("slug") + " = ?"
	// For a create-only precondition the primary key arbitrates competing
	// inserts. Locking a missing row can deadlock two InnoDB writers.
	if expected, guarded := storage.ExpectedVersion(ctx); guarded && expected == storage.TermVersion(nil) {
		return t.insert(ctx, d, tm, data, now)
	}
	existing, err := t.readForWrite(ctx, d, tm.Taxonomy, tm.Slug)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		old := existing[0]
		tm.CreatedAt = old.CreatedAt.UTC()
		if old.Title == tm.Title && sameData(old.Data, data) {
			tm.UpdatedAt = old.UpdatedAt.UTC()
			return nil
		}
		tm.UpdatedAt = now
		res, err := db.Exec(ctx, "update "+table+" set "+d.q("title")+" = ?, "+d.q("data")+" = ?, "+d.q("updated_at")+" = ? where "+where,
			tm.Title, data, tm.UpdatedAt, tm.Taxonomy, tm.Slug)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return t.r.changed(ctx, err)
		}
		// Deleted since it was read: create it again.
	}
	return t.insert(ctx, d, tm, data, now)
}

func (t *Terms) insert(ctx context.Context, d sqlDialect, tm *content.Term, data string, now time.Time) error {
	if tm.CreatedAt.IsZero() {
		tm.CreatedAt = now
	} else {
		tm.CreatedAt = tm.CreatedAt.UTC().Truncate(time.Second)
	}
	tm.UpdatedAt = now
	_, err := db.Exec(ctx, "insert into "+d.q(TermTable)+" ("+d.termColumns()+") values (?, ?, ?, ?, ?, ?)",
		tm.Taxonomy, tm.Slug, tm.Title, data, tm.CreatedAt, tm.UpdatedAt)
	return t.r.changed(ctx, err)
}

// sameData reports whether stored JSON holds the data that encodes as
// data (see sameStored).
func sameData(stored, data string) bool {
	return sameStored(stored, data)
}

// Delete removes a term's stored data, or returns a
// *storage.NotFoundError.
func (t *Terms) Delete(ctx context.Context, taxonomy, slug string) error {
	ctx, d, err := t.r.conn(ctx)
	if err != nil {
		return err
	}
	if _, guarded := storage.ExpectedVersion(ctx); guarded {
		return db.Transaction(ctx, func(tx context.Context) error {
			rows, err := t.readForWrite(tx, d, taxonomy, slug)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
			}
			return t.deleteTerm(tx, d, taxonomy, slug)
		})
	}
	return t.deleteTerm(ctx, d, taxonomy, slug)
}

func (t *Terms) deleteTerm(ctx context.Context, d sqlDialect, taxonomy, slug string) error {
	res, err := db.Exec(ctx, "delete from "+d.q(TermTable)+" where "+d.q("taxonomy")+" = ? and "+d.q("slug")+" = ?", taxonomy, slug)
	if err != nil {
		return fmt.Errorf("skriveri: cannot delete term %q of taxonomy %q: %w", slug, taxonomy, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("skriveri: cannot delete term %q of taxonomy %q: %w", slug, taxonomy, err)
	}
	if n == 0 {
		return &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
	}
	return t.r.changed(ctx, nil)
}
