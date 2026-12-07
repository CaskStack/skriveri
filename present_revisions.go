package skriveri

import (
	"cmp"
	"time"

	"github.com/caskstack/skriveri/content"
)

// Revisions in the JSON shapes of docs/control-panel-contract.md
// (#revisions), which the console's --json output and the MCP tools use
// too.

// revisionJSON returns a Revision: who changed what, when, and why, with
// the snapshot's title (and an entry's slug and status), without the
// snapshot's values.
func revisionJSON(rev *content.Revision, title string) map[string]any {
	subject := map[string]any{"kind": rev.Subject.Kind}
	if rev.Subject.Kind == content.SubjectEntry {
		subject["collection"] = rev.Subject.Handle
		subject["entry"] = rev.Subject.Entry
	} else {
		subject["global"] = rev.Subject.Handle
		// A site's own values have their own history; the default site's
		// subject has no site, as before sites.
		if rev.Subject.Site != "" {
			subject["site"] = rev.Subject.Site
		}
	}
	var actor any
	if rev.ActorID != "" || rev.ActorName != "" {
		actor = map[string]any{"id": rev.ActorID, "name": rev.ActorName}
	}
	var message any
	if rev.Message != "" {
		message = rev.Message
	}
	out := map[string]any{
		"id":         rev.ID,
		"subject":    subject,
		"action":     string(rev.Action),
		"created_at": rev.CreatedAt.UTC().Format(time.RFC3339),
		"actor":      actor,
		"message":    message,
		"title":      title,
	}
	if rev.Subject.Kind == content.SubjectEntry {
		out["slug"] = rev.Slug
		out["status"] = string(rev.Status)
	}

	return out
}

// revisionTitle returns the title of a revision's snapshot: an entry's
// title field or slug, or the global set's title.
func revisionTitle(rev *content.Revision, setTitle string) string {
	if rev.Subject.Kind == content.SubjectGlobal {
		return setTitle
	}
	if t, ok := rev.Data["title"].(string); ok && t != "" {
		return t
	}

	return rev.Slug
}

// revisionDetailJSON returns a Revision with its snapshot: an entry's
// slug, status, date, and data, or a global set's data, presented as an
// entry's are.
func revisionDetailJSON(rev *content.Revision, bp *content.Blueprint, title string) map[string]any {
	out := revisionJSON(rev, title)
	snapshot := map[string]any{"data": dataJSON(rev.Data, bp)}
	if rev.Subject.Kind == content.SubjectEntry {
		snapshot["slug"] = rev.Slug
		snapshot["status"] = string(rev.Status)
		snapshot["date"] = timeOrNull(rev.Date)
	}
	out["snapshot"] = snapshot

	return out
}

// revisionDiffJSON returns a RevisionDiff.
func revisionDiffJSON(d *RevisionDiff, title string) map[string]any {
	version := func(r *content.Revision) any {
		if r == nil {
			return nil
		}
		if r.ID == "" {
			return map[string]any{"id": nil, "current": true, "created_at": timeOrNull(r.CreatedAt)}
		}
		return map[string]any{"id": r.ID, "current": false, "created_at": r.CreatedAt.UTC().Format(time.RFC3339), "action": string(r.Action)}
	}
	changes := make([]map[string]any, len(d.Changes))
	for i, ch := range d.Changes {
		changes[i] = fieldChangeJSON(ch, d.Blueprint)
	}

	return map[string]any{
		"revision": revisionJSON(d.Revision, title),
		"against":  d.Against,
		"older":    version(d.Older),
		"newer":    version(d.Newer),
		"changes":  changes,
	}
}

// fieldChangeJSON returns a FieldChange: the field, its label and type
// (for an entry attribute, "attribute"; null for a field the blueprint no
// longer has), the change, and the old and new values, with lines for
// long text.
func fieldChangeJSON(ch content.FieldChange, bp *content.Blueprint) map[string]any {
	out := map[string]any{
		"field":  ch.Field,
		"change": ch.Change,
		"old":    ch.Old,
		"new":    ch.New,
	}
	switch ch.Field {
	case content.AttrSlug, content.AttrStatus, content.AttrDate:
		out["label"] = titleize(ch.Field)
		out["type"] = "attribute"
	default:
		f, ok := bp.Field(ch.Field)
		if !ok {
			out["label"] = titleize(ch.Field)
			out["type"] = nil
			break
		}
		out["label"] = cmp.Or(f.Display, titleize(f.Handle))
		out["type"] = f.Type
		if f.Type == "date" {
			withTime, _ := f.Config["time"].(bool)
			out["old"], out["new"] = plainDate(ch.Old, withTime), plainDate(ch.New, withTime)
		}
	}
	if ch.Lines != nil {
		out["lines"] = ch.Lines
	}
	if ch.Added != nil {
		out["items"] = map[string]any{"added": ch.Added, "removed": ch.Removed}
	}

	return out
}

// plainDate writes a date field's plain value as the panel does: a date
// without a time as YYYY-MM-DD.
func plainDate(v any, withTime bool) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return v
	}

	return formatDate(t, withTime)
}
