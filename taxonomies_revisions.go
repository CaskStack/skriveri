package skriveri

import (
	"context"
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// termChange returns the context the entries and global sets that a term
// rename or delete rewrites are recorded with: an automatic message saying
// what happened to the term, followed by the message ctx carries, if any.
// The author stays ctx's.
func termChange(ctx context.Context, from, to string) context.Context {
	msg := fmt.Sprintf("Term %q renamed to %q", from, to)
	if to == "" {
		msg = fmt.Sprintf("Term %q removed", from)
	}
	if why := revisionMessage(ctx); why != "" {
		msg += ": " + why
	}

	return WithRevisionMessage(ctx, msg)
}

// saveTermRewrite rewrites an entry whose terms a rename or delete changes,
// and records its revision where its collection has revisions on. It reads
// the entry again just before changing it, so an edit made since the entry
// was found is kept, and change gets that fresh copy: it applies the
// rewrite and reports whether the copy still held the term. An entry that
// no longer holds it, or no longer exists, is left alone, and the result is
// false. The history is taken before the change.
func (c *CMS) saveTermRewrite(ctx context.Context, s storage.Store, id string, change func(*content.Entry) bool) (bool, error) {
	repo := s.Entries()
	e, err := repo.Find(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	writeCtx := WithExpectedVersion(ctx, EntryVersion(e))
	h := c.entryHistory(ctx, s, e)
	if !change(e) {
		return false, nil
	}
	if err := requireVersioning(writeCtx, repo); err != nil {
		return false, err
	}
	if err := repo.Save(writeCtx, e); err != nil {
		return false, err
	}
	if h != nil {
		saved, err := s.Entries().Find(ctx, e.ID)
		if err != nil {
			saved = e
		}
		h.recordEntry(ctx, saved)
	}

	return true, nil
}

// saveGlobalTermRewrite rewrites a global set's values whose terms a rename
// or delete changes, and records their revision where the set has
// revisions on. As with saveTermRewrite, it reads the values again just
// before changing them, and change reports whether that copy still held
// the term.
func (c *CMS) saveGlobalTermRewrite(ctx context.Context, s storage.Store, handle, site string, change func(*content.GlobalValues) bool) (bool, error) {
	repo := s.Globals()
	values, err := repo.FindInSite(ctx, handle, site)
	if errors.Is(err, storage.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	writeCtx := WithExpectedVersion(ctx, storage.GlobalVersion(values))
	h := c.globalHistory(ctx, s, handle, site)
	if !change(values) {
		return false, nil
	}
	if err := requireVersioning(writeCtx, repo); err != nil {
		return false, err
	}
	if err := repo.Save(writeCtx, values); err != nil {
		return false, err
	}
	h.recordGlobal(ctx, values.Data)

	return true, nil
}
