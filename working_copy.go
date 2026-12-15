package skriveri

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// ErrWorkingCopiesUnavailable means the configured entry repository lacks working copy support.
var ErrWorkingCopiesUnavailable = errors.New("skriveri: configure a working copy repository to draft changes")

func (c *CMS) copies() (storage.WorkingCopyRepository, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	r, ok := s.Entries().(storage.WorkingCopyRepository)
	if !ok {
		return nil, ErrWorkingCopiesUnavailable
	}
	return r, nil
}

// WorkingCopyBase fingerprints the live entry, including changes within one clock tick.
func (c *CMS) WorkingCopyBase(e *content.Entry) string {
	if e == nil {
		return ""
	}
	v := e.Clone()
	v.Date, v.CreatedAt, v.UpdatedAt = v.Date.UTC(), v.CreatedAt.UTC(), v.UpdatedAt.UTC()
	v.Data = content.PlainData(v.Data)
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (c *CMS) copyState(ctx context.Context, id string) (*content.Entry, *content.WorkingCopy, error) {
	live, err := c.Entry(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err = c.allowEntries(ctx, content.ActionEdit, live.Collection); err != nil {
		return nil, nil, err
	}
	r, err := c.copies()
	if err != nil {
		return nil, nil, err
	}
	w, err := r.FindWorkingCopy(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		return live, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if w.Entry == nil || w.Entry.ID != id || w.Entry.Site != live.Site || w.Entry.Collection != live.Collection {
		return nil, nil, storage.ErrWorkingCopyConflict
	}
	return live, w, nil
}

// WorkingCopy reads the shared draft for an entry, or nil if there is none.
// A reader needs view and edit access to the live entry and its site.
func (c *CMS) WorkingCopy(ctx context.Context, id string) (*content.WorkingCopy, error) {
	_, w, err := c.copyState(ctx, id)
	return w, err
}

func copyProblem(e *content.Entry, field, rule, message string) error {
	return &content.ValidationError{Collection: e.Collection, Entry: e.ID, Errors: []content.FieldError{{Field: field, Rule: rule, Message: message}}}
}

// SaveWorkingCopy saves changes without touching the published entry. Pass
// WorkingCopyBase(live) for a first draft, then the returned Version on edits.
// An empty version only creates. A zero publishAt leaves the draft unscheduled.
func (c *CMS) SaveWorkingCopy(ctx context.Context, e *content.Entry, version string, publishAt time.Time) (*content.WorkingCopy, error) {
	if e == nil {
		return nil, errors.New("skriveri: provide an existing entry to draft")
	}
	c.entryMu.Lock()
	defer c.entryMu.Unlock()
	live, old, err := c.copyState(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	base := c.WorkingCopyBase(live)
	if base == "" || (old == nil && version != "" && version != base) || (old != nil && (version != old.Version || old.Base != base)) {
		return nil, storage.ErrWorkingCopyConflict
	}
	if old == nil {
		version = ""
	}
	if live.Status != content.StatusPublished || e.Status != content.StatusPublished {
		return nil, copyProblem(live, "status", "published", "Use a published entry for a working copy.")
	}
	now := clockNow(ctx)
	if e.Date.After(now) {
		return nil, copyProblem(live, "date", "future", "Use the publication schedule instead of a future entry date.")
	}
	if !publishAt.IsZero() || (old != nil && !old.PublishAt.IsZero()) {
		if err = c.allowEntries(ctx, content.ActionPublish, live.Collection); err != nil {
			return nil, err
		}
	}
	if !publishAt.IsZero() {
		publishAt = publishAt.UTC().Truncate(time.Second)
		if !publishAt.After(now) || publishAt.Year() > 9999 {
			return nil, copyProblem(live, "publish_at", "future", "Choose a future publication time.")
		}
	}
	_, draft, err := c.checkEntry(ctx, e, nil)
	if err != nil {
		return nil, err
	}
	draft.CreatedAt, draft.UpdatedAt = live.CreatedAt, live.UpdatedAt
	actor, _ := ActorFrom(ctx)
	w := &content.WorkingCopy{Entry: draft, Base: base, Version: content.NewID(), PublishAt: publishAt, ActorID: actor.ID, ActorName: actor.Name, ActorEmail: actor.Email}
	r, err := c.copies()
	if err != nil {
		return nil, err
	}
	if err = r.SaveWorkingCopy(ctx, w, version); err != nil {
		return nil, err
	}
	return w, nil
}

// DiscardWorkingCopy removes a specific draft and its schedule, even if the live entry changed.
func (c *CMS) DiscardWorkingCopy(ctx context.Context, id, version string) error {
	c.entryMu.Lock()
	defer c.entryMu.Unlock()
	_, w, err := c.copyState(ctx, id)
	if err != nil {
		return err
	}
	if w == nil || w.Version != version {
		return storage.ErrWorkingCopyConflict
	}
	r, err := c.copies()
	if err != nil {
		return err
	}
	if !w.PublishAt.IsZero() {
		if err := c.allowEntries(ctx, content.ActionPublish, w.Entry.Collection); err != nil {
			return err
		}
	}
	return r.DeleteWorkingCopy(ctx, id, version)
}

// PublishWorkingCopy promotes the selected draft now, rechecking its base,
// site, permissions and blueprint. Failed checks leave the draft intact.
func (c *CMS) PublishWorkingCopy(ctx context.Context, id, version string) (*content.Entry, error) {
	c.entryMu.Lock()
	defer c.entryMu.Unlock()
	_, w, err := c.copyState(ctx, id)
	if err != nil {
		return nil, err
	}
	if w == nil || w.Version != version {
		return nil, storage.ErrWorkingCopyConflict
	}
	r, err := c.copies()
	if err != nil {
		return nil, err
	}
	var saved *content.Entry
	err = r.CommitWorkingCopy(ctx, id, version, func(tx context.Context) error {
		live, err := c.Entry(tx, id)
		if err != nil {
			return err
		}
		if w.Base == "" || c.WorkingCopyBase(live) != w.Base || live.Status != content.StatusPublished || w.Entry.Status != content.StatusPublished || w.Entry.Date.After(clockNow(tx)) {
			return storage.ErrWorkingCopyConflict
		}
		saved, _, err = c.writeEntry(tx, w.Entry)
		return err
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// PublishDue processes scheduled updates independently. It returns the count
// published and reports any remaining failures without dropping those drafts.
func (c *CMS) PublishDue(ctx context.Context) (int, error) {
	r, err := c.copies()
	if err != nil {
		return 0, err
	}
	now := clockNow(ctx)
	due, err := r.DueWorkingCopies(ctx, now)
	if err != nil {
		return 0, err
	}
	var failures []error
	count := 0
	for _, w := range due {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		if w.PublishAt.IsZero() || w.PublishAt.After(now) {
			continue
		}
		job := c.siteContext(ctx, w.Entry.Site)
		if _, ok := ActorFrom(ctx); !ok && w.ActorID != "" {
			job = WithActor(job, Actor{ID: w.ActorID, Name: w.ActorName, Email: w.ActorEmail})
		}
		if _, err := c.PublishWorkingCopy(job, w.Entry.ID, w.Version); err != nil {
			failures = append(failures, fmt.Errorf("skriveri: scheduled update for %s failed: %w", w.Entry.ID, err))
			continue
		}
		count++
	}
	return count, errors.Join(failures...)
}
