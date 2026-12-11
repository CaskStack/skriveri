package skriveri

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"reflect"
	"strconv"
	"time"

	"github.com/caskstack/skriveri/content"
)

// siteOwner is what the values of an entry, a global set, or a term share:
// where they belong, how to name them in messages and cache keys, and how
// to reach the rest of the site (entries, terms, forms, assets). The
// public site's view models build their SiteValues on one.
type siteOwner struct {
	cms *CMS
	ctx context.Context
	// self is the *SiteEntry, *SiteGlobal, or *SiteTerm the values are
	// of.
	self any
	// label names the owner in messages, such as `entry 01H... in
	// collection "blog"`; blueprint names whose blueprint defines the
	// values, such as `collection "blog"`.
	label, blueprint string
	// cacheKey identifies the owner in the Markdown cache, and updated is
	// when it last changed, so a changed owner is rendered again.
	cacheKey string
	updated  time.Time
	// presenter gives the render's presenter, to present related entries
	// and terms.
	presenter func() (*presenter, error)
}

// misuse handles a template that asks for something its blueprint cannot
// give, such as a typo in a field handle: in the local environment it is
// err, so the page fails and says what to change; elsewhere it is logged
// and nil, so a published page keeps working.
func (o *siteOwner) misuse(err error) error {
	if isLocal(o.ctx) {
		return err
	}
	slog.WarnContext(o.ctx, err.Error())

	return nil
}

// mismatch logs data that does not fit the blueprint, such as a hand-edited
// file; the page skips what it cannot read.
func (o *siteOwner) mismatch(path, format string, args ...any) {
	msg := fmt.Sprintf("skriveri: the value %q of %s %s: it is left out", path, o.label, fmt.Sprintf(format, args...))
	if o.cms != nil && o.cms.warn != nil {
		o.cms.warn(msg)

		return
	}
	slog.WarnContext(o.ctx, msg)
}

// skipUnknownSet leaves out a set whose type the field does not have: it
// is a set kept on purpose after its type left the blueprint (a non-empty
// string type), which Problems reports once as a warning, so rendering
// skips it silently. Any other shape, such as a set with no type, is
// unexpected and is logged.
func (o *siteOwner) skipUnknownSet(path, handle string, obj map[string]any) {
	if t, ok := obj[content.SetTypeKey].(string); ok && t != "" {
		return
	}
	o.mismatch(path, "has the type %v, which the field %q does not have", obj[content.SetTypeKey], handle)
}

// compound returns the shape of a compound field, and whether the field
// is one.
func (o *siteOwner) compound(f content.Field) (content.CompoundShape, bool) {
	if o.cms.types != nil {
		if ct, ok := o.cms.types.Compound(f.Type); ok {
			return ct.Shape(), true
		}
	}

	return 0, false
}

// html renders a value as HTML: a markdown field is rendered, and cached by
// its owner, path, and update time; any other value is escaped as text. A
// compound value has no HTML of its own, so it is a mistake in the
// template.
func (o *siteOwner) html(f content.Field, path string, v any) (template.HTML, error) {
	if v == nil {
		return "", nil
	}
	if _, ok := o.compound(f); ok {
		return "", o.misuse(fmt.Errorf("skriveri: HTML %q: field %q of %s is a %s field, which has no HTML of its own: use Group, Rows, or Blocks for a group, a grid, or a replicator, and HTML on the fields inside", path, f.Handle, o.label, f.Type))
	}
	if f.Type != "markdown" {
		return template.HTML(template.HTMLEscapeString(fmt.Sprint(v))), nil
	}
	src, ok := v.(string)
	if !ok {
		err := fmt.Errorf("skriveri: field %q of %s holds %T, not Markdown text", path, o.label, v)
		if content.PathHandle(path) == path {
			return "", err
		}
		o.mismatch(path, "holds %T, not Markdown text", v)

		return "", nil
	}
	key := o.cacheKey + "\x00" + path + "\x00" + o.updated.UTC().Format(time.RFC3339Nano)

	return o.cms.site.markdown.RenderCached(key, src)
}

// SiteValues is a set of field values as the public site's views see
// them: a group's value, a grid's row, or a replicator's block. It has the
// methods of [SiteEntry] that read fields, by the handle of a field inside
// it, so a template reads a nested value as it reads a top-level one:
//
//	{{with .Entry.Group "address"}}{{.Get "street"}}, {{.Get "city"}}{{end}}
//	{{range .Entry.Rows "cast"}}<li>{{.Get "actor"}} as {{.Get "character"}}</li>{{end}}
//	{{range .Entry.Blocks "blocks"}}
//	  {{if eq .Type "text"}}{{.HTML "body"}}{{end}}
//	{{end}}
//
// A block is the stored value of a replicator's enabled set; render
// blocks with their own views using skriveriBlocks. Don't change Data:
// it is the stored value's own map.
type SiteValues struct {
	// Type is the handle of the block's set, such as "image"; it is empty
	// for a group or a grid's row.
	Type string
	// Index is the position of a grid's row or a replicator's block among
	// the rows or the enabled blocks, from 0; it is 0 for a group.
	Index int
	// First and Last are true for the first and the last of a grid's rows
	// or a replicator's enabled blocks; both are true for a group.
	First, Last bool
	// Path is where the values are in the owner's data, such as
	// "address" or "blocks.2" (the position counts the disabled sets).
	Path string
	// Data holds the values by field handle; for a block, also its "type"
	// and, when it is hidden, "enabled".
	Data map[string]any
	// Owner is the entry, global set, or term the values are in: a
	// *SiteEntry, *SiteGlobal, or *SiteTerm.
	Owner any
	// Entry is the owning entry, or nil when the owner is a global set
	// or a term.
	Entry *SiteEntry
	// Extra is the data skriveriBlocks was given to pass to a block's
	// view, or nil.
	Extra map[string]any

	fields []content.Field
	own    *siteOwner
}

// root returns values of the owner: its own fields, or those inside a
// compound field.
func (o *siteOwner) root(fields []content.Field, data map[string]any) *SiteValues {
	v := &SiteValues{Data: data, Owner: o.self, First: true, Last: true, fields: fields, own: o}
	v.Entry, _ = o.self.(*SiteEntry)

	return v
}

// field returns the definition of a field in the values.
func (v *SiteValues) field(handle string) (content.Field, bool) {
	for _, f := range v.fields {
		if f.Handle == handle {
			return f, true
		}
	}

	return content.Field{}, false
}

func (v *SiteValues) path(handle string) string {
	return content.JoinPath(v.Path, handle)
}

// Get returns the value of a field, or nil when there is none. A group's
// value is a map, a grid's and a replicator's a list of maps; use Group,
// Rows, and Blocks to read them with the methods of SiteValues.
func (v *SiteValues) Get(handle string) any {
	return v.Data[handle]
}

// Has reports whether a field has a value. Empty values are not stored,
// so a field with a value is never empty.
func (v *SiteValues) Has(handle string) bool {
	val, ok := v.Data[handle]
	if !ok || val == nil {
		return false
	}
	if f, ok := v.field(handle); ok {
		if _, compound := v.own.compound(f); compound {
			return !content.IsEmpty(val)
		}
	}

	return true
}

// HTML returns a field's value as HTML. A markdown field is rendered from
// Markdown (raw HTML in it is left out unless Config.UnsafeMarkdownHTML is
// on), and the result is cached in memory by owner, value path, and update
// time, so a page of text blocks does not render them again on every
// request; any other field's value is escaped as text. A field without a
// value is empty.
//
// A group, a grid, and a replicator have no HTML of their own: asking for
// one is an error in the local environment, naming the methods to use, and
// elsewhere a logged warning and nothing.
func (v *SiteValues) HTML(handle string) (template.HTML, error) {
	val, ok := v.Data[handle]
	if !ok || val == nil {
		return "", nil
	}
	f, _ := v.field(handle)
	if f.Handle == "" {
		f.Handle = handle
	}

	return v.own.html(f, v.path(handle), val)
}

// Assets returns the assets an assets field names, in the field's order,
// with their public URLs; see [SiteEntry.Assets].
func (v *SiteValues) Assets(handle string) ([]SiteAsset, error) {
	return v.own.cms.siteAssets(v.own.ctx, stringList(v.Data[handle]))
}

// Asset returns the first asset an assets field names, or nil, so {{with}}
// skips a field without one.
func (v *SiteValues) Asset(handle string) (*SiteAsset, error) {
	list, err := v.Assets(handle)
	if err != nil || len(list) == 0 {
		return nil, err
	}

	return &list[0], nil
}

// Related returns the entries an entries field links to, in the field's
// order, leaving out entries that no longer exist and those the public
// site doesn't show; see [SiteEntry.Related].
func (v *SiteValues) Related(handle string) ([]*SiteEntry, error) {
	ids := stringList(v.Data[handle])
	if len(ids) == 0 {
		return nil, nil
	}
	p, err := v.own.presenter()
	if err != nil {
		return nil, err
	}

	return p.related(ids)
}

// Terms returns the terms a terms field holds, in the field's order, with
// their titles and URLs. It is an error when the blueprint has no terms
// field with that handle in these values.
func (v *SiteValues) Terms(handle string) ([]*SiteTerm, error) {
	f, ok := v.field(handle)
	if !ok || f.Type != content.TermsFieldType {
		return nil, fmt.Errorf("skriveri: Terms %q: the blueprint of %s has no terms field %q here", handle, v.own.blueprint, v.path(handle))
	}
	slugs := stringList(v.Data[handle])
	if len(slugs) == 0 {
		return nil, nil
	}
	p, err := v.own.presenter()
	if err != nil {
		return nil, err
	}
	var out []*SiteTerm
	for _, slug := range slugs {
		if !content.ValidSlug(slug) {
			continue
		}
		t, err := p.term(content.TermsTaxonomy(f), slug, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}

	return out, nil
}

// Form returns the form a form field names, ready for
// {{template "skriveri::form" .}}, or nil when the field is empty, forms
// are turned off, or the form no longer exists; see [SiteEntry.Form].
func (v *SiteValues) Form(handle string) (*SiteForm, error) {
	return v.own.cms.fieldForm(v.own.ctx, v.Data[handle])
}

// Group returns the values of a group field, or nil when it has none, so
// {{with}} skips it:
//
//	{{with .Entry.Group "address"}}{{.Get "city"}}{{end}}
//
// A handle that is not a group field is an error in the local
// environment, and elsewhere a logged warning and nil.
func (v *SiteValues) Group(handle string) (*SiteValues, error) {
	f, err := v.compoundField("Group", handle, content.ShapeGroup)
	if err != nil || f == nil {
		return nil, err
	}
	val := v.Data[handle]
	if val == nil {
		return nil, nil
	}
	obj, ok := objectOf(val)
	if !ok {
		v.own.mismatch(v.path(handle), "holds %T, not a group of values", val)

		return nil, nil
	}
	if len(obj) == 0 {
		return nil, nil
	}
	g := v.own.root(f.Fields, obj)
	g.Path = v.path(handle)

	return g, nil
}

// Rows returns the rows of a grid field in order, or nothing:
//
//	{{range .Entry.Rows "cast"}}{{.Get "actor"}}{{end}}
//
// A handle that is not a grid field is an error in the local environment,
// and elsewhere a logged warning and nothing.
func (v *SiteValues) Rows(handle string) ([]*SiteValues, error) {
	f, err := v.compoundField("Rows", handle, content.ShapeGrid)
	if err != nil || f == nil {
		return nil, err
	}
	items, ok := listOf(v.Data[handle])
	if !ok {
		if v.Data[handle] != nil {
			v.own.mismatch(v.path(handle), "holds %T, not a list of rows", v.Data[handle])
		}

		return nil, nil
	}
	var out []*SiteValues
	for i, item := range items {
		obj, ok := objectOf(item)
		if !ok {
			v.own.mismatch(content.JoinPath(v.path(handle), strconv.Itoa(i)), "holds %T, not a row", item)
			continue
		}
		row := v.own.root(f.Fields, obj)
		row.Path = content.JoinPath(v.path(handle), strconv.Itoa(i))
		out = append(out, row)
	}
	numbered(out)

	return out, nil
}

// Blocks returns the enabled sets of a replicator field in order, or
// nothing. A set that is switched off ("enabled: false") is left out, and
// does not count in Index:
//
//	{{range .Entry.Blocks "blocks"}}{{if eq .Type "text"}}{{.HTML "body"}}{{end}}{{end}}
//
// A set whose type the field does not have is left out; one of a type
// that left the blueprint is a known state that Problems reports, so
// nothing is logged for it, and other shapes are logged. A handle that is not a replicator field is an error in the
// local environment, and elsewhere a logged warning and nothing.
func (v *SiteValues) Blocks(handle string) ([]*SiteValues, error) {
	f, err := v.compoundField("Blocks", handle, content.ShapeReplicator)
	if err != nil || f == nil {
		return nil, err
	}
	items, ok := listOf(v.Data[handle])
	if !ok {
		if v.Data[handle] != nil {
			v.own.mismatch(v.path(handle), "holds %T, not a list of sets", v.Data[handle])
		}

		return nil, nil
	}
	var out []*SiteValues
	for i, item := range items {
		path := content.JoinPath(v.path(handle), strconv.Itoa(i))
		obj, ok := objectOf(item)
		if !ok {
			v.own.mismatch(path, "holds %T, not a set", item)
			continue
		}
		if isDisabled(obj) {
			continue
		}
		set, ok := setOf(f, obj)
		if !ok {
			v.own.skipUnknownSet(path, handle, obj)
			continue
		}
		b := v.own.root(set.Fields, obj)
		b.Type, b.Path = set.Handle, path
		out = append(out, b)
	}
	numbered(out)

	return out, nil
}

// compoundField returns the definition of a compound field of the shape a
// method reads, or nil, nil after logging a template's mistake.
func (v *SiteValues) compoundField(method, handle string, shape content.CompoundShape) (*content.Field, error) {
	f, ok := v.field(handle)
	if !ok {
		return nil, v.own.misuse(fmt.Errorf("skriveri: %s %q: the blueprint of %s has no field %q here", method, handle, v.own.blueprint, v.path(handle)))
	}
	if got, compound := v.own.compound(f); !compound || got != shape {
		return nil, v.own.misuse(fmt.Errorf("skriveri: %s %q: field %q of %s is a %s field, which %s", method, handle, v.path(handle), v.own.blueprint, f.Type, readWith(f, v.own)))
	}

	return &f, nil
}

// readWith says which method reads a field.
func readWith(f content.Field, o *siteOwner) string {
	switch shape, _ := o.compound(f); {
	case shape == content.ShapeGroup:
		return "Group reads"
	case shape == content.ShapeGrid:
		return "Rows reads"
	case shape == content.ShapeReplicator:
		return "Blocks reads"
	}

	return "Get reads"
}

// numbered sets the position of each of values, and which are first and
// last.
func numbered(list []*SiteValues) {
	for i, v := range list {
		v.Index, v.First, v.Last = i, i == 0, i == len(list)-1
	}
}

// isDisabled reports whether a set is switched off.
func isDisabled(set map[string]any) bool {
	enabled, ok := set[content.SetEnabledKey].(bool)

	return ok && !enabled
}

// setOf returns the definition of the set a value's type names.
func setOf(f *content.Field, obj map[string]any) (content.FieldSet, bool) {
	t, _ := obj[content.SetTypeKey].(string)
	for _, s := range f.Sets {
		if s.Handle == t {
			return s, true
		}
	}

	return content.FieldSet{}, false
}

// objectOf returns a value as a map of values, as it is stored or decoded
// from YAML.
func objectOf(v any) (map[string]any, bool) {
	switch x := v.(type) {
	case map[string]any:
		return x, true
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			s, ok := k.(string)
			if !ok {
				return nil, false
			}
			out[s] = val
		}

		return out, true
	}

	return nil, false
}

// listOf returns a list value's items, and whether v is a list.
func listOf(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []map[string]any:
		out := make([]any, len(x))
		for i, m := range x {
			out[i] = m
		}

		return out, true
	case nil, string, []string:
		return nil, false
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}

	return out, true
}

// siteAssets returns the assets whose paths a field names, in order, with
// their public URLs; a path that is not a valid asset path is left out.
func (c *CMS) siteAssets(ctx context.Context, paths []string) ([]SiteAsset, error) {
	var out []SiteAsset
	for _, p := range paths {
		if content.CheckAssetPath(p, "path", false) != nil {
			continue
		}
		a, err := c.siteAsset(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}

	return out, nil
}

// propsWalker builds what an Inertia page receives of an owner's values:
// the data, with dates formatted and the sets switched off left out, and
// the HTML of each markdown field.
type propsWalker struct {
	o *siteOwner
	// html holds rendered Markdown by value path in the data that is sent
	// (so "blocks.1.body" is the second block that is sent), and not by
	// the stored position.
	html map[string]any
}

// props returns the data and the HTML an Inertia page receives for values
// of fields; see [ShowPage]. The value paths in html are paths into data.
func (o *siteOwner) props(fields []content.Field, data map[string]any) (map[string]any, map[string]any, error) {
	w := &propsWalker{o: o, html: map[string]any{}}
	out, err := w.object(fields, data, "", "")
	if err != nil {
		return nil, nil, err
	}
	for _, f := range fields {
		if _, ok := w.html[f.Handle]; !ok && f.Type == "markdown" {
			w.html[f.Handle] = ""
		}
	}

	return out, w.html, nil
}

// object returns obj's values for the page. outPath is where obj is in the
// data that is sent, and storedPath where it is in the stored data.
func (w *propsWalker) object(fields []content.Field, obj map[string]any, outPath, storedPath string) (map[string]any, error) {
	out := make(map[string]any, len(obj))
	known := make(map[string]content.Field, len(fields))
	for _, f := range fields {
		known[f.Handle] = f
	}
	for k, v := range obj {
		if v == nil {
			out[k] = nil
			continue
		}
		f, ok := known[k]
		if !ok {
			if t, isTime := v.(time.Time); isTime {
				v = formatDate(t, true)
			}
			out[k] = v
			continue
		}
		nv, keep, err := w.value(f, v, content.JoinPath(outPath, k), content.JoinPath(storedPath, k))
		if err != nil {
			return nil, err
		}
		if keep {
			out[k] = nv
		}
	}

	return out, nil
}

// value returns a field's value for the page, and false when the page
// does not get it.
func (w *propsWalker) value(f content.Field, v any, outPath, storedPath string) (any, bool, error) {
	shape, compound := w.o.compound(f)
	if !compound {
		return w.leaf(f, v, outPath, storedPath)
	}
	if shape == content.ShapeGroup {
		obj, ok := objectOf(v)
		if !ok {
			w.o.mismatch(storedPath, "holds %T, not a group of values", v)

			return nil, false, nil
		}
		out, err := w.object(f.Fields, obj, outPath, storedPath)

		return out, err == nil, err
	}
	items, ok := listOf(v)
	if !ok {
		w.o.mismatch(storedPath, "holds %T, not a list", v)

		return nil, false, nil
	}
	out := make([]any, 0, len(items))
	for i, item := range items {
		stored := content.JoinPath(storedPath, strconv.Itoa(i))
		obj, ok := objectOf(item)
		if !ok {
			w.o.mismatch(stored, "holds %T, not an object", item)
			continue
		}
		fields := f.Fields
		if shape == content.ShapeReplicator {
			if isDisabled(obj) {
				continue
			}
			set, ok := setOf(&f, obj)
			if !ok {
				w.o.skipUnknownSet(stored, f.Handle, obj)
				continue
			}
			fields = set.Fields
		}
		row, err := w.object(fields, obj, content.JoinPath(outPath, strconv.Itoa(len(out))), stored)
		if err != nil {
			return nil, false, err
		}
		out = append(out, row)
	}

	return out, true, nil
}

// leaf returns a value that holds no other values.
func (w *propsWalker) leaf(f content.Field, v any, outPath, storedPath string) (any, bool, error) {
	switch {
	case f.Type == "markdown":
		html, err := w.o.html(f, storedPath, v)
		if err != nil {
			return nil, false, err
		}
		w.html[outPath] = string(html)
	case f.Type == "date":
		if t, ok := v.(time.Time); ok {
			withTime, _ := f.Config["time"].(bool)

			return formatDate(t, withTime), true, nil
		}
	}
	if t, ok := v.(time.Time); ok {
		return formatDate(t, true), true, nil
	}

	return v, true, nil
}
