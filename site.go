package skriveri

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
	"go.laravel.com/routing"
	"go.laravel.com/view"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/internal/markdown"
	"github.com/caskstack/skriveri/storage"
)

// The public site. An application declares its content routes itself, in
// routes/web.go, with the handlers below:
//
//	route.Get("/blog", skriveri.Index("blog", "blog.index"))
//	route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show"))
//
// The handlers show only public entries: published, and not dated in the
// future (see [CMS.Published]). See docs/rendering.md.

// DefaultPerPage is how many entries an index page shows unless [PerPage]
// says otherwise.
const DefaultPerPage = 20

// SiteOption changes what a public site handler shows. Pass options to
// [Show], [Index], [ShowPage], [IndexPage], and [CMS.Routes].
type SiteOption func(o *siteOptions)

type siteOptions struct {
	perPage       int
	staticTTL     time.Duration
	queries       []func(q content.EntryQuery) content.EntryQuery
	data          func(r *web.Request) (map[string]any, error)
	includeFuture bool
	head          func(r *web.Request, e *SiteEntry) head.Head
	noHead        bool
	// optionalView answers 404, not a server error, when the view does
	// not exist. CMS.Routes uses it for the index pages it adds.
	optionalView bool
}

func siteOpts(opts []SiteOption) siteOptions {
	o := siteOptions{perPage: DefaultPerPage}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}

	return o
}

// PerPage sets how many entries an index page shows; the default is
// [DefaultPerPage]. A number below 1 keeps the default.
func PerPage(n int) SiteOption {
	return func(o *siteOptions) {
		if n > 0 {
			o.perPage = n
		}
	}
}

// WithQuery narrows the entries a handler shows. fn receives the query the
// handler built (the collection's default order, and for Show the slug) and
// returns it amended, such as with a condition:
//
//	skriveri.Index("blog", "blog.index", skriveri.WithQuery(func(q content.EntryQuery) content.EntryQuery {
//		return q.Where("featured", content.Eq, true)
//	}))
//
// The handler still shows only public entries, and sets the limit and
// offset itself. Several WithQuery options apply in order.
func WithQuery(fn func(q content.EntryQuery) content.EntryQuery) SiteOption {
	return func(o *siteOptions) {
		if fn != nil {
			o.queries = append(o.queries, fn)
		}
	}
}

// WithData adds data of the application's own to what a handler renders.
// A view reads it as .Extra (such as {{.Extra.sidebar}}); an Inertia page
// receives each key as a prop, except that it cannot replace the props the
// handler sets. An error fails the request as web.Fail does.
func WithData(fn func(r *web.Request) (map[string]any, error)) SiteOption {
	return func(o *siteOptions) { o.data = fn }
}

// IncludeFuture makes a handler show entries dated in the future, which the
// public site otherwise treats as scheduled and not yet published. Drafts
// stay hidden.
func IncludeFuture() SiteOption {
	return func(o *siteOptions) { o.includeFuture = true }
}

// WithHead replaces the head metadata [Show] and [ShowPage] merge for an
// entry, which is its title and, when the entry has one, a description
// from its "description", "excerpt", or "summary" field. The returned
// head.Head is merged with head.Merge.
func WithHead(fn func(r *web.Request, e *SiteEntry) head.Head) SiteOption {
	return func(o *siteOptions) { o.head = fn }
}

// WithoutHead stops a handler from merging any head metadata, so the
// application's own (from route metadata or a middleware) stands.
func WithoutHead() SiteOption {
	return func(o *siteOptions) { o.noHead = true }
}

// ShowData is the data [Show] renders its view with.
type ShowData struct {
	// Entry is the entry the route's {slug} names.
	Entry *SiteEntry
	// Collection is the entry's collection.
	Collection SiteCollection
	// Extra holds what a [WithData] option added, or is nil.
	Extra map[string]any
}

// IndexData is the data [Index] renders its view with.
type IndexData struct {
	// Entries are the entries on the current page, in the collection's
	// default order.
	Entries []*SiteEntry
	// Collection is the collection listed.
	Collection SiteCollection
	// Paginator pages through the collection's public entries. Render its
	// links with {{template "pagination::links" .Paginator}}; it also
	// reports CurrentPage, LastPage, Total, PreviousPageURL, and
	// NextPageURL.
	Paginator *pagination.Paginator[*SiteEntry]
	// Extra holds what a [WithData] option added, or is nil.
	Extra map[string]any
}

// Show returns a handler that renders an application view with one public
// entry of a collection: the one whose slug the route's {slug} parameter
// names. The view receives a [ShowData]. A slug that names no entry, a
// draft, or an entry dated in the future answers 404 Not Found. The page's
// title is the entry's title; see [WithHead].
//
// View names use dots for directories, as web.View's do: "blog.show" is
// resources/views/blog/show.html ("blog/show" works too). When the route
// also has {id}, {year}, {month}, or {day} parameters, they must match the
// entry, as [CMS.EntryURL] fills them, or the answer is 404.
//
// Show never hides a file in the application's public directory: Laravel
// matches routes before it serves those files, so a route such as /{slug}
// matches /robots.txt too, and when no entry answers, Show serves
// public/robots.txt itself. Show checks the slug itself, so give its route
// no Where constraint on {slug}: a parameter that fails a constraint
// answers 404 before Show runs, and the file stays hidden.
func Show(collection, name string, opts ...SiteOption) web.Handler {
	o, name := siteOpts(opts), viewName(name)

	return publicHTML(o, func(r *web.Request) *web.Response {
		e, col, extra, res := showEntry(r, collection, o)
		if res != nil {
			return res
		}

		return publicView(r, name, ShowData{Entry: e, Collection: siteCollection(col), Extra: extra})
	})
}

// ShowPage is [Show] for an application whose site is an Inertia frontend:
// it renders the Inertia page component with the props entry and
// collection, and those a [WithData] option adds. The application's web
// middleware needs inertia.Middleware.
//
// entry is an object with id, collection, slug, url (null when the
// collection has no route), title, status, date (RFC 3339 or null),
// updated_at, data (every field's value), and html (each markdown field of
// the blueprint rendered to HTML, keyed by its handle). collection is an
// object with handle, title, dated, route, and blueprint. The
// [EntryPresenter] and [PublicPager] extensions may add to both.
func ShowPage(collection, component string, opts ...SiteOption) web.Handler {
	o := siteOpts(opts)

	return withPreview(func(r *web.Request) *web.Response {
		e, col, extra, res := showEntry(r, collection, o)
		if res != nil {
			return res
		}
		entry, err := e.props()
		if err != nil {
			return web.Fail(err)
		}
		props := inertia.Props{}
		for k, v := range extra {
			props[k] = v
		}
		props["entry"] = entry
		props["collection"] = collectionJSON(col)
		if err := e.p.cms.publicPage(r, e, &PublicEntryPage{Props: props}); err != nil {
			return web.Fail(err)
		}

		return inertia.Render(component, props)
	})
}

// showEntry finds the public entry a Show route names, merges its head
// metadata, and runs the WithData option.
func showEntry(r *web.Request, collection string, o siteOptions) (*SiteEntry, *content.Collection, map[string]any, *web.Response) {
	p, col, res := routeSite(r, collection, o)
	if res != nil {
		return nil, nil, nil, res
	}
	slugPath := r.PathValue("slug")
	slug := leafSlug(slugPath, col.Tree)
	if slug == "" || (col.Tree && strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f")) {
		return nil, nil, nil, notFound(r)
	}
	q := amend(content.NewQuery(col.Handle).Where(content.AttrSlug, content.Eq, slug), o)
	// A live preview is found by its previewed slug, whatever its status
	// or date; its stored version no longer answers.
	found := p.cms.previewShow(r, q)
	if found == nil {
		entries, _, err := p.cms.published(r, q.WithLimit(1).WithOffset(0), o.includeFuture)
		if err != nil {
			return nil, nil, nil, web.Fail(err)
		}
		if len(entries) == 0 || p.cms.previewHides(r, entries[0]) {
			return nil, nil, nil, notFound(r)
		}
		found = entries[0]
	}
	_, bp, err := p.collection(collection)
	if err != nil {
		return nil, nil, nil, web.Fail(err)
	}
	// Every route parameter that names something on the entry must match
	// it, so a route such as /blog/{category}/{slug} has one URL per entry.
	// Other wildcards, such as a router prefix's {lang}, are not checked.
	for _, name := range routeParams(r) {
		if !checkedParam(bp, name) {
			continue
		}
		if got := r.PathValue(name); got != "" {
			if want, _ := paramValue(found, name); got != want {
				return nil, nil, nil, notFound(r)
			}
		}
	}
	e, err := p.entry(found)
	if err != nil {
		return nil, nil, nil, web.Fail(err)
	}
	if col.Tree && e.slugPath != slugPath {
		return nil, nil, nil, notFound(r)
	}
	extra, err := extraData(r, o)
	if err != nil {
		return nil, nil, nil, web.Fail(err)
	}
	switch {
	case o.noHead:
	case o.head != nil:
		head.Merge(r, o.head(r, e))
	default:
		head.Merge(r, entryHead(e))
	}
	if err := p.cms.publicPage(r, e, &PublicEntryPage{Head: !o.noHead}); err != nil {
		return nil, nil, nil, web.Fail(err)
	}

	return e, col, extra, nil
}

// checkedParam reports whether Show compares a route parameter with the
// entry: the id, the date parts, or a field the blueprint defines.
func checkedParam(bp *content.Blueprint, name string) bool {
	switch name {
	case content.AttrSlug:
		return false
	case content.AttrID, "year", "month", "day":
		return true
	}
	_, ok := bp.Field(name)

	return ok
}

// routeParamPattern finds the wildcards in a route pattern: {name},
// {name?}, and {name...}.
var routeParamPattern = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(?:\?|\.\.\.)?\}`)

// routeParams returns the names of the wildcards in the pattern that
// matched the request.
func routeParams(r *web.Request) []string {
	var names []string
	for _, m := range routeParamPattern.FindAllStringSubmatch(r.Pattern, -1) {
		names = append(names, m[1])
	}

	return names
}

// notFound answers a Show route that names no public entry. The
// framework matches routes before it serves the files in the application's
// public directory, so a route such as /{slug} would otherwise hide
// public/robots.txt: when the request's path names a file there, it is
// served, as the framework would have served it; otherwise the answer is
// 404 Not Found.
func notFound(r *web.Request) *web.Response {
	if res := publicFile(r); res != nil {
		return res
	}

	return web.Abort(http.StatusNotFound)
}

// publicFile returns the file in the application's public directory that
// the request's path names, or nil when there is none. It follows the
// framework's own rules for public files: GET and HEAD only, a clean path,
// a regular file, or a directory's index.html at the directory's path with
// a trailing slash.
func publicFile(r *web.Request) *web.Response {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return nil
	}
	requested := r.URL.Path
	if !strings.HasPrefix(requested, "/") || path.Clean(requested) != strings.TrimSuffix(requested, "/") && requested != "/" || strings.ContainsAny(requested, "\\\x00") {
		return nil
	}
	dir := config.From(r).App.PublicPath()
	name := filepath.Join(dir, filepath.FromSlash(requested))
	info, err := os.Stat(name)
	if err != nil {
		return nil
	}
	if info.IsDir() {
		index := filepath.Join(name, "index.html")
		if fi, err := os.Stat(index); err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		if !strings.HasSuffix(requested, "/") {
			location := url.URL{Path: requested + "/", RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
			if location.RawPath != "" {
				location.RawPath += "/"
			}
			return web.Redirect(location.String()).WithStatus(http.StatusMovedPermanently)
		}
		return web.File(index)
	}
	if !info.Mode().IsRegular() || strings.HasSuffix(requested, "/") {
		return nil
	}

	return web.File(name)
}

// entryHead returns an entry's default head metadata: its title, and a
// description from its description, excerpt, or summary field.
func entryHead(e *SiteEntry) head.Head {
	h := head.Head{Title: e.Title}
	for _, handle := range []string{"description", "excerpt", "summary"} {
		if s, ok := e.Data[handle].(string); ok && strings.TrimSpace(s) != "" {
			h.Description = strings.TrimSpace(s)
			break
		}
	}

	return h
}

// Index returns a handler that renders an application view with a page of
// a collection's public entries, in the collection's default order (its
// sort, or newest first for a dated collection). The page number comes from
// the ?page= query parameter, as the framework's paginators read it, with
// [DefaultPerPage] entries on a page unless [PerPage] says otherwise; a
// page past the last answers 404 Not Found, though page 1 of a collection
// with no public entries renders, empty. The view receives an [IndexData].
// The page's title is the collection's title, unless [WithoutHead] is
// given.
func Index(collection, name string, opts ...SiteOption) web.Handler {
	o, name := siteOpts(opts), viewName(name)

	return publicHTML(o, func(r *web.Request) *web.Response {
		if o.optionalView && !view.Exists(r, name) {
			return web.Abort(http.StatusNotFound)
		}
		entries, col, page, total, extra, res := indexEntries(r, collection, o)
		if res != nil {
			return res
		}

		return publicView(r, name, IndexData{
			Entries:    entries,
			Collection: siteCollection(col),
			Paginator:  pagination.New(entries, total, page),
			Extra:      extra,
		})
	})
}

// IndexPage is [Index] for an application whose site is an Inertia
// frontend: it renders the Inertia page component with the props entries
// (a list of entries, in the shape [ShowPage] describes), collection,
// pagination, and those a [WithData] option adds. pagination is the
// framework's paginator JSON without its data: current_page, last_page,
// per_page, total, from, to, links, path, and the first, last, previous,
// and next page URLs. As with Index, a page past the last answers 404. The
// application's web middleware needs inertia.Middleware.
func IndexPage(collection, component string, opts ...SiteOption) web.Handler {
	o := siteOpts(opts)

	return withPreview(func(r *web.Request) *web.Response {
		entries, col, page, total, extra, res := indexEntries(r, collection, o)
		if res != nil {
			return res
		}
		list := make([]map[string]any, len(entries))
		for i, e := range entries {
			item, err := e.props()
			if err != nil {
				return web.Fail(err)
			}
			list[i] = item
		}
		meta, err := paginationProps(len(entries), total, page)
		if err != nil {
			return web.Fail(err)
		}
		props := inertia.Props{}
		for k, v := range extra {
			props[k] = v
		}
		props["entries"] = list
		props["collection"] = collectionJSON(col)
		props["pagination"] = meta

		return inertia.Render(component, props)
	})
}

// indexEntries reads the page of public entries an Index route shows.
func indexEntries(r *web.Request, collection string, o siteOptions) ([]*SiteEntry, *content.Collection, pagination.Page, int, map[string]any, *web.Response) {
	page := r.Page(o.perPage)
	p, col, res := routeSite(r, collection, o)
	if res != nil {
		return nil, nil, page, 0, nil, res
	}
	q := amend(defaultQuery(col), o).WithLimit(o.perPage).WithOffset(page.Offset())
	list, total, err := p.cms.published(r, q, o.includeFuture)
	if err != nil {
		return nil, nil, page, 0, nil, web.Fail(err)
	}
	if lastPage := max(1, (total+o.perPage-1)/o.perPage); page.Number > lastPage {
		// Page 1 of an empty collection is a page; one past the end is not.
		return nil, nil, page, 0, nil, web.Abort(http.StatusNotFound)
	}
	entries, err := p.entries(list)
	if err != nil {
		return nil, nil, page, 0, nil, web.Fail(err)
	}
	extra, err := extraData(r, o)
	if err != nil {
		return nil, nil, page, 0, nil, web.Fail(err)
	}
	if !o.noHead {
		head.Merge(r, head.Head{Title: collectionTitle(col)})
	}

	return entries, col, page, total, extra, nil
}

// routeSite returns a presenter for the request and the handler's
// collection.
func routeSite(r *web.Request, collection string, o siteOptions) (*presenter, *content.Collection, *web.Response) {
	p, err := From(r).presenter(r, o.includeFuture)
	if err != nil {
		return nil, nil, web.Fail(err)
	}
	col, _, err := p.collection(collection)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, web.Fail(fmt.Errorf("skriveri: this route shows collection %q, which does not exist: create content/collections/%s.yaml, or change the collection the route names: %w", collection, collection, err))
	}
	if err != nil {
		return nil, nil, web.Fail(err)
	}

	return p, col, nil
}

// amend applies the WithQuery options to q.
func amend(q content.EntryQuery, o siteOptions) content.EntryQuery {
	for _, fn := range o.queries {
		q = fn(q)
	}

	return q
}

func extraData(r *web.Request, o siteOptions) (map[string]any, error) {
	if o.data == nil {
		return nil, nil
	}

	return o.data(r)
}

// paginationProps returns the framework's paginator JSON for a page
// without its items.
func paginationProps(n, total int, page pagination.Page) (map[string]any, error) {
	raw, err := json.Marshal(pagination.New(make([]struct{}, n), total, page))
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var meta map[string]any
	if err := dec.Decode(&meta); err != nil {
		return nil, err
	}
	delete(meta, "data")

	return meta, nil
}

// viewName accepts "blog/show" for the framework's "blog.show".
func viewName(name string) string {
	return strings.ReplaceAll(name, "/", ".")
}

// Routes adds a Show route for every collection whose YAML has a route
// pattern with a {slug} parameter, such as "/blog/{slug}", rendering the
// view "<collection>.show" (resources/views/<collection>/show.html). When
// the pattern is a fixed path followed by /{slug}, it also adds an Index
// route at that path ("/blog") rendering "<collection>.index", which
// answers 404 Not Found until the application has that view. A pattern of
// "/{slug}" gets no index, since "/" is the application's home page; its
// Show route also serves the files at the root of the public directory,
// such as /robots.txt, which it would otherwise hide (see [Show]).
// Patterns without {slug} are skipped. The routes are named
// skriveri.site.<collection>.show and skriveri.site.<collection>.index, and
// opts apply to every one.
//
// Taxonomies get the same: a [ShowTerm] route for every taxonomy whose
// route has {slug}, rendering "<taxonomy>.show", and a [TermIndex] route at
// its fixed prefix rendering "<taxonomy>.index", named
// skriveri.site.taxonomies.<taxonomy>.show and .index. Both answer 404
// until the application has the view. Call it in routes/web.go, after the
// application's own routes:
//
//	cms.Routes(route)
//
// Routes reads the collections when the application builds its routes, at
// startup, so it opens the content store then. Adding a collection, or
// changing a collection's route, takes effect when the application
// restarts; entries need no restart. It panics, stopping the application
// from starting, when the collections cannot be read. The application needs
// the CMS value it installed, so keep it in bootstrap/app.go:
//
//	cms := skriveri.New()
//	return laravel.Options{
//		Packages: []laravel.Package{cms},
//		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
//			routes.Web(route, cfg)
//			cms.Routes(route)
//		}},
//	}
//
// For other view names, an Inertia frontend, or per-collection options,
// mount [Show] and [Index] (or [ShowPage] and [IndexPage]) explicitly.
func (c *CMS) Routes(route *routing.Router, opts ...SiteOption) {
	if c.cfg.StaticCacheTTL > 0 {
		opts = append([]SiteOption{StaticCache(c.cfg.StaticCacheTTL)}, opts...)
	}
	cols, err := c.Collections(context.Background())
	if err != nil {
		panic(fmt.Errorf("skriveri: cannot add the routes of the collections: %w", err))
	}
	register := func(route *routing.Router, name string, in func(*content.Collection) bool) {
		if c.cfg.Redirects {
			route = route.Middleware(c.RedirectMiddleware())
		}
		c.collectionRoutes(route, cols, in, name, opts)
		c.termSiteRoutes(route, name, opts)
	}
	if pr, ok := hook[PublicRouter](c); ok {
		pr.PublicRoutes(route, register)
		return
	}
	register(route, "", nil)
}

// collectionRoutes adds the routes of the collections that in selects
// (every one when in is nil), whose names have name after
// "skriveri.site.".
func (c *CMS) collectionRoutes(route *routing.Router, cols []*content.Collection, in func(*content.Collection) bool, name string, opts []SiteOption) {
	for _, col := range cols {
		if !strings.Contains(col.Route, "{slug}") || in != nil && !in(col) {
			continue
		}
		// No Where constraint on {slug}: Show checks it, and serves a file
		// of the public directory that the route would otherwise hide.
		pattern := col.Route
		if col.Tree {
			pattern = strings.Replace(pattern, "{slug}", "{slug...}", 1)
		}
		route.Get(pattern, Show(col.Handle, col.Handle+".show", opts...)).
			Name("skriveri.site." + name + col.Handle + ".show")
		if parent := indexPath(col.Route); parent != "" {
			index := append(append([]SiteOption(nil), opts...), func(o *siteOptions) { o.optionalView = true })
			route.Get(parent, Index(col.Handle, col.Handle+".index", index...)).
				Name("skriveri.site." + name + col.Handle + ".index")
		}
	}
}

// indexPath returns the path an index of a route pattern's entries lives
// at: the pattern without its last segment when that is {slug} and the
// rest has no parameters, other than "/". Otherwise it returns "".
func indexPath(pattern string) string {
	parent, last, ok := cutLast(strings.TrimSuffix(pattern, "/"))
	if !ok || last != "{slug}" || parent == "" || strings.ContainsAny(parent, "{}") {
		return ""
	}

	return parent
}

func cutLast(path string) (before, after string, ok bool) {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "", "", false
	}

	return path[:i], path[i+1:], true
}

// Markdown renders Markdown to HTML as the public site's views show it:
// GitHub Flavored Markdown, with raw HTML left out unless
// [Config.UnsafeMarkdownHTML] is on. It is what views call as
// skriveriMarkdown. It keeps what it renders in the site's Markdown
// cache, found again only for the same text.
func (c *CMS) Markdown(src string) (template.HTML, error) {
	return c.markdown(context.Background(), "", src)
}

// markdown renders src as [CMS.Markdown] does, for a render with ctx,
// caching it under key (see markdown.Renderer.RenderCached). A request
// that shows a live preview carries a mark in ctx (see previewing) that
// keeps it out of the cache.
func (c *CMS) markdown(ctx context.Context, key, src string) (template.HTML, error) {
	if c.site == nil {
		return "", errNotRegistered
	}

	return c.site.markdown.RenderCached(ctx, key, src)
}

// registerSite sets up the public site's helpers for one application: the
// Markdown renderer and its cache, and the view functions.
func (c *CMS) registerSite(app *laravel.Registrar) {
	c.site = &siteState{markdown: markdown.New(c.cfg.UnsafeMarkdownHTML)}
	app.ViewFuncs(c.viewFuncs)
	app.ViewFuncs(c.globalViewFuncs)
	app.ViewFuncs(c.blockViewFuncs)
}

// viewFuncs returns the functions every view may call to read content:
//
//	{{range skriveriEntries "blog" 5}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
//	{{with skriveriEntry "pages" "about"}}{{.Content}}{{end}}
//	{{skriveriMarkdown .Text}}
//	<img src="{{skriveriAssetURL "images/logo.png"}}" alt="">
//	{{range skriveriTerms "tags"}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
//	{{with skriveriTerm "tags" "go"}}{{.Title}}{{end}}
//
// They close over the CMS, so they belong to the application that
// installed it, and read through the render's ctx, opening the store on
// first use.
func (c *CMS) viewFuncs(ctx context.Context) template.FuncMap {
	funcs := c.termViewFuncs(ctx)
	funcs["skriveriPageTree"] = func(collection string) ([]NavigationLink, error) { return c.PublicPageTree(ctx, collection) }
	funcs["skriveriNavigation"] = func(handle string) ([]NavigationLink, error) {
		return c.PublicNavigation(ctx, handle)
	}
	for name, fn := range c.entryViewFuncs(ctx) {
		funcs[name] = fn
	}

	return funcs
}

// entryViewFuncs returns the view functions that read entries, assets,
// and Markdown.
func (c *CMS) entryViewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		// skriveriEntries returns a collection's public entries in its
		// default order, at most limit of them when a limit is given.
		"skriveriEntries": func(collection string, limit ...int) ([]*SiteEntry, error) {
			col, err := c.Collection(ctx, collection)
			if err != nil {
				return nil, err
			}
			q := defaultQuery(col)
			if len(limit) > 0 && limit[0] > 0 {
				q = q.WithLimit(limit[0])
			}
			list, _, err := c.published(ctx, q, false)
			if err != nil {
				return nil, err
			}
			p, err := c.presenter(ctx, false)
			if err != nil {
				return nil, err
			}

			return p.entries(list)
		},
		// skriveriEntry returns the public entry with a slug in a
		// collection, or nothing, so {{with}} skips it.
		"skriveriEntry": func(collection, slug string) (*SiteEntry, error) {
			e, err := c.PublishedBySlug(ctx, collection, slug)
			if errors.Is(err, storage.ErrNotFound) {
				if _, cerr := c.Collection(ctx, collection); cerr != nil {
					return nil, cerr
				}
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			p, err := c.presenter(ctx, false)
			if err != nil {
				return nil, err
			}

			return p.entry(e)
		},
		// skriveriAssetURL returns the public URL of an asset, by its
		// path relative to the assets root.
		"skriveriAssetURL": func(path string) (string, error) {
			return c.AssetURL(ctx, path)
		},
		// Sizes are selected by the template, never by public query parameters.
		"skriveriAssetVariant": func(path string, width, height int) (string, error) {
			return c.AssetVariant(ctx, path, width, height)
		},
		// skriveriMarkdown renders Markdown text to HTML, as markdown
		// fields render.
		"skriveriMarkdown": func(src any) (template.HTML, error) {
			if src == nil {
				return "", nil
			}

			return c.markdown(ctx, "", fmt.Sprint(src))
		},
	}
}
