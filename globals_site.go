package skriveri

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"sync"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// SiteGlobal is a global set's values as the public site's views see them,
// from skriveriGlobal:
//
//	{{with skriveriGlobal "site"}}
//	  <title>{{.Get "site_name"}}</title>
//	  {{if .Has "footer"}}<footer>{{.HTML "footer"}}</footer>{{end}}
//	  {{with .Asset "logo"}}<img src="{{.URL}}" alt="">{{end}}
//	  {{range .Related "featured"}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
//	{{end}}
//
// Its methods match [SiteEntry]'s. Don't change Data: it is the stored
// values' own map.
type SiteGlobal struct {
	// Handle identifies the global set, such as "site".
	Handle string
	// Title is the set's title, or its handle made readable.
	Title string
	// UpdatedAt is when the values last changed, or the zero time when
	// they have never been saved.
	UpdatedAt time.Time
	// Data holds the values by field handle, normalised as an entry's
	// data is. It is empty when the values have never been saved.
	Data map[string]any

	bp *content.Blueprint
	// related presents the entries an entries field links to, through
	// the render's presenter.
	related func() (*presenter, error)
	cms     *CMS
	ctx     context.Context
}

// Get returns the value of a field, or nil when the set has none.
func (g *SiteGlobal) Get(handle string) any {
	return g.Data[handle]
}

// Has reports whether a field has a value. Empty values are never stored,
// so a field with a value is never empty.
func (g *SiteGlobal) Has(handle string) bool {
	v, ok := g.Data[handle]

	return ok && v != nil
}

// HTML returns a field's value as HTML, as [SiteEntry.HTML] does: a
// markdown field is rendered from Markdown, cached in memory by set, field,
// and update time; any other field's value is escaped as text.
func (g *SiteGlobal) HTML(handle string) (template.HTML, error) {
	v, ok := g.Data[handle]
	if !ok || v == nil {
		return "", nil
	}
	f, _ := g.bp.Field(handle)
	if f.Type != "markdown" {
		return template.HTML(template.HTMLEscapeString(fmt.Sprint(v))), nil
	}
	src, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("skriveri: field %q of global set %q holds %T, not Markdown text", handle, g.Handle, v)
	}
	key := "global\x00" + g.Handle + "\x00" + handle + "\x00" + g.UpdatedAt.UTC().Format(time.RFC3339Nano)

	return g.cms.site.markdown.RenderCached(key, src)
}

// Assets returns the assets an assets field names, with their public
// URLs, as [SiteEntry.Assets] does.
func (g *SiteGlobal) Assets(handle string) ([]SiteAsset, error) {
	paths := stringList(g.Data[handle])
	out := make([]SiteAsset, 0, len(paths))
	for _, p := range paths {
		if content.CheckAssetPath(p, "path", false) != nil {
			continue
		}
		a, err := g.cms.siteAsset(g.ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, nil
	}

	return out, nil
}

// Asset returns the first asset an assets field names, or nil, so {{with}}
// skips a field without one.
func (g *SiteGlobal) Asset(handle string) (*SiteAsset, error) {
	list, err := g.Assets(handle)
	if err != nil || len(list) == 0 {
		return nil, err
	}

	return &list[0], nil
}

// Related returns the entries an entries field links to, in the field's
// order, leaving out entries that no longer exist and those the public
// site doesn't show, as [SiteEntry.Related] does.
func (g *SiteGlobal) Related(handle string) ([]*SiteEntry, error) {
	ids := stringList(g.Data[handle])
	if len(ids) == 0 {
		return nil, nil
	}
	p, err := g.related()
	if err != nil {
		return nil, err
	}

	return p.related(ids)
}

// related presents the public entries with the given IDs, in order,
// leaving out those that don't exist or aren't public.
func (p *presenter) related(ids []string) ([]*SiteEntry, error) {
	var out []*SiteEntry
	for _, id := range ids {
		found, err := p.cms.Entry(p.ctx, id)
		if errors.Is(err, storage.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !public(found, p.now, p.includeFuture) {
			continue
		}
		se, err := p.entry(found)
		if err != nil {
			return nil, err
		}
		out = append(out, se)
	}

	return out, nil
}

// globalViewFuncs returns the view function skriveriGlobal, which returns
// a global set's values as a *SiteGlobal:
//
//	<title>{{(skriveriGlobal "site").Get "site_name"}}</title>
//
// A layout calls it on every page, so it is cheap: each render reads a set
// once, however often the template asks for it, and the stores keep the
// values in memory (the flat-file driver) or read one row (the database
// driver). An unknown set fails the render with an error naming it.
func (c *CMS) globalViewFuncs(ctx context.Context) template.FuncMap {
	var (
		mu    sync.Mutex
		cache = map[string]*SiteGlobal{}
		p     *presenter
	)
	presenterOnce := func() (*presenter, error) {
		mu.Lock()
		defer mu.Unlock()
		if p != nil {
			return p, nil
		}
		var err error
		p, err = c.presenter(ctx, false)

		return p, err
	}

	return template.FuncMap{
		// skriveriGlobal returns a global set's values.
		"skriveriGlobal": func(handle string) (*SiteGlobal, error) {
			mu.Lock()
			g, ok := cache[handle]
			mu.Unlock()
			if ok {
				return g, nil
			}
			if c.site == nil {
				return nil, errNotRegistered
			}
			stored, err := c.Global(ctx, handle)
			if err != nil {
				return nil, err
			}
			g = &SiteGlobal{
				Handle:    stored.Set.Handle,
				Title:     stored.Title(),
				UpdatedAt: stored.UpdatedAt,
				Data:      stored.Data,
				bp:        stored.Blueprint,
				related:   presenterOnce,
				cms:       c,
				ctx:       ctx,
			}
			mu.Lock()
			cache[handle] = g
			mu.Unlock()

			return g, nil
		},
	}
}
