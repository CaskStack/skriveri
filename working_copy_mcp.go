package skriveri

import (
	"context"
	"errors"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
	"github.com/caskstack/skriveri/storage"
)

var _ mcp.WorkingCopyService = mcpService{}

// WorkingCopyJSON reads the same snapshot and version as the console.
func (s mcpService) WorkingCopyJSON(ctx context.Context, id string) (map[string]any, error) {
	return s.workingCopyForAgent(ctx, id, nil)
}

// SaveWorkingCopyJSON applies the console's partial update format.
func (s mcpService) SaveWorkingCopyJSON(ctx context.Context, change mcp.WorkingCopyChange) (map[string]any, error) {
	out, err := s.workingCopyForAgent(ctx, change.ID, &change)
	var usage *commandError
	if errors.As(err, &usage) {
		return nil, &mcp.Error{Code: usage.code, Message: usage.message, Details: usage.details}
	}
	return out, err
}

// Build edits from the last saved proposal, falling back to the live entry
// only for a first save. The service checks the supplied version again at
// write time. Never return the scheduler's stored actor information.
func (c *CMS) workingCopyForAgent(ctx context.Context, id string, change *mcp.WorkingCopyChange) (map[string]any, error) {
	live, w, err := c.copyState(ctx, id)
	if err != nil {
		return nil, err
	}
	base := c.WorkingCopyBase(live)
	exists := w != nil
	if !exists {
		w = &content.WorkingCopy{Entry: live, Base: base, Version: base}
	}
	if change != nil {
		if change.Version != w.Version {
			return nil, storage.ErrWorkingCopyConflict
		}
		if err := applyWorkingCopyChange(w, *change); err != nil {
			return nil, err
		}
		w, err = c.SaveWorkingCopy(ctx, w.Entry, change.Version, w.PublishAt)
		if err != nil {
			return nil, err
		}
		exists = true
	}
	entry, err := c.EntryJSON(ctx, w.Entry)
	if err != nil {
		return nil, err
	}
	return map[string]any{"entry": entry, "exists": exists, "version": w.Version, "publish_at": timeOrNull(w.PublishAt), "stale": w.Base != base}, nil
}

func applyWorkingCopyChange(w *content.WorkingCopy, change mcp.WorkingCopyChange) error {
	if change.PublishAt == "" && !w.PublishAt.IsZero() {
		return usageError("publish_at", "skriveri: this copy is scheduled. Give the publication time again or use none to cancel it")
	}
	if change.Slug == "" && change.Date == "" && change.PublishAt == "" && len(change.Data) == 0 {
		return usageError("data", "skriveri: supply field values, a slug, an entry date or a publication time")
	}
	if change.PublishAt == "none" {
		w.PublishAt = time.Time{}
	} else if change.PublishAt != "" {
		at, err := time.Parse(time.RFC3339, change.PublishAt)
		if err != nil || at.IsZero() {
			return usageError("publish_at", "skriveri: give a future RFC 3339 time such as 2030-04-01T12:00:00Z or none to cancel")
		}
		w.PublishAt = at
	}
	if change.Date == "none" {
		w.Entry.Date = time.Time{}
	} else if change.Date != "" {
		d, err := parsePreviewDate(change.Date)
		if err != nil {
			return err
		}
		w.Entry.Date = d
	}
	if change.Slug != "" {
		w.Entry.Slug = change.Slug
	}
	if w.Entry.Data == nil {
		w.Entry.Data = map[string]any{}
	}
	for key, value := range change.Data {
		if value == nil {
			delete(w.Entry.Data, key)
		} else {
			w.Entry.Data[key] = value
		}
	}
	return nil
}
