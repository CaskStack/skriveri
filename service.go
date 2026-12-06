package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The service layer. The control panel, the console commands, and agent
// tools all read and write content through these methods, so a rule added
// here holds for every one of them.

// ErrExists is matched by the error [CMS.CreateCollection] returns when the
// collection or its blueprint already exists.
var ErrExists = errors.New("skriveri: already exists")

// existsError is an error matching [ErrExists] whose message says which
// collection or blueprint exists and what to do, without repeating
// ErrExists's own message.
type existsError struct{ message string }

func (e *existsError) Error() string        { return e.message }
func (e *existsError) Is(target error) bool { return target == ErrExists }

// Collections returns every collection, sorted by handle.
func (c *CMS) Collections(ctx context.Context) ([]*content.Collection, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Collections().All(ctx)
}

// Collection returns the collection with the given handle, or an error
// matching [storage.ErrNotFound].
func (c *CMS) Collection(ctx context.Context, handle string) (*content.Collection, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Collections().Find(ctx, handle)
}

// Blueprint returns the blueprint of the collection with the given handle.
// A collection whose blueprint does not exist gets an empty blueprint with
// that handle, so its entries can hold no data; [CMS.Problems] reports it.
func (c *CMS) Blueprint(ctx context.Context, collection string) (*content.Blueprint, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	col, err := s.Collections().Find(ctx, collection)
	if err != nil {
		return nil, err
	}

	return blueprintOf(ctx, s, col)
}

func blueprintOf(ctx context.Context, s storage.Store, col *content.Collection) (*content.Blueprint, error) {
	bp, err := s.Blueprints().Find(ctx, col.BlueprintHandle())
	if errors.Is(err, storage.ErrNotFound) {
		return &content.Blueprint{Handle: col.BlueprintHandle()}, nil
	}

	return bp, err
}

// Schema returns the JSON Schema (draft 2020-12) of an entry's data in the
// collection with the given handle, so an agent can learn what an entry
// must contain before it writes one.
func (c *CMS) Schema(ctx context.Context, collection string) (map[string]any, error) {
	col, err := c.Collection(ctx, collection)
	if err != nil {
		return nil, err
	}
	bp, err := c.Blueprint(ctx, collection)
	if err != nil {
		return nil, err
	}
	schema := bp.JSONSchema(c.types)
	if _, ok := schema["title"]; !ok {
		schema["title"] = collectionTitle(col)
	}

	return schema, nil
}

// DefaultQuery returns a query for the collection's entries in its default
// order: the collection's sort, or for a dated collection without one,
// newest first.
func (c *CMS) DefaultQuery(ctx context.Context, collection string) (content.EntryQuery, error) {
	col, err := c.Collection(ctx, collection)
	if err != nil {
		return content.EntryQuery{}, err
	}

	return defaultQuery(col), nil
}

func defaultQuery(col *content.Collection) content.EntryQuery {
	q := col.Query()
	if len(q.Orders) == 0 && col.Dated {
		q = q.OrderBy(content.AttrDate, content.Desc)
	}

	return q
}

// Entries returns the entries a query selects.
func (c *CMS) Entries(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Entries().Query(ctx, q)
}

// CountEntries returns how many entries a query matches, ignoring its limit
// and offset.
func (c *CMS) CountEntries(ctx context.Context, q content.EntryQuery) (int, error) {
	s, err := c.Store()
	if err != nil {
		return 0, err
	}

	return s.Entries().Count(ctx, q)
}

// SearchEntries returns the page of entries that q selects whose title (the
// "title" data field) or slug contains text, ignoring case, and how many
// entries match in all. An empty text matches every entry.
//
// The query language only has a case-sensitive contains, so a search reads
// every entry q matches and filters them in memory. That is fine for
// collections of thousands of entries; a later version can push it down to
// the store.
func (c *CMS) SearchEntries(ctx context.Context, q content.EntryQuery, text string) ([]*content.Entry, int, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		total, err := c.CountEntries(ctx, q)
		if err != nil {
			return nil, 0, err
		}
		entries, err := c.Entries(ctx, q)

		return entries, total, err
	}
	all, err := c.Entries(ctx, q.WithLimit(0).WithOffset(0))
	if err != nil {
		return nil, 0, err
	}
	var found []*content.Entry
	for _, e := range all {
		if strings.Contains(strings.ToLower(entryTitle(e)), text) || strings.Contains(e.Slug, text) {
			found = append(found, e)
		}
	}
	total := len(found)
	found = found[min(q.Offset, total):]
	if q.Limit > 0 && len(found) > q.Limit {
		found = found[:q.Limit]
	}

	return found, total, nil
}

// Entry returns the entry with the given ID, or an error matching
// [storage.ErrNotFound].
func (c *CMS) Entry(ctx context.Context, id string) (*content.Entry, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Entries().Find(ctx, id)
}

// EntryBySlug returns the entry with the given slug in a collection, or an
// error matching [storage.ErrNotFound].
func (c *CMS) EntryBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Entries().FindBySlug(ctx, collection, slug)
}

// SaveEntry checks an entry and stores it, creating it when its ID is
// empty, and returns the entry as stored. e itself is not changed.
//
// It checks the entry's slug, status, and date, and validates and
// normalises its data against the collection's blueprint. Empty values
// (null, "", and empty lists) mean "no value": they are dropped, so a
// required field rejects them and an optional one stores nothing. Every
// problem is returned at once as a *content.ValidationError naming the
// collection, the entry, and the blueprint; attribute problems use the
// attribute's name (slug, status, date, collection) as the field, data
// problems the field's handle. Store errors, such as a
// *storage.SlugTakenError or a *storage.NotFoundError for an unknown
// collection, are returned as they are.
//
// An entry cannot move to another collection: saving an existing ID with a
// different collection is a validation error on "collection".
//
// Creating an entry in a dated collection without a date dates it now, by
// the application's clock in ctx (the system clock when ctx carries no
// application). Updating an entry never gives it a date it does not have.
func (c *CMS) SaveEntry(ctx context.Context, e *content.Entry) (*content.Entry, error) {
	if e == nil {
		return nil, errors.New("skriveri: cannot save a nil entry")
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	col, err := s.Collections().Find(ctx, e.Collection)
	if err != nil {
		return nil, err
	}
	bp, err := blueprintOf(ctx, s, col)
	if err != nil {
		return nil, err
	}
	ent := e.Clone()
	verr := &content.ValidationError{Collection: col.Handle, Entry: cmp.Or(ent.ID, ent.Slug), Blueprint: bp.Handle}
	fail := func(field, rule, message string) {
		verr.Errors = append(verr.Errors, content.FieldError{Field: field, Rule: rule, Message: message})
	}

	creating := true
	if ent.ID != "" && content.ValidID(ent.ID) {
		existing, err := s.Entries().Find(ctx, ent.ID)
		switch {
		case err == nil:
			creating = false
			if existing.Collection != ent.Collection {
				fail(content.AttrCollection, "immutable", fmt.Sprintf("entry %s belongs to collection %q and cannot move to %q; create a new entry instead", ent.ID, existing.Collection, ent.Collection))
			}
		case !errors.Is(err, storage.ErrNotFound):
			return nil, err
		}
	}
	if creating && col.Dated && ent.Date.IsZero() {
		// A new entry of a dated collection is dated now, as the control
		// panel's form is. An update never invents a date.
		ent.Date = clockNow(ctx).UTC().Truncate(time.Second)
	}
	// Data keys are checked against the blueprint below, so check only
	// the entry's own attributes here.
	attrs := ent.Clone()
	attrs.Data = nil
	if err := attrs.Check(); err != nil {
		var attrErr *content.ValidationError
		if !errors.As(err, &attrErr) {
			return nil, err
		}
		verr.Errors = append(verr.Errors, attrErr.Errors...)
	}
	if !ent.Date.IsZero() {
		if y := ent.Date.UTC().Year(); y < 1 || y > 9999 {
			fail(content.AttrDate, "date", fmt.Sprintf("year %d is out of range: use a date from year 1 to 9999, such as \"2024-05-01T14:30:00Z\"", y))
		}
	}
	data, err := bp.Validate(c.types, withoutEmpty(ent.Data))
	if err != nil {
		var dataErr *content.ValidationError
		if !errors.As(err, &dataErr) {
			return nil, err
		}
		verr.Errors = append(verr.Errors, dataErr.Errors...)
	}
	if len(verr.Errors) > 0 {
		return nil, verr
	}

	ent.Data = withoutEmpty(data)
	if err := s.Entries().Save(ctx, ent); err != nil {
		return nil, err
	}

	return s.Entries().Find(ctx, ent.ID)
}

// withoutEmpty returns data without its empty values, as content.IsEmpty
// defines them: nil, "", and empty lists. false and 0 are values.
func withoutEmpty(data map[string]any) map[string]any {
	out := make(map[string]any, len(data))
	for k, v := range data {
		if !content.IsEmpty(v) {
			out[k] = v
		}
	}

	return out
}

// DeleteEntry deletes the entry with the given ID, or returns an error
// matching [storage.ErrNotFound].
func (c *CMS) DeleteEntry(ctx context.Context, id string) error {
	s, err := c.Store()
	if err != nil {
		return err
	}

	return s.Entries().Delete(ctx, id)
}

// CreateCollection creates a collection and its blueprint. It refuses, with
// an error matching [ErrExists], when either already exists, so it never
// overwrites configuration. An invalid definition returns a
// *content.ConfigError.
func (c *CMS) CreateCollection(ctx context.Context, col *content.Collection, bp *content.Blueprint) error {
	if col == nil || bp == nil {
		return errors.New("skriveri: CreateCollection needs a collection and a blueprint")
	}
	if col.BlueprintHandle() != bp.Handle {
		return fmt.Errorf("skriveri: collection %q uses blueprint %q, not %q", col.Handle, col.BlueprintHandle(), bp.Handle)
	}
	if err := col.Check(); err != nil {
		return err
	}
	if err := bp.Check(c.types); err != nil {
		return err
	}
	s, err := c.Store()
	if err != nil {
		return err
	}
	if _, err := s.Collections().Find(ctx, col.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: collection %q already exists: choose another handle", col.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if _, err := s.Blueprints().Find(ctx, bp.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: blueprint %q already exists: choose another handle, or create the collection by hand with blueprint: %s", bp.Handle, bp.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		return err
	}

	return s.Collections().Save(ctx, col)
}

// entryTitle returns the entry's "title" data field, or its slug when it
// has none.
func entryTitle(e *content.Entry) string {
	if t, ok := e.Data["title"].(string); ok && strings.TrimSpace(t) != "" {
		return t
	}

	return e.Slug
}

// collectionTitle returns the collection's title, or its handle made
// readable when it has none.
func collectionTitle(col *content.Collection) string {
	if col.Title != "" {
		return col.Title
	}

	return titleize(col.Handle)
}

// titleize turns a handle such as "blog_posts" into "Blog posts".
func titleize(handle string) string {
	s := strings.NewReplacer("_", " ", "-", " ").Replace(handle)
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}
