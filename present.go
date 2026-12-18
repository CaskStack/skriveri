package skriveri

import (
	"cmp"
	"context"
	"maps"
	"net/url"
	"reflect"
	"time"

	"github.com/caskstack/skriveri/content"
)

// These functions turn content into the JSON shapes of
// docs/control-panel-contract.md. The console commands' --json output uses
// the same shapes, so people, the panel, and agents see content alike.

// collectionJSON returns a Collection.
func collectionJSON(col *content.Collection) map[string]any {
	var route any
	if col.Route != "" {
		route = col.Route
	}

	out := map[string]any{
		"handle":    col.Handle,
		"title":     collectionTitle(col),
		"dated":     col.Dated,
		"route":     route,
		"blueprint": col.BlueprintHandle(),
		"revisions": col.Revisions,
	}
	if col.Tree {
		out["tree"] = true
	}
	return out
}

// blueprintJSON returns a Blueprint. col names the collection the
// blueprint is shown for; an entries field without a collection picks from
// it. col is nil for a global set's blueprint. types is the registry that
// tells a compound field's shape (see compoundShape); it may be nil.
func blueprintJSON(types *content.FieldTypes, bp *content.Blueprint, col *content.Collection) map[string]any {
	fields := make([]map[string]any, len(bp.Fields))
	for i, f := range bp.Fields {
		fields[i] = fieldJSON(types, f, col)
	}
	title := bp.Title
	if title == "" && col != nil {
		title = collectionTitle(col)
	} else if title == "" {
		title = titleize(bp.Handle)
	}

	return map[string]any{"handle": bp.Handle, "title": title, "fields": fields}
}

// compoundShape returns the layout of the values of f's type, and whether
// the type is a compound one. It asks the registry, so an application's own
// compound type is described by its shape like the built-in ones. With a
// nil registry, or a type it does not know, only the three built-in types
// are recognised, by name.
func compoundShape(types *content.FieldTypes, f content.Field) (content.CompoundShape, bool) {
	if types != nil {
		if ct, ok := types.Compound(f.Type); ok {
			return ct.Shape(), true
		}
		if _, registered := types.Get(f.Type); registered {
			return 0, false
		}
	}
	switch f.Type {
	case content.GroupFieldType:
		return content.ShapeGroup, true
	case content.GridFieldType:
		return content.ShapeGrid, true
	case content.ReplicatorFieldType:
		return content.ShapeReplicator, true
	}

	return 0, false
}

// fieldJSON returns a Field. A compound field also has its "shape"
// ("group", "grid", or "replicator"; see [content.CompoundShape]) and, by
// shape, its child fields under "fields" (group, grid) or its sets under
// "sets" (replicator), each child presented as a top-level field is, at
// every depth.
func fieldJSON(types *content.FieldTypes, f content.Field, col *content.Collection) map[string]any {
	out := map[string]any{
		"handle":       f.Handle,
		"type":         f.Type,
		"display":      fieldDisplay(f),
		"instructions": f.Instructions,
		"required":     f.Required,
		"config":       fieldConfig(f, col),
	}
	shape, ok := compoundShape(types, f)
	if !ok {
		return out
	}
	out["shape"] = shape.String()
	switch shape {
	case content.ShapeGroup, content.ShapeGrid:
		out["fields"] = fieldsJSON(types, f.Fields, col)
	case content.ShapeReplicator:
		sets := make([]map[string]any, len(f.Sets))
		for i, s := range f.Sets {
			sets[i] = map[string]any{
				"handle":       s.Handle,
				"display":      cmp.Or(s.Display, titleize(s.Handle)),
				"instructions": s.Instructions,
				"fields":       fieldsJSON(types, s.Fields, col),
			}
		}
		out["sets"] = sets
	}

	return out
}

func fieldsJSON(types *content.FieldTypes, fields []content.Field, col *content.Collection) []map[string]any {
	out := make([]map[string]any, len(fields))
	for i, f := range fields {
		out[i] = fieldJSON(types, f, col)
	}

	return out
}

// fieldDisplay returns a field's label: its display, or its handle made
// readable.
func fieldDisplay(f content.Field) string {
	return cmp.Or(f.Display, titleize(f.Handle))
}

// fieldConfig returns a field's config as stored, except that a select
// field's options are always {value, label} objects, and an entries field
// always names its collection.
func fieldConfig(f content.Field, col *content.Collection) map[string]any {
	cfg := content.CloneData(f.Config)
	if cfg == nil {
		cfg = map[string]any{}
	}
	switch f.Type {
	case "select":
		cfg["options"] = selectOptions(cfg["options"])
	case "entries":
		if s, _ := cfg["collection"].(string); s == "" && col != nil {
			cfg["collection"] = col.Handle
		}
	}

	return cfg
}

// selectOptions converts a select field's stored options, a list of values
// or of {value, label} objects, to {value, label} objects.
func selectOptions(raw any) []map[string]string {
	out := []map[string]string{}
	rv := reflect.ValueOf(raw)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return out
	}
	for i := range rv.Len() {
		switch item := rv.Index(i).Interface().(type) {
		case string:
			out = append(out, map[string]string{"value": item, "label": item})
		case map[string]any:
			value, _ := item["value"].(string)
			label, _ := item["label"].(string)
			if label == "" {
				label = value
			}
			out = append(out, map[string]string{"value": value, "label": label})
		}
	}

	return out
}

// entrySummaryJSON returns an EntrySummary. now is the current time on
// the application's clock, which decides whether the entry is scheduled.
func entrySummaryJSON(e *content.Entry, now time.Time) map[string]any {
	return map[string]any{
		"id":         e.ID,
		"slug":       e.Slug,
		"title":      entryTitle(e),
		"status":     status(e),
		"scheduled":  scheduled(e, now),
		"date":       timeOrNull(e.Date),
		"updated_at": e.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// entryOptionJSON returns an EntryOption: what a relationship field shows
// of an entry it links to or offers. date is present only when the entry
// has one.
func entryOptionJSON(e *content.Entry, now time.Time) map[string]any {
	out := map[string]any{
		"id":        e.ID,
		"title":     entryTitle(e),
		"slug":      e.Slug,
		"status":    status(e),
		"scheduled": scheduled(e, now),
	}
	if !e.Date.IsZero() {
		out["date"] = e.Date.UTC().Format(time.RFC3339)
	}

	return out
}

// entryJSON returns an Entry, with its data values as the client reads
// them. now decides whether the entry is scheduled.
func entryJSON(e *content.Entry, bp *content.Blueprint, now time.Time) map[string]any {
	return map[string]any{
		"id":        e.ID,
		"slug":      e.Slug,
		"status":    status(e),
		"scheduled": scheduled(e, now),
		"date":      timeOrNull(e.Date),
		"data":      dataJSON(e.Data, bp),
	}
}

// fullEntryJSON returns an Entry with its collection and timestamps, and
// what the EntryPresenters add, as the skriveri:entry command and the
// get_entry tool show it.
func (c *CMS) fullEntryJSON(ctx context.Context, e *content.Entry, bp *content.Blueprint) map[string]any {
	out := entryJSON(e, bp, clockNow(ctx))
	out["collection"] = e.Collection
	out["version"] = EntryVersion(e)
	out["created_at"] = e.CreatedAt.UTC().Format(time.RFC3339)
	out["updated_at"] = e.UpdatedAt.UTC().Format(time.RFC3339)

	return c.presentEntry(ctx, SurfaceAPI, e, out)
}

// EntryJSON returns an entry as skriveri:entry --json and the get_entry
// tool show it: id, collection, slug, status, scheduled, date,
// created_at, updated_at, version, and data, with what the [EntryPresenter]
// extensions add. An extension's commands and tools use it to show an
// entry as Skriveri's do.
func (c *CMS) EntryJSON(ctx context.Context, e *content.Entry) (map[string]any, error) {
	bp, err := c.Blueprint(ctx, e.Collection)
	if err != nil {
		return nil, err
	}

	return c.fullEntryJSON(ctx, e, bp), nil
}

// DataJSON returns an entry's or a global set's values as the control
// panel, the commands, and the tools write them: dates as YYYY-MM-DD or
// RFC 3339, as their fields in bp say, and every other value as it is.
func DataJSON(data map[string]any, bp *content.Blueprint) map[string]any {
	return dataJSON(data, bp)
}

// scheduled reports whether e is published but dated after now, so the
// public site does not show it until its date passes.
func scheduled(e *content.Entry, now time.Time) bool {
	return status(e) == string(content.StatusPublished) && e.Date.After(now)
}

func status(e *content.Entry) string {
	if e.Status == "" {
		return string(content.StatusPublished)
	}

	return string(e.Status)
}

func timeOrNull(t time.Time) any {
	if t.IsZero() {
		return nil
	}

	return t.UTC().Format(time.RFC3339)
}

// dataJSON returns an entry's data for JSON. Normalised values encode as
// they are, except times, at every depth: a date field without config
// "time" becomes YYYY-MM-DD, any other time RFC 3339 in UTC. Both forms
// parse back to the same value, so a value survives a round trip through
// the control panel. It does not modify data.
func dataJSON(data map[string]any, bp *content.Blueprint) map[string]any {
	out := content.WalkValues(nil, bp.Fields, data, func(n content.ValueNode) (any, bool) {
		t, ok := n.Value.(time.Time)
		if !ok {
			return nil, false
		}
		withTime := true
		if n.Field.Type == "date" {
			withTime, _ = n.Field.Config["time"].(bool)
		}
		return formatDate(t, withTime), true
	})
	if out == nil || sameMap(out, data) {
		// Never hand out the caller's own map.
		out = maps.Clone(data)
		if out == nil {
			out = map[string]any{}
		}
	}
	// A key the blueprint doesn't define: a top-level time is still a time.
	for k, v := range data {
		if t, ok := v.(time.Time); ok {
			if _, defined := bp.Field(k); !defined {
				out[k] = formatDate(t, true)
			}
		}
	}

	return out
}

// sameMap reports whether a and b are the same map value.
func sameMap(a, b map[string]any) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

// formatDate writes t as YYYY-MM-DD when withTime is false and t is
// midnight UTC, and as RFC 3339 in UTC otherwise.
func formatDate(t time.Time, withTime bool) string {
	t = t.UTC()
	if !withTime && t.Equal(t.Truncate(24*time.Hour)) {
		return t.Format(time.DateOnly)
	}

	return t.Format(time.RFC3339)
}

// assetJSON returns an Asset. width and height are present only when
// known.
func assetJSON(a *Asset) map[string]any {
	out := map[string]any{
		"path":        a.Path,
		"name":        a.Name,
		"dir":         a.Dir,
		"url":         a.URL,
		"alt":         a.Alt,
		"caption":     a.Caption,
		"size":        a.Size,
		"mime":        a.MIME,
		"kind":        a.Kind,
		"modified_at": a.ModifiedAt.UTC().Format(time.RFC3339),
		"version":     AssetVersion(a),
	}
	if a.Width > 0 && a.Height > 0 {
		out["width"] = a.Width
		out["height"] = a.Height
	}

	return out
}

// assetFolderJSON returns an AssetFolder.
func assetFolderJSON(f AssetFolder) map[string]any {
	return map[string]any{"name": f.Name, "path": f.Path}
}

// assetsJSON returns a list of Assets.
func assetsJSON(list []*Asset) []map[string]any {
	out := make([]map[string]any, len(list))
	for i, a := range list {
		out[i] = assetJSON(a)
	}

	return out
}

// assetListingJSON returns the folders and assets of an AssetListing,
// without the panel's breadcrumbs, upload rules, and availability.
func assetListingJSON(l *AssetListing) map[string]any {
	folders := make([]map[string]any, len(l.Folders))
	for i, f := range l.Folders {
		folders[i] = assetFolderJSON(f)
	}

	return map[string]any{"dir": l.Dir, "folders": folders, "assets": assetsJSON(l.Assets)}
}

// assetReferencesJSON returns {path, references} for the references to an
// asset, as the console and the MCP tool print them.
func assetReferencesJSON(path string, refs []AssetReference, cpPath string) map[string]any {
	list := make([]map[string]any, len(refs))
	for i, ref := range refs {
		list[i] = assetReferenceJSON(ref, cpPath)
	}

	return map[string]any{"path": path, "references": list}
}

// assetReferenceJSON returns an AssetReference. cpPath is the control
// panel's path, which the entry's edit URL starts with.
func assetReferenceJSON(ref AssetReference, cpPath string) map[string]any {
	edit := cpPath + "/collections/" + url.PathEscape(ref.Collection) + "/" + url.PathEscape(ref.ID)
	switch ref.Kind {
	case ReferenceGlobal:
		edit = cpPath + "/globals/" + url.PathEscape(ref.Collection)
	case ReferenceTerm:
		edit = cpPath + "/taxonomies/" + url.PathEscape(ref.Collection) + "/" + url.PathEscape(ref.ID)
	}

	return map[string]any{
		"kind":             cmp.Or(ref.Kind, ReferenceEntry),
		"site":             ref.Site,
		"collection":       ref.Collection,
		"collection_title": ref.CollectionTitle,
		"id":               ref.ID,
		"slug":             ref.Slug,
		"title":            ref.Title,
		"field":            ref.Field,
		"field_display":    ref.FieldDisplay,
		"edit_url":         edit,
	}
}

// fieldSummary returns a short description of a compound field's value for
// a place with room for one line, such as a list column or a collapsed
// history entry: "3 rows", "2 sets", "4 fields". A value of any other
// type, or one of the wrong shape, is described by its kind and never
// shown whole.
func fieldSummary(types *content.FieldTypes, f content.Field, v any) string {
	shape, ok := compoundShape(types, f)
	if !ok {
		return ""
	}
	switch shape {
	case content.ShapeGroup:
		obj, _ := v.(map[string]any)
		n := 0
		for _, child := range obj {
			if !content.IsEmpty(child) {
				n++
			}
		}
		return count(int64(n), "field", "fields")
	case content.ShapeGrid:
		return count(int64(listSize(v)), "row", "rows")
	case content.ShapeReplicator:
		return count(int64(listSize(v)), "set", "sets")
	}

	return ""
}

// listSize returns the length of a list value, or 0.
func listSize(v any) int {
	switch list := v.(type) {
	case []any:
		return len(list)
	case []map[string]any:
		return len(list)
	}

	return 0
}
