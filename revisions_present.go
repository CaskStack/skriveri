package skriveri

import (
	"cmp"
	"strings"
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
func revisionDiffJSON(types *content.FieldTypes, d *RevisionDiff, title string) map[string]any {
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
		changes[i] = fieldChangeJSON(types, ch, d.Blueprint)
	}

	return map[string]any{
		"revision": revisionJSON(d.Revision, title),
		"against":  d.Against,
		"older":    version(d.Older),
		"newer":    version(d.Newer),
		"changes":  changes,
	}
}

// fieldChangeJSON returns a FieldChange: the field's value path, its label
// and type (for an entry attribute, "attribute"; null for a field the
// blueprint no longer has), the change, and the old and new values, with
// lines for long text and items for lists of strings. A compound field's
// change also carries children: the changes inside it, each shaped as
// this is (see childChangeJSON).
func fieldChangeJSON(types *content.FieldTypes, ch content.FieldChange, bp *content.Blueprint) map[string]any {
	switch ch.Field {
	case content.AttrSlug, content.AttrStatus, content.AttrDate:
		out := changeValues(ch)
		out["label"] = titleize(ch.Field)
		out["type"] = "attribute"

		return out
	}

	return changeJSON(types, ch, bp.Fields, nil, nil)
}

// changeJSON returns a FieldChange of a field among siblings (the
// definitions of the fields whose values are in the same object), or of a
// list's item when list is the list's field. trail holds the labels of the
// changes it is inside, outermost first; it adds "path_label" (the whole
// trail, joined with " › ") when it is not empty.
func changeJSON(types *content.FieldTypes, ch content.FieldChange, siblings []content.Field, list *content.Field, trail []string) map[string]any {
	if _, isItem := content.PathIndex(content.PathBase(ch.Field)); isItem && list != nil {
		return itemChangeJSON(types, ch, *list, trail)
	}
	out := changeValues(ch)
	handle := content.PathBase(ch.Field)
	var f content.Field
	known := false
	for _, c := range siblings {
		if c.Handle == handle {
			f, known = c, true
			break
		}
	}
	if !known {
		out["label"] = titleize(handle)
		out["type"] = nil
		addTrail(out, trail)
		return out
	}
	label := fieldDisplay(f)
	out["label"] = label
	out["type"] = f.Type
	addTrail(out, append(trail[:len(trail):len(trail)], label))
	out["old"], out["new"] = orderedValue(types, f, plainField(f, ch.Old)), orderedValue(types, f, plainField(f, ch.New))
	if _, compound := compoundShape(types, f); compound || f.Nests() {
		out["summary"] = map[string]any{"old": summaryOrNil(types, f, ch.Old), "new": summaryOrNil(types, f, ch.New)}
		if len(ch.Children) > 0 {
			out["children"] = childChangesJSON(types, ch.Children, f, append(trail[:len(trail):len(trail)], label))
		}
	}

	return out
}

// childChangesJSON presents the changes inside the compound field f.
func childChangesJSON(types *content.FieldTypes, children []content.FieldChange, f content.Field, trail []string) []map[string]any {
	out := make([]map[string]any, len(children))
	for i, c := range children {
		if shape, _ := compoundShape(types, f); shape == content.ShapeReplicator || shape == content.ShapeGrid {
			out[i] = changeJSON(types, c, nil, &f, trail)
		} else {
			out[i] = changeJSON(types, c, f.Fields, nil, trail)
		}
	}

	return out
}

// itemChangeJSON presents the change of one row of a grid or one set of a
// replicator: type "row" or "set", its position (from 0) and its
// old_position and new_position (null where the list of that version does
// not have it), a label such as "3rd set (Image)", and for a set its
// definition. change is added, removed, changed, or moved (an equal item at
// another position). old and new are the whole item (null when it was added
// or removed), and children its fields' changes when the item changed.
func itemChangeJSON(types *content.FieldTypes, ch content.FieldChange, list content.Field, trail []string) map[string]any {
	idx, _ := content.PathIndex(content.PathBase(ch.Field))
	out := changeValues(ch)
	fields := list.Fields
	label := ordinal(idx+1) + " row"
	out["type"] = "row"
	out["position"] = idx
	out["old_position"], out["new_position"] = nil, nil
	if ch.Item != nil {
		if ch.Item.Old >= 0 {
			out["old_position"] = ch.Item.Old
		}
		if ch.Item.New >= 0 {
			out["new_position"] = ch.Item.New
		}
	}
	if shape, _ := compoundShape(types, list); shape == content.ShapeReplicator {
		out["type"] = "set"
		label = ordinal(idx+1) + " set"
		setOf := func(v any) (content.FieldSet, bool) {
			row, _ := v.(map[string]any)
			t, _ := row[content.SetTypeKey].(string)
			for _, s := range list.Sets {
				if s.Handle == t {
					return s, true
				}
			}
			return content.FieldSet{}, false
		}
		cur, haveCur := setOf(ch.New)
		if !haveCur {
			cur, haveCur = setOf(ch.Old)
		}
		fields = nil
		out["set"] = nil
		if haveCur {
			display := cmp.Or(cur.Display, titleize(cur.Handle))
			label += " (" + display + ")"
			fields = cur.Fields
			out["set"] = map[string]any{"handle": cur.Handle, "display": display}
		}
		if prev, ok := setOf(ch.Old); ok && ch.Change == content.ChangeChanged && prev.Handle != cur.Handle {
			out["previous_set"] = map[string]any{"handle": prev.Handle, "display": cmp.Or(prev.Display, titleize(prev.Handle))}
		}
	}
	out["label"] = label
	addTrail(out, append(trail[:len(trail):len(trail)], label))
	out["old"], out["new"] = orderedItem(types, list, plainItem(fields, ch.Old)), orderedItem(types, list, plainItem(fields, ch.New))
	if len(ch.Children) > 0 {
		kids := make([]map[string]any, len(ch.Children))
		for i, c := range ch.Children {
			kids[i] = changeJSON(types, c, fields, nil, append(trail[:len(trail):len(trail)], label))
		}
		out["children"] = kids
	}

	return out
}

// changeValues returns the parts of a change every kind has.
func changeValues(ch content.FieldChange) map[string]any {
	out := map[string]any{
		"field":  ch.Field,
		"change": ch.Change,
		"old":    sortedValue(ch.Old),
		"new":    sortedValue(ch.New),
	}
	if ch.Lines != nil {
		out["lines"] = ch.Lines
	}
	if ch.Added != nil {
		out["items"] = map[string]any{"added": ch.Added, "removed": ch.Removed}
	}

	return out
}

// addTrail sets a change's path_label from the labels of the changes it
// is inside, when it is inside one.
func addTrail(out map[string]any, trail []string) {
	if len(trail) > 1 {
		out["path_label"] = strings.Join(trail, " › ")
	}
}

// plainField writes a field's plain value as the panel does: a date
// without a time as YYYY-MM-DD, at every depth.
func plainField(f content.Field, v any) any {
	if v == nil {
		return nil
	}
	if f.Type == "date" {
		withTime, _ := f.Config["time"].(bool)
		return plainDate(v, withTime)
	}
	if !f.Nests() {
		return v
	}
	out := content.WalkValues(nil, []content.Field{f}, map[string]any{f.Handle: v}, plainDateVisitor)

	return out[f.Handle]
}

// plainItem writes the plain value of a row or set whose fields are
// given, as plainField does.
func plainItem(fields []content.Field, v any) any {
	row, ok := v.(map[string]any)
	if !ok {
		return v
	}

	return content.WalkValues(nil, fields, row, plainDateVisitor)
}

func plainDateVisitor(n content.ValueNode) (any, bool) {
	if n.Field.Type != "date" || n.Compound {
		return nil, false
	}
	withTime, _ := n.Field.Config["time"].(bool)
	if s, ok := plainDate(n.Value, withTime).(string); ok && s != n.Value {
		return s, true
	}

	return nil, false
}

// summaryOrNil returns fieldSummary of a value, or nil when there is none.
func summaryOrNil(types *content.FieldTypes, f content.Field, v any) any {
	if v == nil {
		return nil
	}

	return fieldSummary(types, f, v)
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

// deletedEntriesJSON is the revisions of deletions that the panel's
// Deleted entries page, skriveri:entries:deleted, and list_deleted_entries
// list: each is a revision with its entry's date.
func deletedEntriesJSON(list []*content.Revision) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, rev := range list {
		item := revisionJSON(rev, revisionTitle(rev, ""))
		item["date"] = timeOrNull(rev.Date)
		out[i] = item
	}

	return out
}
