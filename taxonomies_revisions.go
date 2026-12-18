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
// false. The history is taken before the change. A working copy of the
// entry that was current with it gets the same rewrite and is rebased on
// the rewritten entry, so it can still be published or run on schedule.
func (c *CMS) saveTermRewrite(ctx context.Context, s storage.Store, id string, change func(*content.Entry) bool) (bool, error) {
	repo := s.Entries()
	e, err := repo.Find(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	base := EntryVersion(e)
	writeCtx := WithExpectedVersion(ctx, base)
	h := c.entryHistory(ctx, s, e)
	if !change(e) {
		return false, nil
	}
	// change may call extensions, so it runs before the lock. From the
	// save to the rebase no other live write may land, or the entry read
	// back, and so the copy's new base, could hold an edit the copy lacks.
	c.entryMu.Lock()
	defer c.entryMu.Unlock()
	if err := requireVersioning(writeCtx, repo); err != nil {
		return false, err
	}
	if err := repo.Save(writeCtx, e); err != nil {
		return false, err
	}
	saved, err := s.Entries().Find(ctx, e.ID)
	if err != nil {
		saved = e
	}
	if h != nil {
		h.recordEntry(ctx, saved)
	}
	if err := c.rebaseWorkingCopy(ctx, s, base, saved, change); err != nil {
		return true, fmt.Errorf("skriveri: rewrote entry %q in collection %q, but could not update its working copy: %w", saved.Slug, saved.Collection, err)
	}

	return true, nil
}

// rebaseWorkingCopy applies change to the working copy of saved, if it has
// one that was based on the entry's version base, and bases it on saved.
// A copy already stale before the rewrite is left for its editor to
// discard, as any copy of a changed entry is. The caller holds entryMu, so
// saved is the entry the rewrite wrote and no other live write lands
// before the copy is rebased on it; the copy is saved against the version
// read.
func (c *CMS) rebaseWorkingCopy(ctx context.Context, s storage.Store, base string, saved *content.Entry, change func(*content.Entry) bool) error {
	r, ok := s.Entries().(storage.WorkingCopyRepository)
	if !ok {
		return nil
	}
	w, err := r.FindWorkingCopy(ctx, saved.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if w.Entry == nil || w.Base == "" || w.Base != base {
		return nil
	}
	// The rewrite sees the copy's values under the live entry's identity,
	// which the caller has already checked, so a check change makes stays
	// about the live entry. The copy is rebased whether or not it still
	// held the reference: only that reference changed in the live entry.
	tmp := saved.Clone()
	tmp.Data = w.Entry.Data
	change(tmp)
	w.Entry.Data = tmp.Data
	w.Entry.CreatedAt, w.Entry.UpdatedAt = saved.CreatedAt, saved.UpdatedAt
	w.Base = c.WorkingCopyBase(saved)
	expected := w.Version
	w.Version = content.NewID()

	return r.SaveWorkingCopy(ctx, w, expected)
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
