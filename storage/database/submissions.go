package database

import (
	"context"
	"encoding/json"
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

// SubmissionsTable is the name of the table that holds form submissions:
// one row per submission, with columns id (ULID, primary key), form (the
// form's handle), site (empty for the default site), status (submitted or
// spam), fake, data (the values as a JSON object, jsonb on PostgreSQL),
// created_at, finalized_at (null until the submission's connections were
// dispatched), and dispatched (null, or a JSON list of the IDs of the
// connections dispatched before it was finalized). One index, on form, site, status, and id, serves
// listing a form's submissions newest first.
const SubmissionsTable = "skriveri_submissions"

const formLocksTable = "skriveri_form_locks"

// Submissions is the database submission repository. It implements
// [storage.SubmissionRepository] and [storage.SubmissionChecker]; its
// methods are safe for concurrent use. Like [Entries], it runs each query
// on the database that the context it is called with carries.
//
// Every query a [storage.SubmissionQuery] describes runs in SQL, and only
// the page requested is read. Times are stored in UTC, truncated to the
// second.
type Submissions struct {
	// r supplies the connection and the clock.
	r *Entries

	// mu guards the check's progress.
	mu sync.Mutex
	// checkedTo is the highest ID CheckSubmissions has read.
	checkedTo string
	// bad holds the problems CheckSubmissions found, by submission ID.
	bad map[string]storage.SubmissionProblem
}

var (
	_ storage.SubmissionRepository = (*Submissions)(nil)
	_ storage.SubmissionChecker    = (*Submissions)(nil)
)

// NewSubmissions returns a database submission repository. It takes the
// options [NewEntries] takes; WithConnection and WithClock apply.
func NewSubmissions(opts ...Option) *Submissions {
	return &Submissions{r: NewEntries(nil, nil, opts...), bad: map[string]storage.SubmissionProblem{}}
}

// submissionRow is one row of the submissions table.
type submissionRow struct {
	ID          string     `db:"id"`
	Form        string     `db:"form"`
	Site        string     `db:"site"`
	Status      string     `db:"status"`
	Fake        bool       `db:"fake"`
	Data        string     `db:"data"`
	CreatedAt   time.Time  `db:"created_at"`
	FinalizedAt *time.Time `db:"finalized_at"`
	Dispatched  *string    `db:"dispatched"`
}

func submissionColumns(d sqlDialect) string {
	names := []string{"id", "form", "site", "status", "fake", "data", "created_at", "finalized_at", "dispatched"}
	for i, n := range names {
		names[i] = d.q(n)
	}

	return strings.Join(names, ", ")
}

// submission decodes a row.
func (rw submissionRow) submission() (*content.Submission, error) {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("skriveri: submission %s in table %s cannot be read: %s", rw.ID, SubmissionsTable, fmt.Sprintf(format, args...))
	}
	data, err := decodeData(rw.Data)
	if err != nil {
		return nil, bad("its data is not a JSON object: %v", err)
	}
	sub := &content.Submission{
		ID:        rw.ID,
		Form:      rw.Form,
		Site:      rw.Site,
		Status:    rw.Status,
		Fake:      rw.Fake,
		CreatedAt: rw.CreatedAt.UTC(),
		Data:      make(map[string]any, len(data)),
	}
	if rw.FinalizedAt != nil {
		t := rw.FinalizedAt.UTC()
		sub.FinalizedAt = &t
	}
	if rw.Dispatched != nil && *rw.Dispatched != "" {
		if err := json.Unmarshal([]byte(*rw.Dispatched), &sub.Dispatched); err != nil {
			return nil, bad("its dispatched connections are not a JSON list of IDs: %v", err)
		}
	}
	for k, v := range data {
		sub.Data[k] = content.PlainValue(v)
	}
	if !content.ValidID(sub.ID) {
		return nil, bad("its id is not a ULID")
	}
	if err := sub.Check(); err != nil {
		return nil, bad("%s", strings.TrimPrefix(err.Error(), "skriveri: "))
	}

	return sub, nil
}

// Save stores a submission, as [storage.SubmissionRepository.Save]
// describes. When ctx is in a transaction, Save runs in a savepoint of it.
func (r *Submissions) Save(ctx context.Context, s *content.Submission) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil {
		return errors.New("skriveri: cannot save a nil submission")
	}
	if err := s.Check(); err != nil {
		return err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return err
	}
	return r.save(ctx, d, s)
}

// SaveWithinLimit takes a transaction-scoped lock on the form handle
// before counting. Reuse the selected connection throughout, including
// when the repository is configured with a named connection.
func (r *Submissions) SaveWithinLimit(ctx context.Context, s *content.Submission, since time.Time, limit int) (bool, error) {
	if s == nil || limit <= 0 || s.Fake || s.Spam() {
		return false, errors.New("skriveri: expected a real submission and a positive form limit")
	}
	if err := s.Check(); err != nil {
		return false, err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return false, err
	}
	lock := "insert into " + formLocksTable + " (handle) values (?)"
	if d.mysql() {
		lock += " on duplicate key update handle = ?"
	} else {
		lock += " on conflict (handle) do update set handle = ?"
	}
	real := false
	where, args := r.where(d, storage.SubmissionQuery{Form: s.Form, Site: content.AllSites, Status: content.SubmissionSubmitted, Fake: &real, Since: since})
	count := "select count(*) from " + d.q(SubmissionsTable) + where
	// A surrounding MySQL transaction might already have an older
	// consistent snapshot. A locking read sees current committed rows.
	if d.mysql() && db.From(ctx).InTransaction() {
		count += " for update"
	}
	var saved *content.Submission
	err = db.TransactionWithAttempts(ctx, 3, func(tx context.Context) error {
		saved = nil
		if _, err := db.Exec(tx, lock, s.Form, s.Form); err != nil {
			return err
		}
		n, err := db.SelectOne[int](tx, count, args...)
		if err != nil || n >= limit {
			return err
		}
		saved = s.Clone()
		return r.save(tx, d, saved)
	})
	if err != nil || saved == nil {
		return false, err
	}
	s.ID, s.CreatedAt, s.Status = saved.ID, saved.CreatedAt, saved.Status
	s.FinalizedAt = saved.FinalizedAt
	return true, nil
}

func (r *Submissions) save(ctx context.Context, d sqlDialect, s *content.Submission) error {
	c := s.Clone()
	if c.ID == "" {
		c.ID = content.NewID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = r.r.clock(ctx)
	}
	c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
	var finalized *time.Time
	if c.FinalizedAt != nil {
		t := c.FinalizedAt.UTC().Truncate(time.Second)
		c.FinalizedAt, finalized = &t, &t
	}
	if c.Status == "" {
		c.Status = content.SubmissionSubmitted
	}
	data, err := encodeData(content.PlainData(c.Data))
	if err != nil {
		return fmt.Errorf("skriveri: the data of submission %s to form %q cannot be stored as JSON: %w", c.ID, c.Form, err)
	}
	var dispatched *string
	if len(c.Dispatched) > 0 {
		raw, err := json.Marshal(c.Dispatched)
		if err != nil {
			return err
		}
		text := string(raw)
		dispatched = &text
	}
	table := d.q(SubmissionsTable)
	var conflict error
	write := func(ctx context.Context) error {
		existing, err := db.Select[string](reading(ctx), "select "+d.q("form")+" from "+table+" where "+d.q("id")+" = ?", c.ID)
		if err != nil {
			return err
		}
		if len(existing) == 0 {
			_, err := db.Exec(ctx, "insert into "+table+" ("+submissionColumns(d)+") values (?, ?, ?, ?, ?, ?, ?, ?, ?)",
				c.ID, c.Form, c.Site, c.Status, c.Fake, data, c.CreatedAt, finalized, dispatched)
			return err
		}
		if existing[0] != c.Form {
			conflict = fmt.Errorf("skriveri: submission ID %s is already used by a submission to form %q, so it cannot be saved to form %q: leave the ID empty to have a new one assigned", c.ID, existing[0], c.Form)
			return conflict
		}
		_, err = db.Exec(ctx, "update "+table+" set "+d.q("site")+" = ?, "+d.q("status")+" = ?, "+d.q("fake")+" = ?, "+d.q("data")+" = ?, "+d.q("created_at")+" = ?, "+d.q("finalized_at")+" = ?, "+d.q("dispatched")+" = ? where "+d.q("id")+" = ?",
			c.Site, c.Status, c.Fake, data, c.CreatedAt, finalized, dispatched, c.ID)
		return err
	}
	for attempt := 0; ; attempt++ {
		if db.InTransaction(ctx) {
			err = db.Transaction(ctx, write)
		} else {
			err = write(ctx)
		}
		// Two first saves of one ID at once: one inserts, and the other,
		// refused by the primary key, replaces it.
		if err == nil || !db.IsUniqueViolation(err) || attempt > 0 {
			break
		}
	}
	if err != nil {
		if conflict != nil && errors.Is(err, conflict) {
			return conflict
		}
		return fmt.Errorf("skriveri: cannot save submission %s to form %q: %w", c.ID, c.Form, err)
	}
	s.ID, s.CreatedAt, s.Status = c.ID, c.CreatedAt, c.Status
	if c.FinalizedAt != nil {
		t := *c.FinalizedAt
		s.FinalizedAt = &t
	}

	return nil
}

// where returns the conditions of a query, joined by "and", and their
// arguments. The query must have been checked.
func (r *Submissions) where(d sqlDialect, q storage.SubmissionQuery) (string, []any) {
	var conds []string
	var args []any
	add := func(cond string, arg any) {
		conds = append(conds, cond)
		args = append(args, arg)
	}
	if q.Form != "" {
		add(d.q("form")+" = ?", q.Form)
	}
	if q.Site != content.AllSites {
		add(d.q("site")+" = ?", q.Site)
	}
	if q.Status != "" {
		add(d.q("status")+" = ?", q.Status)
	}
	if q.Fake != nil {
		add(d.q("fake")+" = ?", *q.Fake)
	}
	// Stored times are whole seconds, so a bound with a fraction rounds up,
	// which selects the same rows: created_at >= 10:00:00.5 is
	// created_at >= 10:00:01, and created_at < 10:00:00.5 is
	// created_at < 10:00:01.
	if !q.Since.IsZero() {
		add(d.q("created_at")+" >= ?", ceilSecond(q.Since))
	}
	if !q.Before.IsZero() {
		add(d.q("created_at")+" < ?", ceilSecond(q.Before))
	}
	if q.BeforeID != "" {
		add(d.q("id")+" < ?", q.BeforeID)
	}
	if q.Unfinalized {
		conds = append(conds, d.q("finalized_at")+" is null")
	}
	if len(conds) == 0 {
		return "", nil
	}

	return " where " + strings.Join(conds, " and "), args
}

// ceilSecond returns t in UTC, rounded up to a whole second.
func ceilSecond(t time.Time) time.Time {
	t = t.UTC()
	if f := t.Truncate(time.Second); !f.Equal(t) {
		return f.Add(time.Second)
	}

	return t
}

// Find returns the submission with an ID in a form.
func (r *Submissions) Find(ctx context.Context, form, id string) (*content.Submission, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	notFound := &storage.NotFoundError{Kind: content.KindSubmission, Key: form + "/" + id}
	if !content.ValidHandle(form) || !content.ValidID(id) {
		return nil, notFound
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[submissionRow](reading(ctx), "select "+submissionColumns(d)+" from "+d.q(SubmissionsTable)+" where "+d.q("id")+" = ? and "+d.q("form")+" = ?", id, form)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read submission %s of form %q: %w", id, form, err)
	}
	if len(rows) == 0 {
		return nil, notFound
	}

	return rows[0].submission()
}

// List returns the submissions a query selects, newest first.
func (r *Submissions) List(ctx context.Context, q storage.SubmissionQuery) ([]*content.Submission, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := q.Check(); err != nil {
		return nil, err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	where, args := r.where(d, q)
	limit, limitArgs := d.limit(max(q.Limit, 0), max(q.Offset, 0))
	rows, err := db.Select[submissionRow](reading(ctx), "select "+submissionColumns(d)+" from "+d.q(SubmissionsTable)+where+" order by "+d.q("id")+" desc"+limit, append(args, limitArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list submissions: %w", err)
	}
	out := make([]*content.Submission, 0, len(rows))
	for _, rw := range rows {
		sub, err := rw.submission()
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}

	return out, nil
}

// Count returns how many submissions a query selects.
func (r *Submissions) Count(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := q.Check(); err != nil {
		return 0, err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return 0, err
	}
	where, args := r.where(d, q)
	n, err := db.Select[int](reading(ctx), "select count(*) from "+d.q(SubmissionsTable)+where, args...)
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot count submissions: %w", err)
	}

	return n[0], nil
}

// Delete removes a submission.
func (r *Submissions) Delete(ctx context.Context, form, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	notFound := &storage.NotFoundError{Kind: content.KindSubmission, Key: form + "/" + id}
	if !content.ValidHandle(form) || !content.ValidID(id) {
		return notFound
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return err
	}
	res, err := db.Exec(ctx, "delete from "+d.q(SubmissionsTable)+" where "+d.q("id")+" = ? and "+d.q("form")+" = ?", id, form)
	if err != nil {
		return fmt.Errorf("skriveri: cannot delete submission %s of form %q: %w", id, form, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("skriveri: cannot delete submission %s of form %q: %w", id, form, err)
	}
	if n == 0 {
		return notFound
	}

	return nil
}

// DeleteWhere deletes the submissions a query selects.
func (r *Submissions) DeleteWhere(ctx context.Context, q storage.SubmissionQuery) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if q.Form == "" {
		return 0, errors.New("skriveri: cannot delete submissions without a form: name the form whose submissions to delete")
	}
	if err := q.Check(); err != nil {
		return 0, err
	}
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return 0, err
	}
	where, args := r.where(d, q)
	res, err := db.Exec(ctx, "delete from "+d.q(SubmissionsTable)+where, args...)
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot delete the submissions of form %q: %w", q.Form, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot delete the submissions of form %q: %w", q.Form, err)
	}

	return int(n), nil
}

// Forms returns the forms that have submissions, sorted.
func (r *Submissions) Forms(ctx context.Context) ([]string, error) {
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	forms, err := db.Select[string](reading(ctx), "select distinct "+d.q("form")+" from "+d.q(SubmissionsTable)+" order by "+d.q("form"))
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot list the forms that have submissions: %w", err)
	}
	if forms == nil {
		forms = []string{}
	}

	return forms, nil
}

// CheckSubmissions reports rows that cannot be read. It reads each row once
// per Submissions value: later checks read only the rows added since, by
// ID, and check that the rows found unreadable are still there. A row
// added by another process with an ID lower than any read before, as
// skriveri:import may add, is first checked by a new process, such as
// skriveri:doctor.
func (r *Submissions) CheckSubmissions(ctx context.Context) ([]storage.SubmissionProblem, error) {
	ctx, d, err := r.r.conn(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	table := d.q(SubmissionsTable)
	limit, limitArgs := d.limit(checkPage, 0)
	for {
		rows, err := db.Select[submissionRow](reading(ctx), "select "+submissionColumns(d)+" from "+table+" where "+d.q("id")+" > ? order by "+d.q("id")+limit, append([]any{r.checkedTo}, limitArgs...)...)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot read the submissions: %w", err)
		}
		for _, rw := range rows {
			if _, err := rw.submission(); err != nil {
				r.bad[rw.ID] = storage.SubmissionProblem{Path: "table " + SubmissionsTable + ", submission " + rw.ID, Err: err}
			}
			r.checkedTo = rw.ID
		}
		if len(rows) < checkPage {
			break
		}
	}
	var out []storage.SubmissionProblem
	for id, p := range r.bad {
		still, err := db.Select[string](reading(ctx), "select "+d.q("id")+" from "+table+" where "+d.q("id")+" = ?", id)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot read the submissions: %w", err)
		}
		if len(still) == 0 {
			delete(r.bad, id)
			continue
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b storage.SubmissionProblem) int { return strings.Compare(a.Path, b.Path) })

	return out, nil
}
