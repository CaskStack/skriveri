package skriveri

import (
	"errors"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// panelWorkingCopy keeps the public entry available for its live URL and
// supplies the draft's values separately for relationship and block options.
func (c *CMS) panelWorkingCopy(r *web.Request, e *content.Entry, bp *content.Blueprint) (map[string]any, *content.Entry, error) {
	if e == nil || !c.Can(r, EntryAbility(content.ActionEdit, e.Collection)) {
		return nil, nil, nil
	}
	w, err := c.WorkingCopy(r, e.ID)
	if errors.Is(err, ErrWorkingCopiesUnavailable) || asForbidden(err) != nil {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if w == nil && e.Status != content.StatusPublished {
		return nil, nil, nil
	}
	base := c.WorkingCopyBase(e)
	out := map[string]any{"version": base, "entry": nil, "publish_at": nil, "stale": false, "can_publish": c.Can(r, EntryAbility(content.ActionPublish, e.Collection))}
	if w == nil {
		return out, nil, nil
	}
	out["entry"] = entryJSON(w.Entry, bp, clockNow(r))
	out["version"] = w.Version
	out["stale"] = w.Base != base || e.Status != content.StatusPublished
	out["publish_at"] = timeOrNull(w.PublishAt)
	return out, w.Entry, nil
}

type workingCopyPayload struct {
	entryPayload
	PublishAt *string `json:"publish_at"`
}

func (c *CMS) workingCopyAction(action string) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		col, e, res := c.routeEntry(r)
		if res != nil {
			return res
		}
		var p workingCopyPayload
		if res := readJSONBody(r, &p, `{"version":"…"}`); res != nil {
			return res
		}
		invalid := func(key, msg string) *web.Response {
			var errs validation.Errors
			errs.Add(key, msg)
			return invalidResponse(r, errs)
		}
		if p.Version == "" {
			return invalid("working_copy", "Reload the entry to get its current version.")
		}
		ctx := c.panelChange(r, p.Message)
		var err error
		var success string
		switch action {
		case "save":
			if dateErr := p.apply(e); dateErr != nil {
				return invalid("date", "Enter a valid entry date.")
			}
			var at time.Time
			if p.PublishAt != nil {
				at, err = time.Parse(time.RFC3339, *p.PublishAt)
				if err != nil || at.IsZero() {
					return invalid("publish_at", "Choose a future date and time, including the time zone.")
				}
			}
			_, err = c.SaveWorkingCopy(ctx, e, p.Version, at)
			success = "Working copy saved."
			if !at.IsZero() {
				success = "Working copy scheduled."
			}
		case "publish":
			_, err = c.PublishWorkingCopy(ctx, e.ID, p.Version)
			success = "Working copy published."
		case "discard":
			err = c.DiscardWorkingCopy(ctx, e.ID, p.Version)
			success = "Working copy discarded."
		}
		if errors.Is(err, storage.ErrWorkingCopyConflict) || errors.Is(err, ErrVersionConflict) {
			return invalid("working_copy", "The entry or working copy changed since this form opened. Review it on this page; your edits stay in the form.")
		}
		if verr, ok := errors.AsType[*content.ValidationError](err); ok {
			for _, fe := range verr.Errors {
				if fe.Field == "publish_at" || fe.Field == "working_copy" {
					return invalid(fe.Field, sentence(fe.Message))
				}
			}
		}
		if err != nil {
			return c.saveFailure(r, e, err)
		}
		inertia.Flash(r, "success", success)
		return web.RedirectRoute("skriveri.entries.edit", "collection", col.Handle, "entry", e.ID)
	}
}
