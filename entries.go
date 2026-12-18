package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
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

// Collections returns every collection, sorted by handle. With an actor in
// ctx, it returns only the collections the actor may view.
func (c *CMS) Collections(ctx context.Context) ([]*content.Collection, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return nil, err
	}
	viewable := make([]*content.Collection, 0, len(cols))
	for _, col := range cols {
		ok, err := c.allowed(ctx, EntryAbility(content.ActionView, col.Handle))
		if err != nil {
			return nil, err
		}
		if ok {
			viewable = append(viewable, col)
		}
	}

	return viewable, nil
}

// Collection returns the collection with the given handle, or an error
// matching [storage.ErrNotFound]. An actor in ctx needs view on it.
func (c *CMS) Collection(ctx context.Context, handle string) (*content.Collection, error) {
	if err := c.allowEntries(ctx, content.ActionView, handle); err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Collections().Find(ctx, handle)
}

// Blueprint returns the blueprint of the collection with the given handle.
// A collection whose blueprint does not exist gets an empty blueprint with
// that handle, so its entries can hold no data; [CMS.Problems] reports it.
// An actor in ctx needs view on the collection.
func (c *CMS) Blueprint(ctx context.Context, collection string) (*content.Blueprint, error) {
	if err := c.allowEntries(ctx, content.ActionView, collection); err != nil {
		return nil, err
	}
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

// Entries returns the entries a query selects. An actor in ctx needs view
// on the collection. A query without a site selects the entries of the
// site ctx works in, which without a [SiteScoper] is the default site; one
// with [content.AllSites] selects every site's.
func (c *CMS) Entries(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
	if err := c.allowEntries(ctx, content.ActionView, q.Collection); err != nil {
		return nil, err
	}
	q, err := c.scopeQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Entries().Query(ctx, q)
}

// CountEntries returns how many entries a query matches, ignoring its limit
// and offset, in its site as [CMS.Entries] chooses it.
func (c *CMS) CountEntries(ctx context.Context, q content.EntryQuery) (int, error) {
	if err := c.allowEntries(ctx, content.ActionView, q.Collection); err != nil {
		return 0, err
	}
	q, err := c.scopeQuery(ctx, q)
	if err != nil {
		return 0, err
	}
	s, err := c.Store()
	if err != nil {
		return 0, err
	}

	return s.Entries().Count(ctx, q)
}

// SearchEntries returns the page of entries that q selects that match
// text, ignoring case, and how many entries match in all. An empty text
// matches every entry. A condition on a field the collection does not have,
// or with a value of the wrong kind for it, is a *[content.QueryError]
// rather than an empty result ([content.EntryQuery.CheckBlueprint]).
//
// It is for editors and agents (the control panel's list, the console, and
// the MCP server), so it looks wherever the editor wrote text: the slug
// and the title, and every group, grid, and replicator field of the
// collection's blueprint, at any depth, including the text of sets hidden
// from the site. The public site must not use it: a query that does not
// set [content.EntryQuery.SearchHidden] leaves hidden text out.
//
// With FullText enabled, every word must occur in the selected fields,
// which also include top-level text, textarea and Markdown values.
// The search is part of the query ([content.EntryQuery.WithSearch]), so the
// store filters, counts, and pages it: a search reads only the page it
// returns.
func (c *CMS) SearchEntries(ctx context.Context, q content.EntryQuery, text string) ([]*content.Entry, int, error) {
	fields := content.DefaultSearchFields()
	if q.Collection != "" && (len(q.Conditions) > 0 || strings.TrimSpace(text) != "") {
		bp, err := c.Blueprint(ctx, q.Collection)
		if err != nil {
			return nil, 0, err
		}
		if err := q.CheckBlueprint(bp); err != nil {
			return nil, 0, err
		}
		for _, f := range bp.Fields {
			if strings.TrimSpace(text) == "" {
				break
			}
			_, compound := c.types.Compound(f.Type)
			prose := q.FullText && (f.Type == "text" || f.Type == "textarea" || f.Type == "markdown")
			if (compound || prose) && !slices.Contains(fields, f.Handle) {
				fields = append(fields, f.Handle)
			}
		}
	}
	q = q.WithSearch(text, fields...).WithSearchHidden(true)
	total, err := c.CountEntries(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	entries, err := c.Entries(ctx, q)

	return entries, total, err
}

// Entry returns the entry with the given ID, in whichever site it is, or
// an error matching [storage.ErrNotFound]. An actor in ctx needs view on
// its collection, and the [SiteScoper] must let it work in the entry's
// site.
func (c *CMS) Entry(ctx context.Context, id string) (*content.Entry, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	e, err := s.Entries().Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := c.allowEntries(ctx, content.ActionView, e.Collection); err != nil {
		return nil, err
	}
	if err := c.checkSite(ctx, e.Site); err != nil {
		return nil, err
	}

	return e, nil
}

// MaxEntryLookups is the most IDs [CMS.LookupEntries] takes at once.
const MaxEntryLookups = 100

// LookupEntries returns the entries of a collection with the given IDs,
// keyed by ID, for showing entries that a relationship field already
// links to. An ID with no entry in the collection maps to nil: one that
// was deleted, belongs to another collection or a site ctx may not work
// in, or is not an entry ID at all. Entries of every site are looked up,
// since a relationship may link to any. An unknown collection is an error
// matching [storage.ErrNotFound],
// more than [MaxEntryLookups] IDs an error, and an actor in ctx needs view
// on the collection.
func (c *CMS) LookupEntries(ctx context.Context, collection string, ids []string) (map[string]*content.Entry, error) {
	if len(ids) > MaxEntryLookups {
		return nil, fmt.Errorf("skriveri: looking up %d entries of collection %q: ask for at most %d at once", len(ids), collection, MaxEntryLookups)
	}
	if _, err := c.Collection(ctx, collection); err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	out := make(map[string]*content.Entry, len(ids))
	for _, id := range ids {
		if _, seen := out[id]; seen {
			continue
		}
		out[id] = nil
		if !content.ValidID(id) {
			continue
		}
		e, err := s.Entries().Find(ctx, id)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if e.Collection == collection && c.checkSite(ctx, e.Site) == nil {
			out[id] = e
		}
	}

	return out, nil
}

// EntryBySlug returns the entry with the given slug in a collection, in
// the site ctx works in, or an error matching [storage.ErrNotFound]. An
// actor in ctx needs view on the collection.
func (c *CMS) EntryBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	if err := c.allowEntries(ctx, content.ActionView, collection); err != nil {
		return nil, err
	}
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Entries().FindBySlugInSite(ctx, collection, site, slug)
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
// Direct replacements are unconditional unless ctx carries a version
// from [WithExpectedVersion]. Capture [EntryVersion] before editing.
//
// An entry cannot move to another collection: saving an existing ID with a
// different collection is a validation error on "collection".
//
// The [EntryChecker] extensions check the entry first, and may put a new
// entry in a site; without one, it is saved in the Site it has. An entry
// keeps its site and its origin: an update never changes them.
//
// Creating an entry in a dated collection without a date dates it now, by
// the application's clock in ctx (the system clock when ctx carries no
// application). Updating an entry never gives it a date it does not have.
//
// An actor in ctx needs create on the collection to create an entry, or
// edit to change one, and publish as well when the entry is published
// before or after the save (a new entry without a status is published).
// So an editor without publish may write and change drafts but not
// publish, unpublish, or change a published entry. The check comes before
// validation: a *ForbiddenError says nothing about the entry's values.
//
// When the collection's revisions are on, a save that changes the entry
// records a revision of it, with the message [WithRevisionMessage] gives;
// see [CMS.Revisions].
func (c *CMS) SaveEntry(ctx context.Context, e *content.Entry) (*content.Entry, error) {
	saved, _, err := c.saveEntry(ctx, e)

	return saved, err
}

// saveEntry saves e as SaveEntry does, and returns the revision it
// recorded, if any.
func (c *CMS) saveEntry(ctx context.Context, e *content.Entry) (*content.Entry, *content.Revision, error) {
	c.entryMu.Lock()
	defer c.entryMu.Unlock()
	return c.writeEntry(ctx, e)
}

// writeEntry requires entryMu, including when publishing a working copy.
func (c *CMS) writeEntry(ctx context.Context, e *content.Entry) (*content.Entry, *content.Revision, error) {
	// Only the repository mutation consumes this precondition. Hooks and
	// revision recording may perform unrelated writes.
	writeCtx := ctx
	ctx = storage.WithoutExpectedVersion(ctx)
	if err := c.allowSave(ctx, e); err != nil {
		return nil, nil, err
	}
	s, ent, err := c.checkEntry(ctx, e, nil)
	if err != nil {
		return nil, nil, err
	}
	history := c.entryHistory(ctx, s, ent)
	repo := s.Entries()
	if err := requireVersioning(writeCtx, repo); err != nil {
		return nil, nil, err
	}
	if err := repo.Save(writeCtx, ent); err != nil {
		return nil, nil, err
	}
	saved, err := s.Entries().Find(ctx, ent.ID)
	if err != nil {
		return nil, nil, err
	}

	return saved, history.recordEntry(ctx, saved), nil
}

// ValidateEntry checks an entry exactly as [CMS.SaveEntry] does, without
// storing it, and returns every problem at once as a
// *content.ValidationError, or nil when SaveEntry would accept the entry.
//
// problems are what the caller found wrong while reading its own input,
// such as a date it could not parse, which it then left out of e. They are
// listed with the entry's attribute problems, before the data's, so a
// caller that cannot build the whole entry still reports everything that
// is wrong with it in one error, naming the collection, the entry, and the
// blueprint. Store errors are returned as SaveEntry returns them, and an
// actor in ctx needs the permissions SaveEntry needs.
func (c *CMS) ValidateEntry(ctx context.Context, e *content.Entry, problems ...content.FieldError) error {
	if err := c.allowSave(ctx, e); err != nil {
		return err
	}
	_, _, err := c.checkEntry(ctx, e, problems)

	return err
}

// checkEntry validates and normalises a copy of e for saving, with the
// caller's own problems added to those it finds, and returns the store and
// the copy.
func (c *CMS) checkEntry(ctx context.Context, e *content.Entry, problems []content.FieldError) (storage.Store, *content.Entry, error) {
	if e == nil {
		return nil, nil, errors.New("skriveri: cannot save a nil entry")
	}
	s, err := c.Store()
	if err != nil {
		return nil, nil, err
	}
	col, err := s.Collections().Find(ctx, e.Collection)
	if err != nil {
		return nil, nil, err
	}
	bp, err := blueprintOf(ctx, s, col)
	if err != nil {
		return nil, nil, err
	}
	ent := e.Clone()
	verr := &content.ValidationError{Collection: col.Handle, Entry: cmp.Or(ent.ID, ent.Slug), Blueprint: bp.Handle}
	fail := func(field, rule, message string) {
		verr.Errors = append(verr.Errors, content.FieldError{Field: field, Rule: rule, Message: message})
	}

	var previous *content.Entry
	if ent.ID != "" && content.ValidID(ent.ID) {
		existing, err := s.Entries().Find(ctx, ent.ID)
		switch {
		case err == nil:
			previous = existing
			if existing.Collection != ent.Collection {
				fail(content.AttrCollection, "immutable", fmt.Sprintf("entry %s belongs to collection %q and cannot move to %q; create a new entry instead", ent.ID, existing.Collection, ent.Collection))
			}
		case !errors.Is(err, storage.ErrNotFound):
			return nil, nil, err
		}
	}
	creating := previous == nil
	check := &EntryCheck{Collection: col, Entry: ent, Previous: previous}
	for _, h := range hooks[EntryChecker](c) {
		if err := h.CheckEntry(ctx, check); err != nil {
			return nil, nil, err
		}
	}
	ent = check.Entry
	verr.Errors = append(verr.Errors, check.problems...)
	if previous != nil {
		// A save never moves an entry to another site, or changes what it
		// is a translation of.
		ent.Site, ent.Origin = previous.Site, previous.Origin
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
			return nil, nil, err
		}
		verr.Errors = append(verr.Errors, attrErr.Errors...)
	}
	verr.Errors = append(verr.Errors, problems...)
	if !ent.Date.IsZero() {
		if y := ent.Date.UTC().Year(); y < 1 || y > 9999 {
			fail(content.AttrDate, "date", fmt.Sprintf("year %d is out of range: use a date from year 1 to 9999, such as \"2024-05-01T14:30:00Z\"", y))
		} else if !col.Dated && ent.Status == content.StatusPublished && ent.Date.After(clockNow(ctx)) &&
			(previous == nil || previous.Status != content.StatusPublished || !previous.Date.Equal(ent.Date)) {
			// The public site hides a published entry dated in the future,
			// and an undated collection has no way to show the date, so
			// the entry would vanish without a word.
			fail(content.AttrDate, "date", fmt.Sprintf("collection %q is not dated, so a published entry with a future date would be hidden from the public site: leave the date empty, or set \"dated: true\" on the collection", col.Handle))
		}
	}
	// A set of a type the blueprint dropped that the stored entry already
	// holds unchanged does not block the save.
	var held *content.HeldSets
	if previous != nil {
		held = content.HeldSetsOf(c.types, bp.Fields, previous.Data)
	}
	data, err := bp.ValidateKeeping(c.types, withoutEmpty(ent.Data), held)
	if err != nil {
		var dataErr *content.ValidationError
		if !errors.As(err, &dataErr) {
			return nil, nil, err
		}
		verr.Errors = append(verr.Errors, dataErr.Errors...)
	}
	if len(verr.Errors) > 0 {
		return nil, nil, verr
	}
	ent.Data = withoutEmpty(data)

	return s, ent, nil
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
// matching [storage.ErrNotFound]. An actor in ctx needs delete on its
// collection; deleting a published entry needs no publish. When the
// collection's revisions are on, the deletion is recorded as a revision
// that keeps the entry's last snapshot, so it can be restored (see
// [CMS.DeletedEntries]).
func (c *CMS) DeleteEntry(ctx context.Context, id string) error {
	c.entryMu.Lock()
	defer c.entryMu.Unlock()
	s, err := c.Store()
	if err != nil {
		return err
	}
	e, err := s.Entries().Find(ctx, id)
	if err != nil {
		return err
	}
	if err := c.allowEntries(ctx, content.ActionDelete, e.Collection); err != nil {
		return err
	}
	if err := c.checkSite(ctx, e.Site); err != nil {
		return err
	}
	writeCtx, err := protectSnapshot(ctx, EntryVersion(e))
	if err != nil {
		return err
	}
	if repo, ok := s.Entries().(storage.WorkingCopyRepository); ok {
		if _, err := repo.FindWorkingCopy(ctx, id); err == nil {
			return fmt.Errorf("%w: discard the working copy of %s before deleting it", storage.ErrWorkingCopyConflict, id)
		} else if !errors.Is(err, storage.ErrNotFound) {
			return err
		}
	}
	if err := requireVersioning(writeCtx, s.Entries()); err != nil {
		return err
	}
	if err := c.deletePageEntry(writeCtx, s, e); err != nil {
		return err
	}
	c.recordDeletion(storage.WithoutExpectedVersion(ctx), s, e)

	return nil
}

// CreateCollection creates a collection and its blueprint. It refuses, with
// an error matching [ErrExists], when either already exists, so it never
// overwrites configuration. An invalid definition, such as a Route that
// does not start with "/", returns a *content.ConfigError. The content
// directory and its subdirectories are created as needed. An actor in ctx
// needs the super permission.
func (c *CMS) CreateCollection(ctx context.Context, col *content.Collection, bp *content.Blueprint) error {
	if err := c.Authorize(ctx, Ability{Action: "create", Kind: AbilityCollections}); err != nil {
		return err
	}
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
	c.structureMu.Lock()
	defer c.structureMu.Unlock()
	s, err := c.Store()
	if err != nil {
		return err
	}
	if _, err := s.Collections().Find(ctx, col.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: collection %q already exists: choose another handle", col.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err := blueprintAvailable(ctx, s.Blueprints(), bp.Handle); errors.Is(err, errBlueprintTaken) {
		return &existsError{fmt.Sprintf("skriveri: blueprint %q already exists: choose another handle, or create the collection by hand with blueprint: %s", bp.Handle, bp.Handle)}
	} else if err != nil {
		return err
	}
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		return err
	}
	if err := s.Collections().Save(ctx, col); err != nil {
		// Leave no blueprint behind that nothing uses.
		if delErr := s.Blueprints().Delete(ctx, bp.Handle); delErr != nil {
			return errors.Join(err, fmt.Errorf("skriveri: could not remove blueprint %q again: %w", bp.Handle, delErr))
		}

		return err
	}

	return nil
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
	return Titleize(handle)
}

// Titleize makes a title from a handle, as the make commands do for a
// new collection or global set: "blog_posts" becomes "Blog posts".
func Titleize(handle string) string {
	s := strings.NewReplacer("_", " ", "-", " ").Replace(handle)
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}
