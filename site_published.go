package skriveri

import (
	"context"
	"time"

	"go.laravel.com/date"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The public site's part of the service layer: which entries a visitor may
// see. An entry is public when it is published (or has no status) and its
// date, if it has one, is not in the future. A dated entry with a future
// date is scheduled: it appears on its own once its date passes, with no
// change to the entry.

// Published returns the entries q selects that the public site shows, and
// how many such entries there are in all, ignoring q's limit and offset.
// q's status is replaced by published, and entries dated in the future are
// left out; q's limit and offset count only the entries that are shown.
// The current time comes from the application's clock in ctx (so a test's
// time travel moves it), or the system clock when ctx carries none.
//
// With a live preview in ctx (see [PreviewParameter]), the previewed entry
// takes the place of its stored version, where that is selected; the list
// keeps its stored order and members.
func (c *CMS) Published(ctx context.Context, q content.EntryQuery) ([]*content.Entry, int, error) {
	entries, total, err := c.published(ctx, q, false)
	if err != nil {
		return nil, 0, err
	}

	return c.overlay(ctx, entries), total, nil
}

// PublishedBySlug returns the entry with the given slug in a collection when
// the public site shows it, and otherwise an error matching
// [storage.ErrNotFound], so a draft or a scheduled entry is as missing as
// one that does not exist. With a live preview in ctx, the previewed entry
// takes the place of its stored version, as in [CMS.Published].
func (c *CMS) PublishedBySlug(ctx context.Context, collection, slug string) (*content.Entry, error) {
	q := content.NewQuery(collection).Where(content.AttrSlug, content.Eq, slug)
	entries, _, err := c.published(ctx, q.WithLimit(1), false)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, &storage.NotFoundError{Kind: "entry", Key: collection + "/" + slug}
	}

	return c.overlay(ctx, entries)[0], nil
}

// published is Published, optionally keeping entries dated in the future.
func (c *CMS) published(ctx context.Context, q content.EntryQuery, includeFuture bool) ([]*content.Entry, int, error) {
	col, err := c.Collection(ctx, q.Collection)
	if err != nil {
		return nil, 0, err
	}
	if col.Tree {
		entries, err := c.publishedAll(ctx, q, includeFuture)
		if err != nil {
			return nil, 0, err
		}
		return q.Paginate(entries), len(entries), nil
	}
	q = q.WithStatus(content.StatusPublished)
	all := q.WithLimit(0).WithOffset(0)
	now := clockNow(ctx)
	if !includeFuture {
		// Scheduled entries are few, so read them first and leave them out
		// of the query by ID: the store then pages the query itself rather
		// than the whole collection being read to drop a handful.
		scheduled, err := c.Entries(ctx, all.Where(content.AttrDate, content.Gt, now).WithLimit(maxExcludedScheduled+1))
		if err != nil {
			return nil, 0, err
		}
		excluded, ok := excludeEntries(all, scheduled)
		if !ok {
			entries, err := c.Entries(ctx, all)
			if err != nil {
				return nil, 0, err
			}
			entries = visibleOnly(ctx, entries, now)

			return q.Paginate(entries), len(entries), nil
		}
		for _, e := range scheduled {
			public(ctx, e, now, false) // sets a static page's expiry
		}
		all = excluded
		q = excluded.WithLimit(q.Limit).WithOffset(q.Offset)
	}
	total, err := c.CountEntries(ctx, all)
	if err != nil {
		return nil, 0, err
	}
	entries, err := c.Entries(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	if !includeFuture {
		// An entry saved since the scheduled ones were read must not slip
		// through.
		entries = visibleOnly(ctx, entries, now)
	}

	return entries, total, nil
}

// maxExcludedScheduled is how many scheduled entries [CMS.Published] leaves
// out of a query by ID. With more, it reads the collection whole and filters
// it, so a query never carries an unbounded number of conditions.
const maxExcludedScheduled = 200

// excludeEntries returns q with a condition that leaves out each of the
// entries, and false when that cannot be done: there are more than
// [maxExcludedScheduled] of them, or one has no ID.
func excludeEntries(q content.EntryQuery, entries []*content.Entry) (content.EntryQuery, bool) {
	if len(entries) > maxExcludedScheduled {
		return q, false
	}
	for _, e := range entries {
		if e.ID == "" {
			return q, false
		}
		q = q.Where(content.AttrID, content.Ne, e.ID)
	}

	return q, true
}

// publishedAll returns every entry q selects that the public site shows,
// ignoring q's limit and offset, in one read of the store: the entries it
// holds with q's conditions and status published, passed through the same
// checks as [CMS.Published] (the actor's view ability, the site scope), and
// then through the same visibility test as [CMS.Published], which leaves out
// entries dated in the future unless includeFuture is set. A caller that
// walks every entry, such as the scan of a term's page, uses it instead of
// paging through published, which reads a scheduled collection whole on
// each call.
func (c *CMS) publishedAll(ctx context.Context, q content.EntryQuery, includeFuture bool) ([]*content.Entry, error) {
	now := clockNow(ctx)
	entries, err := c.Entries(ctx, q.WithStatus(content.StatusPublished).WithLimit(0).WithOffset(0))
	if err != nil {
		return nil, err
	}
	if !includeFuture {
		entries = visibleOnly(ctx, entries, now)
	}
	col, err := c.Collection(ctx, q.Collection)
	if err != nil {
		return nil, err
	}
	if col.Tree {
		return c.visiblePages(ctx, entries, includeFuture)
	}
	return entries, nil
}

// visibleOnly returns the entries that are published and not dated after
// now, keeping their order.
func visibleOnly(ctx context.Context, entries []*content.Entry, now time.Time) []*content.Entry {
	out := entries[:0:0]
	for _, e := range entries {
		if public(ctx, e, now, false) {
			out = append(out, e)
		}
	}

	return out
}

// public reports whether the public site shows e at now.
func public(ctx context.Context, e *content.Entry, now time.Time, includeFuture bool) bool {
	if e == nil || e.Status != "" && e.Status != content.StatusPublished {
		return false
	}

	if !includeFuture && !e.Date.IsZero() && e.Date.After(now) {
		expireStaticAt(ctx, e.Date)
		return false
	}
	return true
}

// clockNow returns the time on the application's clock in ctx, or the
// system's time when ctx carries no application, as a plain context in a
// program that uses the CMS outside Laravel does not.
func clockNow(ctx context.Context) (now time.Time) {
	defer func() {
		if recover() != nil {
			now = time.Now()
		}
	}()

	return date.Now(ctx)
}
