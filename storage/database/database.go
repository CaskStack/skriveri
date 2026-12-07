// Package database is Skriveri's database storage driver for entries. It
// stores entries in the application's own database through Laravel Go's
// database layer (package go.laravel.com/db), in one table,
// skriveri_entries, which the migrations in storage/database/migrations
// create when the application runs migrate. Collections and blueprints are
// configuration, which always stays in YAML files: open a flat-file store
// with flatfile.WithoutEntries for them and join the two with [NewStore]
// (or [storage.Compose] and [NewEntries]).
//
// PostgreSQL and SQLite are supported. MySQL and MariaDB are untested.
//
// # The database comes from the context
//
// [Entries] holds no database handle. Like the rest of Laravel Go, it runs
// each query on the database that the context it is called with carries
// (see db.From): the application's default database in a request, console
// command, queued job, or test client's context, or the connection that
// [WithConnection] names. A context in a transaction joins it. A context
// that carries neither an application nor a connection, such as
// context.Background(), makes every method return an error.
//
// # Table
//
//	id          ULID, primary key
//	collection  collection handle
//	slug        unique per collection
//	status      draft or published
//	date        the entry's date; null when it has none
//	data        the entry's field values as a JSON object (jsonb on PostgreSQL)
//	created_at, updated_at
//
// Times are stored in UTC, truncated to the second. On PostgreSQL the text
// columns use the "C" collation, so they compare byte-wise as Skriveri's
// queries do.
//
// # Field values
//
// The data column holds plain JSON, so it stays readable and queryable by
// other tools. JSON cannot tell an int64 from a float64 or a time from a
// string, so on read the data is decoded generically, then normalised
// through the collection's blueprint, as the flat-file driver does:
//
//   - A field the blueprint defines gets its field type's normalised Go type
//     (string, bool, int64, time.Time, or []string). A stored value the
//     field type refuses, for example after the blueprint changed, is kept
//     as decoded.
//   - Any other key is decoded generically: a number without a fraction or
//     exponent that fits becomes int64, any other number float64; a list of
//     strings becomes []string, other lists []any; objects become
//     map[string]any; strings, booleans, and null stay as they are. A
//     time.Time in such a key is stored as an RFC 3339 string and comes
//     back as that string, and a float64 with no fraction comes back as
//     int64.
//
// Times inside data are written in UTC truncated to the second. PostgreSQL's
// jsonb cannot hold a string containing the NUL character.
//
// # Queries
//
// [content.EntryQuery] semantics are matched exactly. The collection and
// status, and conditions on the built-in attributes (id, slug, status,
// date, created_at, updated_at), run in SQL where the SQL is provably
// equivalent to [content.EntryQuery.Match]. When every condition and every
// order runs in SQL, ordering, limit, offset, and Count do too, and only
// the requested page is read.
//
// A query that filters or orders by a data field (or by an attribute in a
// way SQL cannot express exactly, such as comparing a slug with a time)
// loads every row of the collection that the SQL part selects, decodes it,
// and filters, sorts, and paginates in memory with the content package's
// own evaluator. Data-field conditions are not translated to JSON SQL in
// this version. Such queries cost time and memory in proportion to the
// collection's size (or the subset the status and attribute conditions
// leave), not the page size: comfortable for thousands of entries per
// collection, slow for hundreds of thousands. Filter by status and
// attributes where you can to narrow what is loaded.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Table is the name of the table that holds the entries.
const Table = "skriveri_entries"

// columns lists the table's columns in the order rows are scanned.
const columns = `"id", "collection", "slug", "status", "date", "data", "created_at", "updated_at"`

// Option configures [Entries].
type Option func(*Entries)

// WithFieldTypes sets the field type registry used to normalise field
// values when entries are read. The default is [content.NewFieldTypes].
func WithFieldTypes(types *content.FieldTypes) Option {
	return func(r *Entries) { r.types = types }
}

// WithConnection runs the repository's queries on the named database
// connection (one of config.Database.Connections) instead of the
// application's default database.
func WithConnection(name string) Option {
	return func(r *Entries) { r.connection = name }
}

// WithClock sets the function that supplies the current time for
// timestamps. By default it is the application's clock (date.Now), so
// tests that travel in time move Skriveri's timestamps too, or time.Now
// when the context carries no application.
func WithClock(now func() time.Time) Option {
	return func(r *Entries) { r.now = now }
}

// Entries is the database entry repository. It implements
// [storage.EntryRepository]; its methods are safe for concurrent use.
type Entries struct {
	collections storage.CollectionRepository
	blueprints  storage.BlueprintRepository
	types       *content.FieldTypes
	connection  string
	now         func() time.Time
}

var _ storage.EntryRepository = (*Entries)(nil)

// NewEntries returns a database entry repository. It checks that an
// entry's collection exists in collections before saving it, and reads
// each collection's blueprint from blueprints to normalise field values.
// Both are normally a flat-file store's repositories.
func NewEntries(collections storage.CollectionRepository, blueprints storage.BlueprintRepository, opts ...Option) *Entries {
	r := &Entries{collections: collections, blueprints: blueprints, types: content.NewFieldTypes()}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// NewStore returns a [storage.Store] with config's collections and
// blueprints and entries in the database:
//
//	config, err := flatfile.Open(dir, flatfile.WithoutEntries())
//	if err != nil {
//		return err
//	}
//	store := database.NewStore(config)
//
// It is storage.Compose(config, NewEntries(config.Collections(),
// config.Blueprints(), opts...)), so deleting a collection that has
// entries in the database fails with [storage.ErrCollectionNotEmpty].
func NewStore(config storage.Store, opts ...Option) storage.Store {
	return storage.Compose(config, NewEntries(config.Collections(), config.Blueprints(), opts...))
}

// conn returns the context to run queries with and its database, or an
// error when ctx carries neither an application nor a connection.
func (r *Entries) conn(ctx context.Context) (qctx context.Context, conn *db.DB, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	defer func() {
		if p := recover(); p != nil {
			qctx, conn = nil, nil
			err = fmt.Errorf("skriveri: the database entry repository needs a context that carries the Laravel application (a request, command, job, or test client's context) or a database connection: %v", p)
		}
	}()
	if r.connection != "" {
		ctx = db.Connection(ctx, r.connection)
	}
	return ctx, db.From(ctx), nil
}

// clock returns the current time in UTC, truncated to the second.
func (r *Entries) clock(ctx context.Context) (now time.Time) {
	if r.now != nil {
		return r.now().UTC().Truncate(time.Second)
	}
	defer func() {
		if recover() != nil {
			now = time.Now().UTC().Truncate(time.Second)
		}
	}()
	return date.Now(ctx).UTC().Truncate(time.Second)
}

// reading returns the context to run a query that returns rows with: ctx,
// with its values (so the query runs on ctx's database and joins ctx's
// transaction) but without its cancellation. Callers check ctx.Err()
// before they query.
//
// This works around a lost wakeup in database/sql in Go 1.27.0. When a
// query's context can be canceled, database/sql starts a goroutine that
// closes the *sql.Rows once the rows end, taking the rows' new
// closingMutex for writing while the caller still takes it for reading
// (Rows.Err, Rows.Close). If a reader holds the mutex when the closer's
// first compare-and-swap fails and lets go before its second, the closer
// marks the unlocked mutex "writer waiting" and sleeps with no one left to
// wake it; every later reader then waits for it, and the query never
// returns. A context that cannot be canceled starts no such goroutine. It
// hung the contract suite's concurrent tests on SQLite about once in
// several hundred runs. The cost is that a canceled context no longer
// interrupts a SELECT that is already running; Skriveri's queries read
// one collection. Remove this once Go's database/sql is fixed.
func reading(ctx context.Context) context.Context {
	return context.WithoutCancel(ctx)
}

// row is one row of the table.
type row struct {
	ID         string     `db:"id"`
	Collection string     `db:"collection"`
	Slug       string     `db:"slug"`
	Status     string     `db:"status"`
	Date       *time.Time `db:"date"`
	Data       string     `db:"data"`
	CreatedAt  time.Time  `db:"created_at"`
	UpdatedAt  time.Time  `db:"updated_at"`
}

// decoder turns rows into entries, looking up each collection's blueprint
// once.
type decoder struct {
	r          *Entries
	blueprints map[string]*content.Blueprint
}

func (r *Entries) decoder() *decoder {
	return &decoder{r: r, blueprints: map[string]*content.Blueprint{}}
}

// blueprint returns the blueprint of a collection, or nil when the
// collection or its blueprint is not defined.
func (d *decoder) blueprint(ctx context.Context, collection string) (*content.Blueprint, error) {
	if bp, ok := d.blueprints[collection]; ok {
		return bp, nil
	}
	var bp *content.Blueprint
	c, err := d.r.collections.Find(ctx, collection)
	switch {
	case errors.Is(err, storage.ErrNotFound):
	case err != nil:
		return nil, err
	default:
		bp, err = d.r.blueprints.Find(ctx, c.BlueprintHandle())
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, err
		}
	}
	d.blueprints[collection] = bp
	return bp, nil
}

func (d *decoder) entry(ctx context.Context, rw row) (*content.Entry, error) {
	data, err := decodeData(rw.Data)
	if err != nil {
		return nil, fmt.Errorf("skriveri: entry %s (%s/%s) has data that is not a JSON object: %w", rw.ID, rw.Collection, rw.Slug, err)
	}
	bp, err := d.blueprint(ctx, rw.Collection)
	if err != nil {
		return nil, err
	}
	normalise(data, bp, d.r.types)
	e := &content.Entry{
		ID:         rw.ID,
		Collection: rw.Collection,
		Slug:       rw.Slug,
		Status:     content.Status(rw.Status),
		Data:       data,
		CreatedAt:  rw.CreatedAt.UTC(),
		UpdatedAt:  rw.UpdatedAt.UTC(),
	}
	if rw.Date != nil {
		e.Date = rw.Date.UTC()
	}
	return e, nil
}

func (d *decoder) entries(ctx context.Context, rows []row) ([]*content.Entry, error) {
	out := make([]*content.Entry, len(rows))
	for i, rw := range rows {
		e, err := d.entry(ctx, rw)
		if err != nil {
			return nil, err
		}
		out[i] = e
	}
	return out, nil
}

// one returns the entry the query selects, or a *storage.NotFoundError
// with key.
func (r *Entries) one(ctx context.Context, key, where string, args ...any) (*content.Entry, error) {
	ctx, _, err := r.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[row](reading(ctx), "select "+columns+" from "+Table+" where "+where, args...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot read entry %s: %w", key, err)
	}
	if len(rows) == 0 {
		return nil, &storage.NotFoundError{Kind: "entry", Key: key}
	}
	return r.decoder().entry(ctx, rows[0])
}

// Find returns the entry with the given ID, or a *storage.NotFoundError.
func (r *Entries) Find(ctx context.Context, id string) (*content.Entry, error) {
	if id == "" {
		return nil, &storage.NotFoundError{Kind: "entry", Key: id}
	}
	return r.one(ctx, id, `"id" = ?`, id)
}

// FindBySlug returns the entry with the given slug in a collection, or a
// *storage.NotFoundError.
func (r *Entries) FindBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	return r.one(ctx, collection+"/"+slug, `"collection" = ? and "slug" = ?`, collection, slug)
}

// prepareQuery validates q, checks its collection exists, and plans it.
func (r *Entries) prepareQuery(ctx context.Context, q content.EntryQuery) (context.Context, *plan, db.Dialect, error) {
	if err := q.Validate(); err != nil {
		return nil, nil, 0, err
	}
	ctx, conn, err := r.conn(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	if _, err := r.collections.Find(ctx, q.Collection); err != nil {
		return nil, nil, 0, err
	}
	return ctx, newPlan(conn.Dialect(), q), conn.Dialect(), nil
}

// Query returns the entries the query selects, with the semantics of
// [content.EntryQuery.Apply]. See the package documentation for which parts
// run in SQL.
func (r *Entries) Query(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	ctx, p, dialect, err := r.prepareQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	sql := "select " + columns + " from " + Table + " where " + joinAnd(p.where)
	args := p.args
	if p.exact {
		sql += " order by " + orderBy(q)
		switch {
		case q.Limit > 0:
			sql += " limit ?"
			args = append(args, q.Limit)
		case q.Offset > 0 && dialect == db.SQLite:
			sql += " limit -1"
		}
		if q.Offset > 0 {
			sql += " offset ?"
			args = append(args, q.Offset)
		}
	}
	rows, err := db.Select[row](reading(ctx), sql, args...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot query entries of collection %q: %w", q.Collection, err)
	}
	entries, err := r.decoder().entries(ctx, rows)
	if err != nil {
		return nil, err
	}
	if p.exact {
		return entries, nil
	}
	return q.Apply(entries), nil
}

// Count returns how many entries the query matches, ignoring its Limit and
// Offset.
func (r *Entries) Count(ctx context.Context, q content.EntryQuery) (int, error) {
	ctx, p, _, err := r.prepareQuery(ctx, q)
	if err != nil {
		return 0, err
	}
	if p.exact {
		n, err := db.SelectOne[int64](reading(ctx), "select count(*) from "+Table+" where "+joinAnd(p.where), p.args...)
		if err != nil {
			return 0, fmt.Errorf("skriveri: cannot count entries of collection %q: %w", q.Collection, err)
		}
		return int(n), nil
	}
	q.Limit, q.Offset = 0, 0
	found, err := r.Query(ctx, q)
	return len(found), err
}

func joinAnd(clauses []string) string {
	out := ""
	for i, c := range clauses {
		if i > 0 {
			out += " and "
		}
		out += "(" + c + ")"
	}
	return out
}

// Save creates or updates an entry, as [storage.EntryRepository.Save]
// describes. The slug's uniqueness is enforced by the table's unique index,
// so of two concurrent saves of one slug exactly one succeeds and the
// other returns a *storage.SlugTakenError. When ctx is in a transaction,
// Save runs in a savepoint of it, so a refused save leaves the transaction
// usable.
func (r *Entries) Save(ctx context.Context, e *content.Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e == nil {
		return errors.New("skriveri: cannot save a nil entry")
	}
	ent := e.Clone()
	if ent.Status == "" {
		ent.Status = content.StatusPublished
	}
	if !ent.Date.IsZero() {
		ent.Date = ent.Date.UTC().Truncate(time.Second)
	}
	if err := ent.Check(); err != nil {
		return err
	}
	ctx, _, err := r.conn(ctx)
	if err != nil {
		return err
	}
	if _, err := r.collections.Find(ctx, ent.Collection); err != nil {
		return err
	}
	data, err := encodeData(ent.Data)
	if err != nil {
		return fmt.Errorf("skriveri: the data of entry %q in collection %q cannot be stored as JSON: %w", ent.Slug, ent.Collection, err)
	}
	now := r.clock(ctx)
	if ent.ID == "" {
		ent.ID = content.NewID()
	}
	write := func(ctx context.Context) error { return r.write(ctx, ent, data, now) }
	if db.InTransaction(ctx) {
		err = db.Transaction(ctx, write)
	} else {
		err = write(ctx)
	}
	if err != nil {
		if db.IsUniqueViolation(err) {
			return r.conflict(ctx, ent, err)
		}
		return fmt.Errorf("skriveri: cannot save entry %q in collection %q: %w", ent.Slug, ent.Collection, err)
	}
	e.ID = ent.ID
	e.Status = ent.Status
	e.Date = ent.Date
	e.CreatedAt = ent.CreatedAt
	e.UpdatedAt = ent.UpdatedAt
	return nil
}

// write inserts or updates ent, setting its timestamps. It writes nothing
// when the stored entry is the same.
func (r *Entries) write(ctx context.Context, ent *content.Entry, data string, now time.Time) error {
	var dateArg *time.Time
	if !ent.Date.IsZero() {
		dateArg = &ent.Date
	}
	existing, err := db.Select[row](reading(ctx), "select "+columns+" from "+Table+" where \"id\" = ?", ent.ID)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		old := existing[0]
		ent.CreatedAt = old.CreatedAt.UTC()
		if unchanged(old, ent, data) {
			ent.UpdatedAt = old.UpdatedAt.UTC()
			return nil
		}
		ent.UpdatedAt = now
		res, err := db.Exec(ctx, "update "+Table+` set "collection" = ?, "slug" = ?, "status" = ?, "date" = ?, "data" = ?, "updated_at" = ? where "id" = ?`,
			ent.Collection, ent.Slug, string(ent.Status), dateArg, data, ent.UpdatedAt, ent.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		// Deleted since it was read: create it again.
	}
	if ent.CreatedAt.IsZero() {
		ent.CreatedAt = now
	} else {
		ent.CreatedAt = ent.CreatedAt.UTC().Truncate(time.Second)
	}
	ent.UpdatedAt = now
	_, err = db.Exec(ctx, "insert into "+Table+" ("+columns+") values (?, ?, ?, ?, ?, ?, ?, ?)",
		ent.ID, ent.Collection, ent.Slug, string(ent.Status), dateArg, data, ent.CreatedAt, ent.UpdatedAt)
	return err
}

// unchanged reports whether saving ent over the stored row old would
// change nothing.
func unchanged(old row, ent *content.Entry, data string) bool {
	if old.Collection != ent.Collection || old.Slug != ent.Slug || old.Status != string(ent.Status) {
		return false
	}
	if (old.Date == nil) != ent.Date.IsZero() || (old.Date != nil && !old.Date.Equal(ent.Date)) {
		return false
	}
	stored, err := decodeData(old.Data)
	if err != nil {
		return false
	}
	again, err := encodeData(stored)
	return err == nil && again == data
}

// conflict explains a unique violation: the slug is taken, or (rarely) an
// entry with the same ID was created at the same moment.
func (r *Entries) conflict(ctx context.Context, ent *content.Entry, cause error) error {
	holders, err := db.Select[string](reading(ctx), "select \"id\" from "+Table+` where "collection" = ? and "slug" = ? and "id" <> ?`, ent.Collection, ent.Slug, ent.ID)
	if err == nil && len(holders) > 0 {
		return &storage.SlugTakenError{Collection: ent.Collection, Slug: ent.Slug, ID: holders[0]}
	}
	return fmt.Errorf("skriveri: cannot save entry %s (%q in collection %q): another entry with the same ID was saved at the same time; try again: %w", ent.ID, ent.Slug, ent.Collection, cause)
}

// Delete removes the entry with the given ID, or returns a
// *storage.NotFoundError.
func (r *Entries) Delete(ctx context.Context, id string) error {
	ctx, _, err := r.conn(ctx)
	if err != nil {
		return err
	}
	res, err := db.Exec(ctx, "delete from "+Table+` where "id" = ?`, id)
	if err != nil {
		return fmt.Errorf("skriveri: cannot delete entry %s: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("skriveri: cannot delete entry %s: %w", id, err)
	}
	if n == 0 {
		return &storage.NotFoundError{Kind: "entry", Key: id}
	}
	return nil
}
