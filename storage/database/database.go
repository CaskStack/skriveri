// Package database is Skriveri's database storage driver for content. It
// stores entries, the stored data of terms, the values of global sets,
// revisions, and form submissions in the application's own database through Laravel Go's
// database layer (package go.laravel.com/db), in the tables
// skriveri_entries, skriveri_terms, skriveri_globals (see [Globals]),
// skriveri_revisions (see [Revisions]), and skriveri_submissions (see
// [Submissions]), which the migrations in
// storage/database/migrations create when the application runs migrate.
// Collections, blueprints, taxonomies, and global set definitions are
// configuration, which always stays in YAML files: open a flat-file store
// with flatfile.WithoutEntries for them and join the two with [NewStore]
// (or [storage.Compose], [NewEntries], [NewTerms], and [NewGlobals]).
//
// SQLite, PostgreSQL, MySQL 8, and MariaDB 10.11 and later are supported
// and tested.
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
//	site        site handle; '' for the default site
//	origin      the ID of the entry this one translates; null for an original
//	slug        unique per collection and site
//	status      draft or published
//	date        the entry's date; null when it has none
//	data        the entry's field values as a JSON object (jsonb on PostgreSQL)
//	search      every top-level string in data, lowercased, as a JSON object,
//	            and each compound field's strings at every depth (see
//	            [Entries.Reindex]); Skriveri keeps it up to date for searching
//	search_words  field-specific terms for the native full-text index, or
//	              NULL for old or oversized documents
//	created_at, updated_at
//
// The default site is stored as an empty string rather than by its handle, so that the
// handle can change, as it does when an extension adds sites to an
// installation that had none, without updating a row.
//
// Times are stored in UTC, truncated to the second. The text columns
// compare byte-wise, as Skriveri's queries do: they use the "C" collation
// on PostgreSQL, utf8mb4_0900_bin on MySQL, and utf8mb4_nopad_bin on
// MariaDB. After upgrading Skriveri, run migrate and then
// skriveri:search:reindex to index existing entries for full-text search.
//
// # Field values
//
// The data column holds plain JSON, so it stays readable and queryable by
// other tools. JSON cannot tell an int64 from a float64 or a time from a
// string, so on read the data is decoded generically, then normalised
// through the collection's blueprint, as the flat-file driver does:
//
//   - A field the blueprint defines gets its field type's normalised Go type
//     (string, bool, int64, time.Time, or []string). A compound field's
//     value (a group's map[string]any, a grid's or replicator's []any of
//     map[string]any) is normalised at every depth through the field type
//     registry, so a nested date is a time.Time too. A stored value the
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
// [content.EntryQuery] semantics are matched exactly, and every query runs
// in SQL where the SQL is provably equivalent to the content package's own
// evaluator: the collection and status; conditions on the built-in
// attributes; conditions and orders on data fields of the built-in field
// types and on keys the blueprint does not define, using the database's
// JSON functions, and search. A substring search compares lowercased
// values byte by byte. Full-text search uses field-specific words through
// SQLite FTS5, PostgreSQL GIN or MySQL and MariaDB FULLTEXT. Then
// ordering, limit, offset, and Count run in SQL too, and only the requested
// page is read.
//
// SQL matches the evaluator only on values in the form Skriveri writes
// them. Before a query that uses data fields, one probe query checks that
// every entry it could select holds those fields in that form: numbers that
// are integers within ±2^53, lists of strings (and no lists in a field it
// orders by), dates and date-times as Skriveri writes them, and so on. If
// one does not, for instance after a blueprint change or a hand edit, that
// query loads the rows the rest of its SQL selects and filters, sorts, and
// paginates them in memory with the evaluator, as do queries that:
//
//   - use a field of a type the application registered (only the built-in
//     types' stored forms are known);
//   - use a compound field (group, grid, or replicator, or an
//     application's own compound type) in a condition or order: its values
//     are objects and lists of objects, which are not queryable, so it is
//     answered by the evaluator's rules;
//   - search whole words in old or oversized documents, in very large
//     queries, or inside an InnoDB transaction whose uncommitted changes
//     the native full-text index cannot see;
//   - search a compound field whose strings in the search column were
//     gathered with another definition of it than the blueprint's now (a
//     row saved before this version or before the blueprint changed the
//     field; see [Entries.Reindex]), that holds a field of an
//     application's own type, or with a text holding U+001F, which joins
//     the field's strings in the column;
//   - compare a field with a value of another kind than it holds (a time
//     with a text field, a number beyond ±2^53, text with a NUL or invalid
//     UTF-8);
//   - order by a list field.
//
// Those queries cost time and memory in proportion to the rows the SQL part
// selects, not the page size.
package database

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Table is the name of the table that holds the entries.
const Table = "skriveri_entries"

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

// WithContentChanged calls fn after a change to an entry, term or global
// value commits. Changes inside rolled-back transactions and private
// working copies do not call it. fn must be safe for concurrent use.
func WithContentChanged(fn func()) Option {
	return func(r *Entries) { r.contentChanged = fn }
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
	collections    storage.CollectionRepository
	blueprints     storage.BlueprintRepository
	types          *content.FieldTypes
	builtins       *content.FieldTypes
	connection     string
	now            func() time.Time
	contentChanged func()
	// planned, when set, is told whether each query and count ran in SQL.
	// Tests set it.
	planned func(inSQL bool)
	// reindexed, when set, is called after each batch Reindex writes.
	// Tests set it.
	reindexed func()
}

var (
	_ storage.EntryRepository = (*Entries)(nil)
	_ storage.EntryReindexer  = (*Entries)(nil)
)

// NewEntries returns a database entry repository. It checks that an
// entry's collection exists in collections before saving it, and reads
// each collection's blueprint from blueprints to normalise field values.
// Both are normally a flat-file store's repositories.
func NewEntries(collections storage.CollectionRepository, blueprints storage.BlueprintRepository, opts ...Option) *Entries {
	r := &Entries{collections: collections, blueprints: blueprints, types: content.NewFieldTypes(), builtins: content.NewFieldTypes()}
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
// config.Blueprints(), opts...), storage.WithTerms(NewTerms(
// config.Taxonomies(), config.Blueprints(), opts...)),
// storage.WithGlobals(NewGlobals(config.GlobalSets(), config.Blueprints(),
// opts...))), so deleting a collection that has entries in the database
// fails with [storage.ErrCollectionNotEmpty], and deleting a taxonomy that
// has terms there with [storage.ErrTaxonomyNotEmpty].
func NewStore(config storage.Store, opts ...Option) storage.Store {
	return storage.Compose(config, NewEntries(config.Collections(), config.Blueprints(), opts...),
		storage.WithTerms(NewTerms(config.Taxonomies(), config.Blueprints(), opts...)),
		storage.WithGlobals(NewGlobals(config.GlobalSets(), config.Blueprints(), opts...)))
}

// conn returns the context to run queries with and its database's dialect,
// or an error when ctx carries neither an application nor a connection.
func (r *Entries) conn(ctx context.Context) (qctx context.Context, d sqlDialect, err error) {
	if err := ctx.Err(); err != nil {
		return nil, d, err
	}
	defer func() {
		if p := recover(); p != nil {
			qctx = nil
			err = fmt.Errorf("skriveri: the database entry repository needs a context that carries the Laravel application (a request, command, job, or test client's context) or a database connection: %v", p)
		}
	}()
	if r.connection != "" {
		ctx = db.Connection(ctx, r.connection)
	}
	return ctx, sqlDialect{db.From(ctx).Dialect()}, nil
}

// changed waits for the outermost commit. Resolve the connection first:
// the application may have supplied a transaction as its default database
// without binding that connection to the request's context.
func (r *Entries) changed(ctx context.Context, err error) error {
	if err != nil || r.contentChanged == nil {
		return err
	}
	return db.AfterCommit(db.From(ctx).Context(ctx), func(context.Context) error {
		r.contentChanged()
		return nil
	})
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
	Site       string     `db:"site"`
	Origin     *string    `db:"origin"`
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
	normalise(data, rw.Data, bp, d.r.types)
	e := &content.Entry{
		ID:         rw.ID,
		Collection: rw.Collection,
		Site:       rw.Site,
		Slug:       rw.Slug,
		Status:     content.Status(rw.Status),
		Data:       data,
		CreatedAt:  rw.CreatedAt.UTC(),
		UpdatedAt:  rw.UpdatedAt.UTC(),
	}
	if rw.Date != nil {
		e.Date = rw.Date.UTC()
	}
	if rw.Origin != nil {
		e.Origin = *rw.Origin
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
func (r *Entries) one(ctx context.Context, key string, where func(d sqlDialect) string, args ...any) (*content.Entry, error) {
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Select[row](reading(ctx), "select "+d.columns()+" from "+d.q(Table)+" where "+where(d), args...)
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
	return r.one(ctx, id, func(d sqlDialect) string { return d.q("id") + " = ?" }, id)
}

// FindBySlug returns the entry with the given slug in a collection, in the
// default site, or a *storage.NotFoundError.
func (r *Entries) FindBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	return r.FindBySlugInSite(ctx, collection, "", slug)
}

// FindBySlugInSite returns the entry with the given slug in a collection
// and site, or a *storage.NotFoundError.
func (r *Entries) FindBySlugInSite(ctx context.Context, collection, site, slug string) (*content.Entry, error) {
	return r.one(ctx, storage.SlugKey(collection, site, slug), func(d sqlDialect) string {
		return d.q("collection") + " = ? and " + d.q("site") + " = ? and " + d.q("slug") + " = ?"
	}, collection, site, slug)
}

// prepared is a query ready to run.
type prepared struct {
	ctx context.Context
	d   sqlDialect
	p   *plan
	dec *decoder
	// bp is the collection's blueprint, or nil, for the evaluator.
	bp *content.Blueprint
}

// prepareQuery validates q, checks its collection exists, and plans it.
// When the plan runs in SQL only if the values of the data fields it uses
// are in canonical form, it checks that they are in every row the query
// covers, and otherwise plans to run in memory.
func (r *Entries) prepareQuery(ctx context.Context, q content.EntryQuery, read ...string) (*prepared, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := r.collections.Find(ctx, q.Collection); err != nil {
		return nil, err
	}
	dec := r.decoder()
	bp, err := dec.blueprint(ctx, q.Collection)
	if err != nil {
		return nil, err
	}
	p := newPlan(d, q, bp, r.types, r.builtins, read...)
	// InnoDB's full-text index cannot see uncommitted writes.
	if d.mysql() && q.FullText && q.SearchText() != "" && db.From(ctx).InTransaction() {
		p.exact = false
	}
	if p.exact && len(p.canonical) > 0 {
		odd, err := db.Select[int](reading(ctx), "select 1 from "+d.q(Table)+" where "+p.base.sql()+" and not ("+strings.Join(p.canonical, " and ")+") limit 1", p.base.args...)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot query entries of collection %q: %w", q.Collection, err)
		}
		p.exact = len(odd) == 0
	}
	if r.planned != nil {
		r.planned(p.exact)
	}
	return &prepared{ctx: ctx, d: d, p: p, dec: dec, bp: bp}, nil
}

// Query returns the entries the query selects, with the semantics of
// [content.EntryQuery.Apply]. See the package documentation for how it
// runs.
func (r *Entries) Query(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	pq, err := r.prepareQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	d, p := pq.d, pq.p
	sql := "select " + d.columns() + " from " + d.q(Table) + " where " + p.base.sql()
	args := p.base.args
	if p.exact {
		page, pageArgs := d.limit(q.Limit, q.Offset)
		sql += " and " + p.data.sql() + " order by " + p.order + page
		args = slices.Concat(args, p.data.args, pageArgs)
	}
	rows, err := db.Select[row](reading(pq.ctx), sql, args...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot query entries of collection %q: %w", q.Collection, err)
	}
	entries, err := pq.dec.entries(pq.ctx, rows)
	if err != nil {
		return nil, err
	}
	if p.exact {
		return entries, nil
	}
	return q.ApplyWith(entries, r.types, pq.bp), nil
}

// Count returns how many entries the query matches, ignoring its Limit and
// Offset.
func (r *Entries) Count(ctx context.Context, q content.EntryQuery) (int, error) {
	if err := q.Validate(); err != nil {
		return 0, err
	}
	q.Limit, q.Offset = 0, 0
	pq, err := r.prepareQuery(ctx, q)
	if err != nil {
		return 0, err
	}
	d, p := pq.d, pq.p
	if !p.exact {
		rows, err := db.Select[row](reading(pq.ctx), "select "+d.columns()+" from "+d.q(Table)+" where "+p.base.sql(), p.base.args...)
		if err != nil {
			return 0, fmt.Errorf("skriveri: cannot count entries of collection %q: %w", q.Collection, err)
		}
		entries, err := pq.dec.entries(pq.ctx, rows)
		if err != nil {
			return 0, err
		}
		n := 0
		for _, e := range entries {
			if q.MatchWith(e, r.types, pq.bp) {
				n++
			}
		}
		return n, nil
	}
	n, err := db.SelectOne[int64](reading(pq.ctx), "select count(*) from "+d.q(Table)+" where "+p.base.sql()+" and "+p.data.sql(), slices.Concat(p.base.args, p.data.args)...)
	if err != nil {
		return 0, fmt.Errorf("skriveri: cannot count entries of collection %q: %w", q.Collection, err)
	}
	return int(n), nil
}

// CountItems returns how many of the entries q matches hold each string
// among the items of field's list values, as
// [storage.EntryRepository.CountItems] describes. It runs as one grouped
// SQL query over the database's JSON array functions, reading no entry,
// when Query would run q in SQL and the field's stored values are in
// canonical form (for a terms field: lists of distinct valid slugs);
// otherwise it loads the rows q's SQL part selects and counts in memory.
func (r *Entries) CountItems(ctx context.Context, q content.EntryQuery, field string) (map[string]int, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	if !content.ValidHandle(field) {
		return nil, fmt.Errorf("skriveri: cannot count the items of field %q: %s", field, content.HandleRule)
	}
	q.Orders, q.Limit, q.Offset = nil, 0, 0
	pq, err := r.prepareQuery(ctx, q, field)
	if err != nil {
		return nil, err
	}
	d, p := pq.d, pq.p
	if !p.exact {
		rows, err := db.Select[row](reading(pq.ctx), "select "+d.columns()+" from "+d.q(Table)+" where "+p.base.sql(), p.base.args...)
		if err != nil {
			return nil, fmt.Errorf("skriveri: cannot count the items of field %q in collection %q: %w", field, q.Collection, err)
		}
		entries, err := pq.dec.entries(pq.ctx, rows)
		if err != nil {
			return nil, err
		}
		matched := entries[:0]
		for _, e := range entries {
			if q.MatchWith(e, r.types, pq.bp) {
				matched = append(matched, e)
			}
		}
		return content.CountItems(matched, field), nil
	}
	where := p.base.sql() + " and " + p.data.sql()
	type count struct {
		Item string `db:"item"`
		N    int64  `db:"n"`
	}
	counts, err := db.Select[count](reading(pq.ctx), d.countItems(where, field), slices.Concat(p.base.args, p.data.args)...)
	if err != nil {
		return nil, fmt.Errorf("skriveri: cannot count the items of field %q in collection %q: %w", field, q.Collection, err)
	}
	out := make(map[string]int, len(counts))
	for _, c := range counts {
		out[c.Item] += int(c.N)
	}
	return out, nil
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
	ctx, d, err := r.conn(ctx)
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
	search, err := r.searchIndex(ctx, r.decoder(), ent.Collection, data)
	if err != nil {
		return fmt.Errorf("skriveri: cannot index entry %q in collection %q for search: %w", ent.Slug, ent.Collection, err)
	}
	now := r.clock(ctx)
	if ent.ID == "" {
		ent.ID = content.NewID()
	}
	write := func(ctx context.Context) error { return r.write(ctx, d, ent, data, search, now) }
	if _, guarded := storage.ExpectedVersion(ctx); guarded || db.InTransaction(ctx) {
		err = db.Transaction(ctx, write)
	} else {
		err = write(ctx)
	}
	if err != nil {
		if db.IsUniqueViolation(err) {
			return r.conflict(ctx, d, ent, err)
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
func (r *Entries) write(ctx context.Context, d sqlDialect, ent *content.Entry, data, search string, now time.Time) error {
	words, err := wordDocument(ent, search)
	if err != nil {
		return err
	}
	var dateArg *time.Time
	if !ent.Date.IsZero() {
		dateArg = &ent.Date
	}
	var originArg *string
	if ent.Origin != "" {
		originArg = &ent.Origin
	}
	table := d.q(Table)
	existing, err := r.readForWrite(ctx, d, ent.ID)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		old := existing[0]
		ent.CreatedAt = old.CreatedAt.UTC()
		if unchanged(old, ent, data) {
			ent.UpdatedAt = old.UpdatedAt.UTC()
			// The entry is the same, but its search column may be from
			// before its blueprint changed or before the column held
			// compound fields' strings: saving it brings it up to date.
			return r.refreshSearch(ctx, d, ent, old.Data, search, words)
		}
		ent.UpdatedAt = now
		set := []string{"collection", "site", "origin", "slug", "status", "date", "data", "search", "search_words", "updated_at"}
		for i, c := range set {
			set[i] = d.q(c) + " = ?"
		}
		res, err := db.Exec(ctx, "update "+table+" set "+strings.Join(set, ", ")+" where "+d.q("id")+" = ?",
			ent.Collection, ent.Site, originArg, ent.Slug, string(ent.Status), dateArg, data, search, words, ent.UpdatedAt, ent.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return r.changed(ctx, err)
		}
		// Deleted since it was read: create it again.
	}
	if ent.CreatedAt.IsZero() {
		ent.CreatedAt = now
	} else {
		ent.CreatedAt = ent.CreatedAt.UTC().Truncate(time.Second)
	}
	ent.UpdatedAt = now
	_, err = db.Exec(ctx, "insert into "+table+" ("+d.columns()+", "+d.q("search")+", "+d.q("search_words")+") values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		ent.ID, ent.Collection, ent.Site, originArg, ent.Slug, string(ent.Status), dateArg, data, ent.CreatedAt, ent.UpdatedAt, search, words)
	return r.changed(ctx, err)
}

// unchanged reports whether saving ent over the stored row old would
// change nothing.
func unchanged(old row, ent *content.Entry, data string) bool {
	if old.Collection != ent.Collection || old.Site != ent.Site || old.Slug != ent.Slug || old.Status != string(ent.Status) {
		return false
	}
	if (old.Origin == nil) != (ent.Origin == "") || (old.Origin != nil && *old.Origin != ent.Origin) {
		return false
	}
	if (old.Date == nil) != ent.Date.IsZero() || (old.Date != nil && !old.Date.Equal(ent.Date)) {
		return false
	}
	return sameStored(old.Data, data)
}

// conflict explains a unique violation: the slug is taken, or (rarely) an
// entry with the same ID was created at the same moment.
func (r *Entries) conflict(ctx context.Context, d sqlDialect, ent *content.Entry, cause error) error {
	holders, err := db.Select[string](reading(ctx), "select "+d.q("id")+" from "+d.q(Table)+" where "+d.q("collection")+" = ? and "+d.q("site")+" = ? and "+d.q("slug")+" = ? and "+d.q("id")+" <> ?", ent.Collection, ent.Site, ent.Slug, ent.ID)
	if err == nil && len(holders) > 0 {
		return &storage.SlugTakenError{Collection: ent.Collection, Site: ent.Site, Slug: ent.Slug, ID: holders[0]}
	}
	return fmt.Errorf("skriveri: cannot save entry %s (%q in collection %q): another entry with the same ID was saved at the same time; try again: %w", ent.ID, ent.Slug, ent.Collection, cause)
}

// Delete removes the entry with the given ID, or returns a
// *storage.NotFoundError.
func (r *Entries) Delete(ctx context.Context, id string) error {
	ctx, d, err := r.conn(ctx)
	if err != nil {
		return err
	}
	if _, guarded := storage.ExpectedVersion(ctx); guarded {
		return db.Transaction(ctx, func(tx context.Context) error {
			if _, err := r.readForWrite(tx, d, id); err != nil {
				return err
			}
			return r.deleteEntry(tx, d, id)
		})
	}
	return r.deleteEntry(ctx, d, id)
}

func (r *Entries) deleteEntry(ctx context.Context, d sqlDialect, id string) error {
	res, err := db.Exec(ctx, "delete from "+d.q(Table)+" where "+d.q("id")+" = ?", id)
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
	return r.changed(ctx, nil)
}
