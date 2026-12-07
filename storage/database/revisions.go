package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// RevisionsTable is the name of the table that holds revisions: one row
// per revision, with columns id (ULID, primary key), subject ("entry" or
// "global"), handle (the entry's collection or the global set's handle),
// entry (the entry's ID, empty for a global set), site (a global set's
// site, empty for the default site and for entries), action, actor_id,
// actor_name, message, snapshot (JSON: slug, status, date,
// entry_created_at, and data; jsonb on PostgreSQL), and created_at. One
// index, on subject, handle, entry, and id, serves listing a subject's
// revisions newest first.
const RevisionsTable = "skriveri_revisions"

// Revisions is the database revision repository. It implements
// [storage.RevisionRepository] and [storage.RevisionChecker]; its methods
// are safe for concurrent use. Like [Entries], it runs each query on the
// database that the context it is called with carries.
type Revisions struct {
	// r supplies the connection and the clock.
	r *Entries

	// mu guards the check's progress.
	mu sync.Mutex
	// checkedTo is the highest ID CheckRevisions has read.
	checkedTo string
	// bad holds the problems CheckRevisions found, by revision ID.
	bad map[string]storage.RevisionProblem
}

var (
	_ storage.RevisionRepository = (*Revisions)(nil)
	_ storage.RevisionChecker    = (*Revisions)(nil)
)

// NewRevisions returns a database revision repository. It takes the
// options [NewEntries] takes; WithConnection and WithClock apply.
func NewRevisions(opts ...Option) *Revisions {
	return &Revisions{r: NewEntries(nil, nil, opts...), bad: map[string]storage.RevisionProblem{}}
}

// revisionRow is one row of the revisions table.
type revisionRow struct {
	ID        string    `db:"id"`
	Subject   string    `db:"subject"`
	Handle    string    `db:"handle"`
	Entry     string    `db:"entry"`
	Site      string    `db:"site"`
	Action    string    `db:"action"`
	ActorID   string    `db:"actor_id"`
	ActorName string    `db:"actor_name"`
	Message   string    `db:"message"`
	Snapshot  string    `db:"snapshot"`
	CreatedAt time.Time `db:"created_at"`
}

func revisionColumns(d sqlDialect, alias string) string {
	names := []string{"id", "subject", "handle", "entry", "site", "action", "actor_id", "actor_name", "message", "snapshot", "created_at"}
	for i, n := range names {
		names[i] = alias + d.q(n)
	}

	return strings.Join(names, ", ")
}

// subjectWhere selects a subject's rows.
func subjectWhere(d sqlDialect) string {
	return d.q("subject") + " = ? and " + d.q("handle") + " = ? and " + d.q("entry") + " = ? and " + d.q("site") + " = ?"
}

func subjectArgs(s content.RevisionSubject) []any {
	return []any{s.Kind, s.Handle, s.Entry, s.Site}
}

// encodeSnapshot writes a revision's snapshot as the JSON of the snapshot
// column.
func encodeSnapshot(rev *content.Revision) (string, error) {
	snap := map[string]any{"data": content.PlainData(rev.Data)}
	if snap["data"] == nil {
		snap["data"] = map[string]any{}
	}
	if rev.Subject.Kind == content.SubjectEntry {
		if rev.Site != "" {
			snap["site"] = rev.Site
		}
		if rev.Origin != "" {
			snap["origin"] = rev.Origin
		}
		snap["slug"] = rev.Slug
		snap["status"] = string(rev.Status)
		if !rev.Date.IsZero() {
			snap["date"] = rev.Date.UTC().Format(time.RFC3339)
		}
		if !rev.EntryCreatedAt.IsZero() {
			snap["entry_created_at"] = rev.EntryCreatedAt.UTC().Format(time.RFC3339)
		}
	}

	return encodeData(snap)
}

// revision decodes a row.
func (rw revisionRow) revision() (*content.Revision, error) {
	snap, err := decodeData(rw.Snapshot)
	if err != nil {
		return nil, fmt.Errorf("skriveri: revision %s in table %s has a snapshot that is not a JSON object: %w", rw.ID, RevisionsTable, err)
	}
	rev := &content.Revision{
		ID:        rw.ID,
		Subject:   content.RevisionSubject{Kind: rw.Subject, Handle: rw.Handle, Entry: rw.Entry, Site: rw.Site},
		Action:    content.RevisionAction(rw.Action),
		CreatedAt: rw.CreatedAt.UTC(),
		ActorID:   rw.ActorID,
		ActorName: rw.ActorName,
		Message:   rw.Message,
		Data:      map[string]any{},
	}
	bad := func(format string, args ...any) error {
		return fmt.Errorf("skriveri: revision %s in table %s cannot be read: %s", rw.ID, RevisionsTable, fmt.Sprintf(format, args...))
	}
	if raw, ok := snap["data"]; ok && raw != nil {
		data, ok := raw.(map[string]any)
		if !ok {
			return nil, bad("its data is not a JSON object")
		}
		for k, v := range data {
			rev.Data[k] = content.PlainValue(v)
		}
	}
	str := func(key string) (string, error) {
		v, ok := snap[key]
		if !ok || v == nil {
			return "", nil
		}
		s, ok := v.(string)
		if !ok {
			return "", bad("its %s is not a string", key)
		}
		return s, nil
	}
	when := func(key string) (time.Time, error) {
		s, err := str(key)
		if err != nil || s == "" {
			return time.Time{}, err
		}
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return time.Time{}, bad("its %s %q is not an RFC 3339 time", key, s)
		}
		return t.UTC(), nil
	}
	if rev.Slug, err = str("slug"); err != nil {
		return nil, err
	}
	if rev.Site, err = str("site"); err != nil {
		return nil, err
	}
	if rev.Origin, err = str("origin"); err != nil {
		return nil, err
	}
	status, err := str("status")
	if err != nil {
		return nil, err
	}
	rev.Status = content.Status(status)
	if rev.Date, err = when("date"); err != nil {
		return nil, err
	}
	if rev.EntryCreatedAt, err = when("entry_created_at"); err != nil {
		return nil, err
	}
	if err := rev.Check(); err != nil {
		return nil, bad("%s", strings.TrimPrefix(err.Error(), "skriveri: "))
	}

	return rev, nil
}

// Add stores a revision, as [storage.RevisionRepository.Add] describes.
func (r *Revisions) Add(ctx context.Context, rev *content.Revision) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if rev == nil {
		return errors.New("skriveri: cannot add a nil revision")
	}
	if err := rev.Check(); err != nil {
		return err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return err
	}
	c := rev.Clone()
	if c.ID == "" {
		c.ID = content.NewID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = r.r.clock(ctx)
	}
	c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
	snapshot, err := encodeSnapshot(c)
	if err != nil {
		return fmt.Errorf("skriveri: the snapshot of revision %s of %s cannot be stored as JSON: %w", c.ID, c.Subject, err)
	}
	table := d.q(RevisionsTable)
	existing, err := db.Select[string](reading(ctx), "select "+d.q("id")+" from "+table+" where "+d.q("id")+" = ?", c.ID)
	if err != nil {
		return fmt.Errorf("skriveri: cannot save revision %s of %s: %w", c.ID, c.Subject, err)
	}
	if len(existing) == 0 {
		insert := func(ctx context.Context) error {
			_, err := db.Exec(ctx, "insert into "+table+" ("+revisionColumns(d, "")+") values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				c.ID, c.Subject.Kind, c.Subject.Handle, c.Subject.Entry, c.Subject.Site, string(c.Action), c.ActorID, c.ActorName, c.Message, snapshot, c.CreatedAt)
			return err
		}
		if db.InTransaction(ctx) {
			err = db.Transaction(ctx, insert)
		} else {
			err = insert(ctx)
		}
		// The same revision added at the same moment: it is stored.
		if err != nil && !db.IsUniqueViolation(err) {
			return fmt.Errorf("skriveri: cannot save revision %s of %s: %w", c.ID, c.Subject, err)
		}
	}
	rev.ID, rev.CreatedAt = c.ID, c.CreatedAt

	return nil
}

// selectRevisions runs a query for rows and decodes them.
func (r *Revisions) selectRevisions(ctx context.Context, what, query string, args ...any) ([]*content.Revision, error) {
	rows, err := db.Select[revisionRow](reading(ctx), query, args...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read %s: %w", what, err)
	}
	out := make([]*content.Revision, 0, len(rows))
	for _, rw := range rows {
		rev, err := rw.revision()
		if err != nil {
			return nil, err
		}
		out = append(out, rev)
	}

	return out, nil
}

// Find returns the revision with the given ID.
func (r *Revisions) Find(ctx context.Context, id string) (*content.Revision, error) {
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	if !content.ValidID(id) {
		return nil, &storage.NotFoundError{Kind: content.KindRevision, Key: id}
	}
	list, err := r.selectRevisions(ctx, "revision "+id, "select "+revisionColumns(d, "")+" from "+d.q(RevisionsTable)+" where "+d.q("id")+" = ?", id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, &storage.NotFoundError{Kind: content.KindRevision, Key: id}
	}

	return list[0], nil
}

// List returns a subject's revisions, newest first.
func (r *Revisions) List(ctx context.Context, s content.RevisionSubject, page storage.RevisionPage) ([]*content.Revision, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	limit, limitArgs := d.limit(max(page.Limit, 0), max(page.Offset, 0))
	args := append(subjectArgs(s), limitArgs...)

	return r.selectRevisions(ctx, "the revisions of "+s.String(),
		"select "+revisionColumns(d, "")+" from "+d.q(RevisionsTable)+" where "+subjectWhere(d)+" order by "+d.q("id")+" desc"+limit, args...)
}

// Count returns how many revisions a subject has.
func (r *Revisions) Count(ctx context.Context, s content.RevisionSubject) (int, error) {
	if err := s.Check(); err != nil {
		return 0, err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return 0, err
	}
	n, err := db.Select[int](reading(ctx), "select count(*) from "+d.q(RevisionsTable)+" where "+subjectWhere(d), subjectArgs(s)...)
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot count the revisions of %s: %w", s, err)
	}

	return n[0], nil
}

// Prune deletes a subject's revisions but the newest keep.
func (r *Revisions) Prune(ctx context.Context, s content.RevisionSubject, keep int) (int, error) {
	if err := s.Check(); err != nil {
		return 0, err
	}
	if keep <= 0 {
		return 0, nil
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return 0, err
	}
	table := d.q(RevisionsTable)
	limit, limitArgs := d.limit(1, keep-1)
	// The oldest revision to keep: everything older goes. Revisions added
	// meanwhile are newer, so they stay.
	oldest, err := db.Select[string](reading(ctx), "select "+d.q("id")+" from "+table+" where "+subjectWhere(d)+" order by "+d.q("id")+" desc"+limit, append(subjectArgs(s), limitArgs...)...)
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot prune the revisions of %s: %w", s, err)
	}
	if len(oldest) == 0 {
		return 0, nil
	}
	res, err := db.Exec(ctx, "delete from "+table+" where "+subjectWhere(d)+" and "+d.q("id")+" < ?", append(subjectArgs(s), oldest[0])...)
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot prune the revisions of %s: %w", s, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot prune the revisions of %s: %w", s, err)
	}

	return int(n), nil
}

// Deleted returns the deletions that are the newest revision of their
// entry in a collection, newest first.
func (r *Revisions) Deleted(ctx context.Context, collection string) ([]*content.Revision, error) {
	if !content.ValidHandle(collection) {
		return nil, fmt.Errorf("skriveri: collection handle %q is invalid: %s", collection, content.HandleRule)
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	table := d.q(RevisionsTable)
	col := func(alias, name string) string { return alias + "." + d.q(name) }
	query := "select " + revisionColumns(d, "r.") + " from " + table + " r where " +
		col("r", "subject") + " = ? and " + col("r", "handle") + " = ? and " + col("r", "action") + " = ? and " +
		col("r", "id") + " = (select max(" + col("n", "id") + ") from " + table + " n where " +
		col("n", "subject") + " = " + col("r", "subject") + " and " + col("n", "handle") + " = " + col("r", "handle") + " and " +
		col("n", "entry") + " = " + col("r", "entry") + ") order by " + col("r", "id") + " desc"

	return r.selectRevisions(ctx, "the deleted entries of collection "+collection, query, content.SubjectEntry, collection, string(content.RevisionDeleted))
}

// Subjects returns every subject that has revisions.
func (r *Revisions) Subjects(ctx context.Context) ([]content.RevisionSubject, error) {
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	type subjectRow struct {
		Subject string `db:"subject"`
		Handle  string `db:"handle"`
		Entry   string `db:"entry"`
		Site    string `db:"site"`
	}
	cols := d.q("subject") + ", " + d.q("handle") + ", " + d.q("entry") + ", " + d.q("site")
	rows, err := db.Select[subjectRow](reading(ctx), "select distinct "+cols+" from "+d.q(RevisionsTable)+" order by "+cols)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list the subjects of the revisions: %w", err)
	}
	out := make([]content.RevisionSubject, len(rows))
	for i, rw := range rows {
		out[i] = content.RevisionSubject{Kind: rw.Subject, Handle: rw.Handle, Entry: rw.Entry, Site: rw.Site}
	}

	return out, nil
}

// checkPage is how many rows CheckRevisions reads at a time.
const checkPage = 500

// CheckRevisions reports rows that cannot be read. It reads each row once
// per Revisions value: later checks read only the rows added since, by
// ID, and check that the rows found unreadable are still there. A row
// added by another process with an ID lower than any read before, as
// skriveri:import may add, is first checked by a new process, such as
// skriveri:doctor.
func (r *Revisions) CheckRevisions(ctx context.Context) ([]storage.RevisionProblem, error) {
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	table := d.q(RevisionsTable)
	limit, limitArgs := d.limit(checkPage, 0)
	for {
		rows, err := db.Select[revisionRow](reading(ctx), "select "+revisionColumns(d, "")+" from "+table+" where "+d.q("id")+" > ? order by "+d.q("id")+limit, append([]any{r.checkedTo}, limitArgs...)...)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot read the revisions: %w", err)
		}
		for _, rw := range rows {
			if _, err := rw.revision(); err != nil {
				r.bad[rw.ID] = storage.RevisionProblem{Path: "table " + RevisionsTable + ", revision " + rw.ID, Err: err}
			}
			r.checkedTo = rw.ID
		}
		if len(rows) < checkPage {
			break
		}
	}
	var out []storage.RevisionProblem
	for id, p := range r.bad {
		still, err := db.Select[string](reading(ctx), "select "+d.q("id")+" from "+table+" where "+d.q("id")+" = ?", id)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot read the revisions: %w", err)
		}
		if len(still) == 0 {
			delete(r.bad, id)
			continue
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b storage.RevisionProblem) int { return strings.Compare(a.Path, b.Path) })

	return out, nil
}
