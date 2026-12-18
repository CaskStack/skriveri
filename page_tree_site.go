package skriveri

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Breadcrumb is one page in a root-to-page trail, including the page itself.
type Breadcrumb struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// pageIndex belongs to one read of a collection in a single site. Build
// parents from the raw definition: a dangling parent must hide its children,
// not silently turn them into root pages.
type pageIndex struct {
	parent map[string]string
	loaded map[string]*content.Entry
}

// pageIndexes is local to a single list, never shared between requests.
// A nil map performs a one-off lookup without caching the index.
type pageIndexes map[[2]string]*pageIndex

func (indexes pageIndexes) lookup(ctx context.Context, c *CMS, e *content.Entry) (*pageIndex, error) {
	key := [2]string{e.Collection, e.Site}
	if idx := indexes[key]; idx != nil {
		return idx, nil
	}
	idx, err := c.pageIndex(ctx, e.Collection, e.Site)
	if err == nil && indexes != nil {
		indexes[key] = idx
	}
	return idx, err
}

func (c *CMS) pageIndex(ctx context.Context, collection, site string) (*pageIndex, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	index := &pageIndex{parent: make(map[string]string), loaded: make(map[string]*content.Entry)}
	tree, err := s.PageTrees().Find(ctx, collection, site)
	if errors.Is(err, storage.ErrNotFound) {
		return index, nil
	}
	if err != nil {
		return nil, err
	}
	var walk func([]content.PageTreeItem, string)
	walk = func(items []content.PageTreeItem, parent string) {
		for _, item := range items {
			index.parent[item.Entry] = parent
			walk(item.Children, item.Entry)
		}
	}
	walk(tree.Items, "")
	return index, nil
}

// trail returns nil when an ancestor is hidden. Callers decide visibility
// of the leaf separately so a preview can show just that unsaved page.
func (idx *pageIndex) trail(ctx context.Context, c *CMS, e *content.Entry, includeFuture bool) ([]*content.Entry, error) {
	pages := []*content.Entry{e}
	for id := idx.parent[e.ID]; id != ""; id = idx.parent[id] {
		ancestor, ok := idx.loaded[id]
		if !ok {
			var err error
			ancestor, err = c.Entry(ctx, id)
			if errors.Is(err, storage.ErrNotFound) {
				ancestor = nil
			} else if err != nil {
				return nil, err
			}
			idx.loaded[id] = ancestor
		}
		if ancestor == nil || ancestor.Site != e.Site || ancestor.Collection != e.Collection || !public(ctx, ancestor, clockNow(ctx), includeFuture) {
			return nil, nil
		}
		pages = append(pages, ancestor)
	}
	slices.Reverse(pages)
	return pages, nil
}

// pageLocation returns the unprefixed slug path for matching and a trail
// with public URLs as rewritten by the website's extensions.
func (c *CMS) pageLocation(ctx context.Context, col *content.Collection, e *content.Entry, indexes pageIndexes, includeFuture bool) (string, []Breadcrumb, error) {
	idx, err := indexes.lookup(ctx, c, e)
	if err != nil {
		return "", nil, err
	}
	pages, err := idx.trail(ctx, c, e, includeFuture)
	if err != nil || len(pages) == 0 {
		return "", nil, err
	}
	var path string
	crumbs := make([]Breadcrumb, 0, len(pages))
	for _, page := range pages {
		if path != "" {
			path += "/"
		}
		path += page.Slug
		link := c.publicURL(ctx, e.Site, col, strings.Replace(col.Route, "{slug}", path, 1))
		crumbs = append(crumbs, Breadcrumb{ID: page.ID, Title: entryTitle(page), URL: link})
	}
	return path, crumbs, nil
}

// Breadcrumbs returns the root-to-entry path of a page in a tree collection.
// Flat collections and pages with a hidden ancestor have no trail.
func (c *CMS) Breadcrumbs(ctx context.Context, e *content.Entry) ([]Breadcrumb, error) {
	col, err := c.Collection(ctx, e.Collection)
	if err != nil || !col.Tree {
		return nil, err
	}
	if err := c.checkSite(ctx, e.Site); err != nil {
		return nil, err
	}
	_, crumbs, err := c.pageLocation(ctx, col, e, nil, false)
	return crumbs, err
}

// BreadcrumbTrails returns [CMS.Breadcrumbs] for each entry, in order. It
// reads each page tree once for the whole list, not once per entry.
func (c *CMS) BreadcrumbTrails(ctx context.Context, entries []*content.Entry) ([][]Breadcrumb, error) {
	indexes := pageIndexes{}
	out := make([][]Breadcrumb, len(entries))
	for i, e := range entries {
		col, err := c.Collection(ctx, e.Collection)
		if err != nil {
			return nil, err
		}
		if !col.Tree {
			continue
		}
		if err := c.checkSite(ctx, e.Site); err != nil {
			return nil, err
		}
		_, out[i], err = c.pageLocation(ctx, col, e, indexes, false)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// leafSlug validates every segment before issuing a query.
func leafSlug(path string, tree bool) string {
	if !tree && strings.Contains(path, "/") {
		return ""
	}
	var leaf string
	for segment := range strings.SplitSeq(path, "/") {
		if !content.ValidSlug(segment) {
			return ""
		}
		leaf = segment
	}
	return leaf
}

// PublishedByPath resolves a stored public page by its complete slug path,
// excluding the collection prefix. It never substitutes unsaved previews.
func (c *CMS) PublishedByPath(ctx context.Context, collection, slugPath string) (*content.Entry, error) {
	col, err := c.Collection(ctx, collection)
	if err != nil {
		return nil, err
	}
	missing := &storage.NotFoundError{Kind: "entry", Key: collection + "/" + slugPath}
	slug := leafSlug(slugPath, col.Tree)
	if slug == "" {
		return nil, missing
	}
	e, err := c.EntryBySlug(ctx, collection, slug)
	if err != nil {
		return nil, err
	}
	if !public(ctx, e, clockNow(ctx), false) {
		return nil, missing
	}
	if col.Tree {
		path, _, err := c.pageLocation(ctx, col, e, nil, false)
		if err != nil {
			return nil, err
		}
		if path != slugPath {
			return nil, missing
		}
	}
	return e, nil
}

// visiblePages filters before pagination, including when a query selects
// children but not their parents, or spans several sites.
func (c *CMS) visiblePages(ctx context.Context, entries []*content.Entry, includeFuture bool) ([]*content.Entry, error) {
	indexes := pageIndexes{}
	visible := entries[:0:0]
	for _, e := range entries {
		idx, err := indexes.lookup(ctx, c, e)
		if err != nil {
			return nil, err
		}
		pages, err := idx.trail(ctx, c, e, includeFuture)
		if err != nil {
			return nil, err
		}
		if len(pages) > 0 {
			visible = append(visible, e)
		}
	}
	return visible, nil
}

// PublicPageTree returns the site's ordered public pages for a tree
// collection. A hidden parent hides its entire branch.
func (c *CMS) PublicPageTree(ctx context.Context, collection string) ([]NavigationLink, error) {
	tree, err := c.PageTree(ctx, collection)
	if err != nil {
		return nil, err
	}
	col, err := c.Collection(ctx, collection)
	if err != nil {
		return nil, err
	}
	entries, err := c.Entries(ctx, content.NewQuery(collection).WithStatus(content.StatusPublished))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*content.Entry, len(entries))
	for _, e := range visibleOnly(ctx, entries, clockNow(ctx)) {
		byID[e.ID] = e
	}
	var walk func([]content.PageTreeItem, string) []NavigationLink
	walk = func(items []content.PageTreeItem, prefix string) []NavigationLink {
		out := make([]NavigationLink, 0, len(items))
		for _, item := range items {
			e := byID[item.Entry]
			if e == nil {
				continue
			}
			path := prefix + e.Slug
			link := c.publicURL(ctx, e.Site, col, strings.Replace(col.Route, "{slug}", path, 1))
			if link == "" {
				continue
			}
			out = append(out, NavigationLink{Label: entryTitle(e), URL: link, Children: walk(item.Children, path+"/")})
		}
		return out
	}
	return walk(tree.Items, ""), nil
}
