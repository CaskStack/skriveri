package skriveri

import (
	"context"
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

// saveTermRewrite saves an entry whose terms a rename or delete changed,
// and records its revision where its collection has revisions on. The
// history is taken before the change, so mutate is called after it.
func (c *CMS) saveTermRewrite(ctx context.Context, s storage.Store, e *content.Entry, mutate func()) error {
	h := c.entryHistory(ctx, s, e)
	mutate()
	if err := s.Entries().Save(ctx, e); err != nil {
		return err
	}
	if h != nil {
		saved, err := s.Entries().Find(ctx, e.ID)
		if err != nil {
			saved = e
		}
		h.recordEntry(ctx, saved)
	}

	return nil
}

// saveGlobalTermRewrite saves a global set's values whose terms a rename
// or delete changed, and records their revision where the set has
// revisions on. As with saveTermRewrite, mutate makes the change once the
// history has the values before it.
func (c *CMS) saveGlobalTermRewrite(ctx context.Context, s storage.Store, values *content.GlobalValues, mutate func()) error {
	h := c.globalHistory(ctx, s, values.Handle)
	mutate()
	if err := s.Globals().Save(ctx, values); err != nil {
		return err
	}
	h.recordGlobal(ctx, &Global{Data: values.Data})

	return nil
}
