package skriveri

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/routing"
	"go.laravel.com/view"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The public site's taxonomy pages: a term's page, listing the entries
// that use it, and a taxonomy's index, listing its terms. As everywhere on
// the site, only public entries count: published, and not dated in the
// future.
//
//	route.Get("/tags", skriveri.TermIndex("tags", "tags.index"))
//	route.Get("/tags/{slug}", skriveri.ShowTerm("tags", "tags.show"))

// SiteTaxonomy is a taxonomy as the public site's views see it.
type SiteTaxonomy struct {
	// Handle identifies the taxonomy, such as "tags".
	Handle string
	// Title is the taxonomy's title, or its handle made readable.
	Title string
	// Route is the URL pattern of its terms' pages, such as
	// "/tags/{slug}", or empty.
	Route string
}

func siteTaxonomy(t *content.Taxonomy) SiteTaxonomy {
	return SiteTaxonomy{Handle: t.Handle, Title: t.TaxonomyTitle(), Route: t.Route}
}

// SiteTerm is a term as the public site's views see it:
//
//	{{range .Entry.Terms "tags"}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
//	{{range skriveriTerms "tags"}}<a href="{{.URL}}">{{.Title}} ({{.Count}})</a>{{end}}
//
// Don't change Data: it is the stored term's own map.
type SiteTerm struct {
	// Taxonomy is the handle of the term's taxonomy.
	Taxonomy string
	// Slug identifies the term.
	Slug string
	// Title is the term's title, or its slug made readable ("laravel-go"
	// is "Laravel Go").
	Title string
	// URL is the term's page, from its taxonomy's route, or empty when the
	// taxonomy has none.
	URL string
	// Count is how many public entries use the term. Only the term pages,
	// skriveriTerms, and skriveriTerm count; SiteEntry.Terms leaves it 0.
	Count int
	// Data holds the values of the taxonomy blueprint's fields, by handle;
	// it is empty for a term without stored data.
	Data map[string]any

	updatedAt time.Time
	bp        *content.Blueprint
	p         *presenter
}

// Get returns the value of one of the term's fields, or nil.
func (t *SiteTerm) Get(handle string) any {
	return t.Data[handle]
}

// HTML returns a field's value as HTML: a markdown field is rendered, as
// [SiteEntry.HTML] renders one, and any other value is escaped as text.
func (t *SiteTerm) HTML(handle string) (template.HTML, error) {
	return t.values().HTML(handle)
}

// Has reports whether a field has a value.
func (t *SiteTerm) Has(handle string) bool {
	return t.values().Has(handle)
}

// Assets returns the assets an assets field names, with their public
// URLs, as [SiteEntry.Assets] does.
func (t *SiteTerm) Assets(handle string) ([]SiteAsset, error) {
	return t.values().Assets(handle)
}

// Asset returns the first asset an assets field names, or nil.
func (t *SiteTerm) Asset(handle string) (*SiteAsset, error) {
	return t.values().Asset(handle)
}

// Related returns the entries an entries field links to; see
// [SiteEntry.Related].
func (t *SiteTerm) Related(handle string) ([]*SiteEntry, error) {
	return t.values().Related(handle)
}

// Group returns the values of a group field, or nil when it has none; see
// [SiteValues.Group].
func (t *SiteTerm) Group(handle string) (*SiteValues, error) {
	return t.values().Group(handle)
}

// Rows returns the rows of a grid field; see [SiteValues.Rows].
func (t *SiteTerm) Rows(handle string) ([]*SiteValues, error) {
	return t.values().Rows(handle)
}

// Blocks returns the enabled sets of a replicator field; see
// [SiteValues.Blocks].
func (t *SiteTerm) Blocks(handle string) ([]*SiteValues, error) {
	return t.values().Blocks(handle)
}

// Form returns the form a form field names; see [SiteEntry.Form].
func (t *SiteTerm) Form(handle string) (*SiteForm, error) {
	return t.values().Form(handle)
}

// values returns the term's fields as SiteValues, which hold the methods
// the term shares with the groups, rows, and blocks inside it.
func (t *SiteTerm) values() *SiteValues {
	var fields []content.Field
	if t.bp != nil {
		fields = t.bp.Fields
	}
	o := &siteOwner{
		self:      t,
		label:     fmt.Sprintf("term %q in taxonomy %q", t.Slug, t.Taxonomy),
		blueprint: fmt.Sprintf("taxonomy %q", t.Taxonomy),
		cacheKey:  "term\x00" + t.Taxonomy + "\x00" + t.Slug,
		updated:   t.updatedAt,
	}
	if t.p != nil {
		o.cms, o.ctx = t.p.cms, t.p.ctx
		o.presenter = func() (*presenter, error) { return t.p, nil }
	}

	return o.root(fields, t.Data)
}

// Content returns the term's "content" field as HTML; see [SiteTerm.HTML].
func (t *SiteTerm) Content() (template.HTML, error) {
	return t.HTML("content")
}

// Terms returns the terms a terms field holds, in the field's order, with
// their titles and URLs. It is an error when the entry's blueprint has no
// terms field with that handle.
func (e *SiteEntry) Terms(handle string) ([]*SiteTerm, error) {
	return e.values().Terms(handle)
}

// termCache is what a presenter has read of the taxonomies.
type termCache struct {
	mu     sync.Mutex
	taxes  map[string]*content.Taxonomy
	bps    map[string]*content.Blueprint
	stored map[string]map[string]*content.Term
	// counts are the public counts of each taxonomy's terms, read once per
	// presenter (a presenter serves one request or render).
	counts map[string]map[string]int
}

// taxonomy returns a taxonomy and its terms' blueprint.
func (p *presenter) taxonomy(handle string) (*content.Taxonomy, *content.Blueprint, error) {
	tc := &p.terms
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if t, ok := tc.taxes[handle]; ok {
		return t, tc.bps[handle], nil
	}
	s, err := p.cms.Store()
	if err != nil {
		return nil, nil, err
	}
	t, err := s.Taxonomies().Find(p.ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	bp, err := termBlueprintOf(p.ctx, s, t)
	if err != nil {
		return nil, nil, err
	}
	stored, err := s.Terms().All(p.ctx, handle)
	if err != nil {
		return nil, nil, err
	}
	if tc.taxes == nil {
		tc.taxes, tc.bps, tc.stored = map[string]*content.Taxonomy{}, map[string]*content.Blueprint{}, map[string]map[string]*content.Term{}
	}
	bySlug := make(map[string]*content.Term, len(stored))
	for _, term := range stored {
		bySlug[term.Slug] = term
	}
	tc.taxes[handle], tc.bps[handle], tc.stored[handle] = t, bp, bySlug

	return t, bp, nil
}

// term presents a term of a taxonomy, with its stored data when it has
// some, and count as its Count.
func (p *presenter) term(taxonomy, slug string, count int) (*SiteTerm, error) {
	t, bp, err := p.taxonomy(taxonomy)
	if err != nil {
		return nil, err
	}
	p.terms.mu.Lock()
	stored := p.terms.stored[taxonomy][slug]
	p.terms.mu.Unlock()
	out := &SiteTerm{Taxonomy: taxonomy, Slug: slug, Title: content.TermTitle(slug), Count: count, Data: map[string]any{}, bp: bp, p: p}
	if u, ok := termURL(t, slug).(string); ok {
		// Terms are shared by every site: a term's page is in the site the
		// page is in.
		site, err := p.cms.scopeSite(p.ctx, "")
		if err != nil {
			site = ""
		}
		out.URL = p.cms.publicURL(p.ctx, site, nil, u)
	}
	if stored != nil {
		out.Title, out.Data, out.updatedAt = stored.DisplayTitle(), stored.Data, stored.UpdatedAt
	}

	return out, nil
}

// publicTerms lists a taxonomy's terms that public entries use, with their
// counts, by title (or the most used first, with byCount).
func (p *presenter) publicTerms(taxonomy string, byCount bool, limit int) ([]*SiteTerm, error) {
	scope := publicEntries
	if p.includeFuture {
		scope = publishedEntries
	}
	opts := TermsOptions{Limit: limit}
	if byCount {
		opts.Sort, opts.Desc = TermSortCount, true
	}
	list, _, err := p.cms.terms(p.ctx, taxonomy, opts, scope)
	if err != nil {
		return nil, err
	}
	out := make([]*SiteTerm, len(list))
	for i, sum := range list {
		if out[i], err = p.term(taxonomy, sum.Slug, sum.Count); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// publicCounts returns the public count of each of a taxonomy's terms. It
// reads them once for the presenter, which serves one request or render,
// so a view that asks for many terms scans the entries once; nothing
// outlives the presenter, so no content write needs to invalidate it.
func (p *presenter) publicCounts(s storage.Store, taxonomy string) (map[string]int, error) {
	tc := &p.terms
	tc.mu.Lock()
	counts, ok := tc.counts[taxonomy]
	tc.mu.Unlock()
	if ok {
		return counts, nil
	}
	scope := publicEntries
	if p.includeFuture {
		scope = publishedEntries
	}
	counts, err := p.cms.termCounts(p.ctx, s, taxonomy, scope)
	if err != nil {
		return nil, err
	}
	tc.mu.Lock()
	if tc.counts == nil {
		tc.counts = map[string]map[string]int{}
	}
	tc.counts[taxonomy] = counts
	tc.mu.Unlock()

	return counts, nil
}

// publicTerm returns a term with its public count, or nil when it has
// neither stored data nor a public entry that uses it.
func (p *presenter) publicTerm(taxonomy, slug string) (*SiteTerm, error) {
	if _, _, err := p.taxonomy(taxonomy); err != nil {
		return nil, err
	}
	if !content.ValidSlug(slug) {
		return nil, nil
	}
	s, err := p.cms.Store()
	if err != nil {
		return nil, err
	}
	counts, err := p.publicCounts(s, taxonomy)
	if err != nil {
		return nil, err
	}
	p.terms.mu.Lock()
	stored := p.terms.stored[taxonomy][slug]
	p.terms.mu.Unlock()
	if stored == nil && counts[slug] == 0 {
		return nil, nil
	}

	return p.term(taxonomy, slug, counts[slug])
}

// TermData is the data [ShowTerm] renders its view with.
type TermData struct {
	// Term is the term the route's {slug} names.
	Term *SiteTerm
	// Taxonomy is the term's taxonomy.
	Taxonomy SiteTaxonomy
	// Entries are the public entries on the current page that use the
	// term, from every collection, the newest first.
	Entries []*SiteEntry
	// Paginator pages through the entries, as [IndexData]'s does.
	Paginator *pagination.Paginator[*SiteEntry]
	// Extra holds what a [WithData] option added, or is nil.
	Extra map[string]any
}

// TermIndexData is the data [TermIndex] renders its view with.
type TermIndexData struct {
	// Taxonomy is the taxonomy listed.
	Taxonomy SiteTaxonomy
	// Terms are the taxonomy's terms that public entries use, by title,
	// each with its Count.
	Terms []*SiteTerm
	// Extra holds what a [WithData] option added, or is nil.
	Extra map[string]any
}

// ShowTerm returns a handler that renders an application view with one term
// of a taxonomy, the one the route's {slug} names, and a page of the
// public entries that use it, from every collection whose blueprint has a
// terms field of the taxonomy, the newest first. The view receives a
// [TermData]. A term with no stored data that no public entry uses answers
// 404 Not Found, as does a page past the last. [PerPage], [WithQuery] (on
// the entries), [WithData], [IncludeFuture], and [WithoutHead] apply; the
// page's title is the term's title.
func ShowTerm(taxonomy, name string, opts ...SiteOption) web.Handler {
	o, name := siteOpts(opts), viewName(name)

	return publicHTML(o, func(r *web.Request) *web.Response {
		if o.optionalView && !view.Exists(r, name) {
			return web.Abort(http.StatusNotFound)
		}
		d, page, total, res := termPage(r, taxonomy, o)
		if res != nil {
			return res
		}
		d.Paginator = pagination.New(d.Entries, total, page)

		return publicView(r, name, d)
	})
}

// ShowTermPage is [ShowTerm] for an Inertia frontend: it renders the page
// component with the props term (slug, title, url, count, data, and html:
// each markdown field rendered), taxonomy (handle, title, route), entries
// (as [IndexPage] sends them), pagination, and those a [WithData] option
// adds.
func ShowTermPage(taxonomy, component string, opts ...SiteOption) web.Handler {
	o := siteOpts(opts)

	return withPreview(func(r *web.Request) *web.Response {
		d, page, total, res := termPage(r, taxonomy, o)
		if res != nil {
			return res
		}
		list := make([]map[string]any, len(d.Entries))
		for i, e := range d.Entries {
			item, err := e.props()
			if err != nil {
				return web.Fail(err)
			}
			list[i] = item
		}
		term, err := d.Term.props()
		if err != nil {
			return web.Fail(err)
		}
		meta, err := paginationProps(len(d.Entries), total, page)
		if err != nil {
			return web.Fail(err)
		}
		props := inertia.Props{}
		for k, v := range d.Extra {
			props[k] = v
		}
		props["term"] = term
		props["taxonomy"] = taxonomyProps(d.Taxonomy)
		props["entries"] = list
		props["pagination"] = meta

		return inertia.Render(component, props)
	})
}

// termPage reads what a term's page shows.
func termPage(r *web.Request, taxonomy string, o siteOptions) (TermData, pagination.Page, int, *web.Response) {
	page := r.Page(o.perPage)
	p, tax, res := routeTaxonomySite(r, taxonomy, o)
	if res != nil {
		return TermData{}, page, 0, res
	}
	term, err := p.publicTerm(taxonomy, r.PathValue("slug"))
	if err != nil {
		return TermData{}, page, 0, web.Fail(err)
	}
	if term == nil {
		return TermData{}, page, 0, notFound(r)
	}
	q := amend(content.EntryQuery{}, o).WithLimit(o.perPage).WithOffset(page.Offset())
	list, total, err := p.cms.termEntries(r, taxonomy, term.Slug, q, true, func(ctx context.Context, q content.EntryQuery) ([]*content.Entry, int, error) {
		return p.cms.published(ctx, q, o.includeFuture)
	}, func(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error) {
		return p.cms.publishedAll(ctx, q, o.includeFuture)
	})
	if err != nil {
		return TermData{}, page, 0, web.Fail(err)
	}
	if lastPage := max(1, (total+o.perPage-1)/o.perPage); page.Number > lastPage {
		return TermData{}, page, 0, web.Abort(http.StatusNotFound)
	}
	entries, err := p.entries(list)
	if err != nil {
		return TermData{}, page, 0, web.Fail(err)
	}
	extra, err := extraData(r, o)
	if err != nil {
		return TermData{}, page, 0, web.Fail(err)
	}
	if !o.noHead {
		h := head.Head{Title: term.Title}
		for _, handle := range []string{"description", "excerpt", "summary"} {
			if s, ok := term.Data[handle].(string); ok && strings.TrimSpace(s) != "" {
				h.Description = strings.TrimSpace(s)
				break
			}
		}
		head.Merge(r, h)
	}

	return TermData{Term: term, Taxonomy: siteTaxonomy(tax), Entries: entries, Extra: extra}, page, total, nil
}

// TermIndex returns a handler that renders an application view with a
// taxonomy's terms that public entries use, by title, each with its count.
// The view receives a [TermIndexData]. [WithData], [IncludeFuture], and
// [WithoutHead] apply; the page's title is the taxonomy's title.
func TermIndex(taxonomy, name string, opts ...SiteOption) web.Handler {
	o, name := siteOpts(opts), viewName(name)

	return publicHTML(o, func(r *web.Request) *web.Response {
		if o.optionalView && !view.Exists(r, name) {
			return web.Abort(http.StatusNotFound)
		}
		d, res := termIndex(r, taxonomy, o)
		if res != nil {
			return res
		}

		return publicView(r, name, d)
	})
}

// TermIndexPage is [TermIndex] for an Inertia frontend: it renders the page
// component with the props taxonomy (handle, title, route), terms (each
// slug, title, url, count, data, and html), and those a [WithData] option
// adds.
func TermIndexPage(taxonomy, component string, opts ...SiteOption) web.Handler {
	o := siteOpts(opts)

	return withPreview(func(r *web.Request) *web.Response {
		d, res := termIndex(r, taxonomy, o)
		if res != nil {
			return res
		}
		terms := make([]map[string]any, len(d.Terms))
		for i, t := range d.Terms {
			item, err := t.props()
			if err != nil {
				return web.Fail(err)
			}
			terms[i] = item
		}
		props := inertia.Props{}
		for k, v := range d.Extra {
			props[k] = v
		}
		props["taxonomy"] = taxonomyProps(d.Taxonomy)
		props["terms"] = terms

		return inertia.Render(component, props)
	})
}

func termIndex(r *web.Request, taxonomy string, o siteOptions) (TermIndexData, *web.Response) {
	p, tax, res := routeTaxonomySite(r, taxonomy, o)
	if res != nil {
		return TermIndexData{}, res
	}
	terms, err := p.publicTerms(taxonomy, false, 0)
	if err != nil {
		return TermIndexData{}, web.Fail(err)
	}
	extra, err := extraData(r, o)
	if err != nil {
		return TermIndexData{}, web.Fail(err)
	}
	if !o.noHead {
		head.Merge(r, head.Head{Title: tax.TaxonomyTitle()})
	}

	return TermIndexData{Taxonomy: siteTaxonomy(tax), Terms: terms, Extra: extra}, nil
}

// routeTaxonomySite returns a presenter for the request and the handler's
// taxonomy.
func routeTaxonomySite(r *web.Request, taxonomy string, o siteOptions) (*presenter, *content.Taxonomy, *web.Response) {
	p, err := From(r).presenter(r, o.includeFuture)
	if err != nil {
		return nil, nil, web.Fail(err)
	}
	tax, _, err := p.taxonomy(taxonomy)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, web.Fail(fmt.Errorf("skriveri: this route shows taxonomy %q, which does not exist: create content/taxonomies/%s.yaml (skriveri:make:taxonomy %s), or change the taxonomy the route names: %w", taxonomy, taxonomy, taxonomy, err))
	}
	if err != nil {
		return nil, nil, web.Fail(err)
	}

	return p, tax, nil
}

func taxonomyProps(t SiteTaxonomy) map[string]any {
	return map[string]any{"handle": t.Handle, "title": t.Title, "route": nullIfEmpty(t.Route)}
}

// props returns the term as an Inertia page receives it.
func (t *SiteTerm) props() (map[string]any, error) {
	html := map[string]any{}
	for _, f := range t.bp.Fields {
		if f.Type != "markdown" {
			continue
		}
		out, err := t.HTML(f.Handle)
		if err != nil {
			return nil, err
		}
		html[f.Handle] = string(out)
	}

	return map[string]any{
		"taxonomy": t.Taxonomy,
		"slug":     t.Slug,
		"title":    t.Title,
		"url":      nullIfEmpty(t.URL),
		"count":    t.Count,
		"data":     dataJSON(t.Data, t.bp),
		"html":     html,
	}, nil
}

// termSiteRoutes adds, for [CMS.Routes], a ShowTerm route for every
// taxonomy whose route has {slug}, rendering "<taxonomy>.show", and a
// TermIndex route at the route's fixed prefix, rendering
// "<taxonomy>.index"; each answers 404 until the application has its view.
func (c *CMS) termSiteRoutes(route *routing.Router, name string, opts []SiteOption) {
	taxonomies, err := c.Taxonomies(context.Background())
	if err != nil {
		panic(fmt.Errorf("skriveri: cannot add the routes of the taxonomies: %w", err))
	}
	optional := append(append([]SiteOption(nil), opts...), func(o *siteOptions) { o.optionalView = true })
	for _, t := range taxonomies {
		if !strings.Contains(t.Route, "{slug}") {
			continue
		}
		route.Get(t.Route, ShowTerm(t.Handle, t.Handle+".show", optional...)).
			Name("skriveri.site." + name + "taxonomies." + t.Handle + ".show")
		if parent := indexPath(t.Route); parent != "" {
			route.Get(parent, TermIndex(t.Handle, t.Handle+".index", optional...)).
				Name("skriveri.site." + name + "taxonomies." + t.Handle + ".index")
		}
	}
}

// termViewFuncs returns the view functions that read taxonomies:
//
//	{{range skriveriTerms "tags"}}<a href="{{.URL}}">{{.Title}}</a> ({{.Count}}){{end}}
//	{{range skriveriTerms "tags" 10}}...the ten most used...{{end}}
//	{{with skriveriTerm "tags" "go"}}<h2>{{.Title}}</h2>{{.Content}}{{end}}
func (c *CMS) termViewFuncs(ctx context.Context) template.FuncMap {
	// One presenter serves every call of this render, so its public term
	// counts are read once however many terms a view asks for.
	var (
		mu sync.Mutex
		pr *presenter
	)
	shared := func() (*presenter, error) {
		mu.Lock()
		defer mu.Unlock()
		if pr != nil {
			return pr, nil
		}
		p, err := c.presenter(ctx, false)
		if err != nil {
			return nil, err
		}
		pr = p

		return p, nil
	}

	return template.FuncMap{
		// skriveriTerms returns a taxonomy's terms that public entries
		// use, by title, each with its count; with a limit, the most used
		// that many, the most used first.
		"skriveriTerms": func(taxonomy string, limit ...int) ([]*SiteTerm, error) {
			p, err := shared()
			if err != nil {
				return nil, err
			}
			if len(limit) > 0 && limit[0] > 0 {
				return p.publicTerms(taxonomy, true, limit[0])
			}

			return p.publicTerms(taxonomy, false, 0)
		},
		// skriveriTerm returns a term with its count, or nothing when it
		// has no stored data and no public entry uses it, so {{with}}
		// skips it.
		"skriveriTerm": func(taxonomy, slug string) (*SiteTerm, error) {
			p, err := shared()
			if err != nil {
				return nil, err
			}

			return p.publicTerm(taxonomy, slug)
		},
	}
}
