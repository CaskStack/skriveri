package skriveri

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/markdown"
)

// errNotRegistered is returned by the public site's helpers when the CMS
// was never installed in an application.
var errNotRegistered = errors.New("skriveri: the CMS has not been registered: list skriveri.New() in your application's packages")

// siteState is what the public site keeps on a CMS. Register builds it
// afresh, so it belongs to one application.
type siteState struct {
	markdown *markdown.Renderer

	mu sync.Mutex
	// missingViews are the block views the site looked for and did not
	// find, by file, with what to tell about them.
	missingViews map[string]string
}

// SiteCollection is a collection as the public site's views see it.
type SiteCollection struct {
	// Handle identifies the collection, such as "blog".
	Handle string
	// Title is the collection's title, or its handle made readable.
	Title string
	// Route is the collection's URL pattern, such as "/blog/{slug}", or
	// empty.
	Route string
	// Dated is true for a collection whose entries have a publication
	// date.
	Dated bool
}

func siteCollection(col *content.Collection) SiteCollection {
	return SiteCollection{Handle: col.Handle, Title: collectionTitle(col), Route: col.Route, Dated: col.Dated}
}

// SiteEntry is an entry as the public site's views see it. Its fields and
// methods are a stable API for templates:
//
//	<h1>{{.Entry.Title}}</h1>
//	<time>{{date "January 2, 2006" .Entry.Date}}</time>
//	{{.Entry.Content}}
//	{{range .Entry.Related "related"}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
//
// Don't change Data: it is the stored entry's own map.
type SiteEntry struct {
	// ID is the entry's ULID.
	ID string
	// Collection is the handle of the entry's collection.
	Collection string
	// Slug identifies the entry in its collection and in URLs.
	Slug string
	// Title is the entry's "title" field, or its slug when it has none.
	Title string
	// URL is the entry's path, such as "/blog/hello-world", built from its
	// collection's route pattern; it is empty when the collection has no
	// route, or the pattern names a value the entry does not have. See
	// [CMS.EntryURL].
	URL string
	// Breadcrumbs lists the root page through this page in a tree collection.
	Breadcrumbs []Breadcrumb
	slugPath    string
	// Status is the entry's status; the public site shows only published
	// entries.
	Status content.Status
	// Date is the entry's publication date, or the zero time.
	Date time.Time
	// UpdatedAt is when the entry last changed.
	UpdatedAt time.Time
	// Data holds the entry's normalised field values by handle: strings,
	// booleans, int64s, time.Times, and lists of strings.
	Data map[string]any

	entry *content.Entry
	bp    *content.Blueprint
	p     *presenter
}

// Entry returns the stored entry.
func (e *SiteEntry) Entry() *content.Entry {
	return e.entry
}

// Get returns the value of a field, or of a built-in attribute such as
// "slug" or "date", or nil when the entry has none.
func (e *SiteEntry) Get(handle string) any {
	v, _ := e.entry.Value(handle)

	return v
}

// HTML returns a field's value as HTML. A markdown field is rendered from
// Markdown (raw HTML in it is left out unless Config.UnsafeMarkdownHTML is
// on); any other field's value is escaped as text. A field without a value
// is empty. Rendered Markdown is cached in memory by entry, field, and
// update time, so a page does not render the same Markdown on every
// request. A group, grid, or replicator field has no HTML of its own; see
// [SiteValues.HTML].
func (e *SiteEntry) HTML(handle string) (template.HTML, error) {
	return e.values().HTML(handle)
}

// Has reports whether a field has a value.
func (e *SiteEntry) Has(handle string) bool {
	return e.values().Has(handle)
}

// Group returns the values of a group field, or nil when it has none; see
// [SiteValues.Group].
func (e *SiteEntry) Group(handle string) (*SiteValues, error) {
	return e.values().Group(handle)
}

// Rows returns the rows of a grid field; see [SiteValues.Rows].
func (e *SiteEntry) Rows(handle string) ([]*SiteValues, error) {
	return e.values().Rows(handle)
}

// Blocks returns the enabled sets of a replicator field; see
// [SiteValues.Blocks].
func (e *SiteEntry) Blocks(handle string) ([]*SiteValues, error) {
	return e.values().Blocks(handle)
}

// values returns the entry's fields as SiteValues, which hold the methods
// the entry shares with the groups, rows, and blocks inside it.
func (e *SiteEntry) values() *SiteValues {
	var fields []content.Field
	if e.bp != nil {
		fields = e.bp.Fields
	}
	data := e.Data
	if e.entry != nil {
		data = e.entry.Data
	}
	o := &siteOwner{
		self:      e,
		label:     fmt.Sprintf("entry %s in collection %q", e.ID, e.Collection),
		blueprint: fmt.Sprintf("collection %q", e.Collection),
		cacheKey:  e.ID,
		updated:   e.UpdatedAt,
	}
	if e.p != nil {
		o.cms, o.ctx = e.p.cms, e.p.ctx
		o.presenter = func() (*presenter, error) { return e.p, nil }
	}

	return o.root(fields, data)
}

// Content returns the entry's "content" field as HTML; see [SiteEntry.HTML].
func (e *SiteEntry) Content() (template.HTML, error) {
	return e.HTML("content")
}

// Related returns the entries an entries (relationship) field links to, in
// the field's order, leaving out entries that no longer exist and those the
// public site doesn't show.
func (e *SiteEntry) Related(handle string) ([]*SiteEntry, error) {
	return e.values().Related(handle)
}

// stringList returns the strings in a list value, such as an entries
// field's IDs.
func stringList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case string:
		return []string{x}
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil
	}
	var out []string
	for i := range rv.Len() {
		if s, ok := rv.Index(i).Interface().(string); ok {
			out = append(out, s)
		}
	}

	return out
}

// presenter turns entries into SiteEntries for one request or render,
// remembering the collections and blueprints it has read.
type presenter struct {
	cms           *CMS
	ctx           context.Context
	now           time.Time
	includeFuture bool

	mu   sync.Mutex
	cols map[string]*content.Collection
	bps  map[string]*content.Blueprint
	// terms is what it has read of the taxonomies.
	terms termCache
}

func (c *CMS) presenter(ctx context.Context, includeFuture bool) (*presenter, error) {
	if c.site == nil {
		return nil, errNotRegistered
	}

	return &presenter{
		cms: c, ctx: ctx, now: clockNow(ctx), includeFuture: includeFuture,
		cols: map[string]*content.Collection{}, bps: map[string]*content.Blueprint{},
	}, nil
}

// collection returns a collection and its blueprint.
func (p *presenter) collection(handle string) (*content.Collection, *content.Blueprint, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if col, ok := p.cols[handle]; ok {
		return col, p.bps[handle], nil
	}
	col, err := p.cms.Collection(p.ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	bp, err := p.cms.Blueprint(p.ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	p.cols[handle], p.bps[handle] = col, bp

	return col, bp, nil
}

// entry presents one entry: with a live preview in the presenter's
// context, the previewed entry in place of its stored version.
func (p *presenter) entry(e *content.Entry) (*SiteEntry, error) {
	return p.entryIn(e, nil)
}

func (p *presenter) entryIn(e *content.Entry, indexes pageIndexes) (*SiteEntry, error) {
	e = p.cms.previewIn(p.ctx).swap(e)
	col, bp, err := p.collection(e.Collection)
	if err != nil {
		return nil, err
	}

	link, slugPath, crumbs, err := p.cms.entryLocation(p.ctx, col, e, indexes, p.includeFuture)
	if err != nil {
		return nil, err
	}
	return &SiteEntry{
		ID:          e.ID,
		Collection:  e.Collection,
		Slug:        e.Slug,
		Title:       entryTitle(e),
		URL:         link,
		slugPath:    slugPath,
		Breadcrumbs: crumbs,
		Status:      content.Status(status(e)),
		Date:        e.Date,
		UpdatedAt:   e.UpdatedAt,
		Data:        e.Data,
		entry:       e,
		bp:          bp,
		p:           p,
	}, nil
}

// entries presents a list of entries.
func (p *presenter) entries(list []*content.Entry) ([]*SiteEntry, error) {
	indexes := pageIndexes{}
	out := make([]*SiteEntry, len(list))
	for i, e := range list {
		se, err := p.entryIn(e, indexes)
		if err != nil {
			return nil, err
		}
		out[i] = se
	}

	return out, nil
}

// EntryURL returns the path of an entry on the public site, built from its
// collection's route pattern, or "" when the collection has no route or the
// pattern names a value the entry does not have.
//
// A pattern's parameters are filled from the entry: {slug} and {id}; a
// data field by its handle, such as {category}, when its value is text or a
// number; and {year}, {month}, and {day} from the entry's date in UTC
// (month and day with two digits), unless a data field has that handle.
// So "/blog/{year}/{slug}" gives "/blog/2024/hello-world".
//
// The [PublicURLer] extensions may change the path, such as to put it
// under the URL of the entry's site, or leave the entry without one.
func (c *CMS) EntryURL(ctx context.Context, e *content.Entry) (string, error) {
	return c.entryURL(ctx, e, nil)
}

// EntryURLs returns [CMS.EntryURL] for each entry, in order. On tree
// collections it reads each page tree once for the whole list, not once per
// entry, so prefer it to calling EntryURL in a loop, as a sitemap or a feed
// does.
func (c *CMS) EntryURLs(ctx context.Context, entries []*content.Entry) ([]string, error) {
	indexes := pageIndexes{}
	out := make([]string, len(entries))
	for i, e := range entries {
		u, err := c.entryURL(ctx, e, indexes)
		if err != nil {
			return nil, err
		}
		out[i] = u
	}
	return out, nil
}

func (c *CMS) entryURL(ctx context.Context, e *content.Entry, indexes pageIndexes) (string, error) {
	col, err := c.Collection(ctx, e.Collection)
	if err != nil {
		return "", err
	}

	link, _, _, err := c.entryLocation(ctx, col, e, indexes, false)
	return link, err
}

func (c *CMS) entryLocation(ctx context.Context, col *content.Collection, e *content.Entry, indexes pageIndexes, includeFuture bool) (string, string, []Breadcrumb, error) {
	if !col.Tree {
		return c.publicURL(ctx, e.Site, col, entryURL(col.Route, e)), e.Slug, nil, nil
	}
	path, crumbs, err := c.pageLocation(ctx, col, e, indexes, includeFuture)
	if err != nil || len(crumbs) == 0 {
		return "", "", nil, err
	}
	return crumbs[len(crumbs)-1].URL, path, crumbs, nil
}

// routeParam matches a route parameter, such as {slug}, {slug?}, or
// {path...}.
var routeParam = regexp.MustCompile(`\{([^{}]+)\}`)

// entryURL fills pattern's parameters from e; see [CMS.EntryURL].
func entryURL(pattern string, e *content.Entry) string {
	if pattern == "" {
		return ""
	}
	missing := false
	path := routeParam.ReplaceAllStringFunc(pattern, func(m string) string {
		name := paramName(m)
		v, ok := paramValue(e, name)
		if !ok {
			missing = true
			return ""
		}

		return url.PathEscape(v)
	})
	if missing {
		return ""
	}

	return path
}

// paramName returns a route parameter's name without braces, an optional
// mark, a wildcard's dots, or a binding column.
func paramName(m string) string {
	name := strings.Trim(m, "{}")
	name, _, _ = strings.Cut(name, ":")
	name = strings.TrimSuffix(name, "...")

	return strings.TrimSuffix(name, "?")
}

// paramValue returns the entry's value for a route parameter.
func paramValue(e *content.Entry, name string) (string, bool) {
	switch name {
	case content.AttrSlug:
		return e.Slug, e.Slug != ""
	case content.AttrID:
		return e.ID, e.ID != ""
	}
	if v, ok := e.Data[name]; ok && v != nil {
		switch x := v.(type) {
		case string:
			return x, x != ""
		case bool, time.Time:
			return "", false
		}
		switch reflect.ValueOf(v).Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return fmt.Sprint(v), true
		}

		return "", false
	}
	if e.Date.IsZero() {
		return "", false
	}
	d := e.Date.UTC()
	switch name {
	case "year":
		return fmt.Sprintf("%04d", d.Year()), true
	case "month":
		return fmt.Sprintf("%02d", int(d.Month())), true
	case "day":
		return fmt.Sprintf("%02d", d.Day()), true
	}

	return "", false
}

// props returns the JSON shape of an entry on the public site, as the
// Inertia handlers send it:
//
//	{"id", "collection", "slug", "url" (null without a route), "title",
//	 "status", "date" (RFC 3339 or null), "updated_at", "data",
//	 "html": {markdown field handle: rendered HTML}}
//
// data holds every field's value as the control panel reads it (dates as
// YYYY-MM-DD or RFC 3339), a compound field's values nested the same way,
// but without the sets of a replicator that are switched off ("enabled:
// false"), which never reach a public page. html holds every top-level
// markdown field of the blueprint, "" when the entry has no value, and
// each nested markdown field that has one, by its path in data, such as
// "blocks.0.body" for the first block that is sent.
func (e *SiteEntry) props() (map[string]any, error) {
	v := e.values()
	data, html, err := v.own.props(v.fields, v.Data)
	if err != nil {
		return nil, err
	}
	var link any
	if e.URL != "" {
		link = e.URL
	}

	props := map[string]any{
		"id":         e.ID,
		"collection": e.Collection,
		"slug":       e.Slug,
		"url":        link,
		"title":      e.Title,
		"status":     string(e.Status),
		"date":       timeOrNull(e.Date),
		"updated_at": timeOrNull(e.UpdatedAt),
		"data":       data,
		"html":       html,
	}
	if len(e.Breadcrumbs) > 0 {
		props["breadcrumbs"] = e.Breadcrumbs
	}
	return e.p.cms.presentEntry(e.p.ctx, SurfacePublic, e.entry, props), nil
}

// Shows reports whether the page that shows e would show another entry:
// one that is published and, unless the page's handler shows entries
// dated in the future ([IncludeFuture]), not dated in the future. A
// [PublicPager] uses it to link only to pages a visitor can see.
func (e *SiteEntry) Shows(other *content.Entry) bool {
	if !public(e.p.ctx, other, e.p.now, e.p.includeFuture) {
		return false
	}
	col, err := e.p.cms.Collection(e.p.ctx, other.Collection)
	if err != nil {
		return false
	}
	if !col.Tree {
		return true
	}
	path, _, err := e.p.cms.pageLocation(e.p.ctx, col, other, nil, e.p.includeFuture)
	return err == nil && path != ""
}

// SiteAsset is an asset as the public site's views see it: a file an
// entry's assets field names.
//
//	{{with .Entry.Asset "cover"}}<img src="{{.URL}}" alt="">{{end}}
type SiteAsset struct {
	// Alt and Caption are plain text supplied by an editor.
	Alt, Caption string
	// Path is relative to the assets root, such as "images/cover.jpg".
	Path string
	// Name is the file's name, such as "cover.jpg".
	Name string
	// URL is the file's public URL.
	URL string
	// MIME is the file's content type, from its extension.
	MIME string
	// Kind is "image", "video", "audio", "document", or "other", from
	// its extension.
	Kind string
	// IsImage is true for an image, for an <img> rather than a link.
	IsImage bool
}

// Assets returns the assets an assets field names, in the field's order,
// with their public URLs. It reads metadata but no media bytes. A path whose file is gone
// still has a URL, and a path that is not a valid asset path (such as one
// to a hidden file) is left out. It fails when the assets disk can't give
// public URLs.
func (e *SiteEntry) Assets(handle string) ([]SiteAsset, error) {
	return e.values().Assets(handle)
}

// Asset returns the first asset an assets field names, or nil, so
// {{with}} skips a field without one; see [SiteEntry.Assets].
func (e *SiteEntry) Asset(handle string) (*SiteAsset, error) {
	return e.values().Asset(handle)
}
