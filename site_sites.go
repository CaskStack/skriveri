package skriveri

import (
	"context"
	"html/template"
	"net/http"
	"strings"

	"go.laravel.com/head"
	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
)

// The public site of an installation with several sites. Each site's
// routes are registered once per site, under the site's path prefix or
// for its host ([CMS.SiteRoutes]), with a middleware that makes the site
// the one the request works in: the handlers, the view functions, and
// the service then read that site's entries and global values.

// SiteRoutes registers routes for every site: register is called once
// per site, in the order sites.yaml lists them, with a router whose routes
// answer under the site's path prefix ("/no/blog/{slug}" for a site at
// "/no"), and only for its host when its URL is absolute, and run in that
// site. The default site's route names are the names register gives;
// another site's begin with its handle and a dot, such as "no.blog.show".
//
//	cms.SiteRoutes(route, func(route *routing.Router, site *content.Site) {
//		route.Get("/blog", skriveri.Index("blog", "blog.index")).Name("blog.index")
//		route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show")).Name("blog.show")
//	})
//
// With one site at "/", as an installation without sites.yaml has,
// register is called once with route itself. Like [CMS.Routes], it reads
// the sites when the application builds its routes: a site added to
// sites.yaml needs a restart to be routed.
func (c *CMS) SiteRoutes(route *routing.Router, register func(route *routing.Router, site *content.Site)) {
	sites := c.Sites(context.Background())
	if len(sites) == 1 && !sites[0].Absolute() && sites[0].Prefix() == "" {
		register(route, sites[0])
		return
	}
	for i, site := range sites {
		r := c.siteRouter(route, sites, site)
		if i > 0 {
			r = r.Name(site.Handle + ".")
		}
		register(r, site)
	}
}

// siteRouter returns a router whose routes answer in a site: under its
// prefix, for its host, and with the site middleware.
func (c *CMS) siteRouter(route *routing.Router, sites []*content.Site, site *content.Site) *routing.Router {
	r := route
	if host := site.Host(); host != "" {
		hostname, _, _ := strings.Cut(host, ":")
		r = r.Domain(hostname)
	}
	if p := site.Prefix(); p != "" {
		r = r.Prefix(p)
	}

	return r.Middleware(siteMiddleware{cms: c, site: site.Handle, hosts: wholeHosts(sites)})
}

// wholeHosts returns the hosts that sites with absolute URLs and no path
// own entirely.
func wholeHosts(sites []*content.Site) map[string]bool {
	out := map[string]bool{}
	for _, s := range sites {
		if s.Absolute() && s.Prefix() == "" {
			h, _, _ := strings.Cut(s.Host(), ":")
			out[strings.ToLower(h)] = true
		}
	}

	return out
}

// siteMiddleware makes a site the one a request works in. A site without
// a host of its own does not answer for a host another site owns: the
// router tries routes without a domain when a host's own do not match.
type siteMiddleware struct {
	cms   *CMS
	site  string
	hosts map[string]bool
}

// Handle implements web.Middleware.
func (m siteMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	site, err := m.cms.Site(r, m.site)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if !site.Absolute() && m.hosts[strings.ToLower(r.Hostname())] {
		return web.Abort(http.StatusNotFound)
	}

	return next(r.WithContext(context.WithValue(r.Context(), siteCtxKey{}, site.Handle)))
}

// SiteLocalization is one site's version of the page a visitor is on, for
// a language switcher and hreflang links: see [SiteEntry.Localizations]
// and the skriveriSites view function.
type SiteLocalization struct {
	// Site is the site's handle, Title its title, Locale its locale (such
	// as "nb-NO"), and Language its language (such as "nb").
	Site, Title, Locale, Language string
	// URL is the page in that site.
	URL string
	// Current is set for the site the visitor is on.
	Current bool
}

// Localizations returns the versions of the entry the public site shows,
// one per site, the entry's own included (with Current set), in the order
// sites.yaml lists the sites: only those that are published, not dated in
// the future (unless the handler shows those), and routed in their site.
// With one site, or when no other site has a version to offer, it returns
// none.
func (e *SiteEntry) Localizations() ([]SiteLocalization, error) {
	if e.locs != nil {
		return *e.locs, nil
	}
	c := e.p.cms
	out := []SiteLocalization{}
	if !c.MultiSite(e.p.ctx) {
		e.locs = &out
		return out, nil
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	col, _, err := e.p.collection(e.Collection)
	if err != nil {
		return nil, err
	}
	root := e.entry.Origin
	if root == "" {
		root = e.entry.ID
	}
	versions, err := s.Entries().Query(e.p.ctx, content.NewQuery(e.Collection).WithSite(content.AllSites).Where(content.AttrOrigin, content.Eq, root))
	if err != nil {
		return nil, err
	}
	if orig, err := s.Entries().Find(e.p.ctx, root); err == nil {
		versions = append(versions, orig)
	}
	bySite := map[string]*content.Entry{}
	for _, v := range versions {
		if public(v, e.p.now, e.p.includeFuture) {
			if _, seen := bySite[v.Site]; !seen {
				bySite[v.Site] = v
			}
		}
	}
	bySite[e.entry.Site] = e.entry
	sites, _, _ := c.siteConfig()
	for _, site := range sites {
		v, ok := bySite[siteKey(sites, site.Handle)]
		if !ok {
			continue
		}
		u := c.entryURLIn(col, v)
		if u == "" {
			continue
		}
		out = append(out, SiteLocalization{
			Site: site.Handle, Title: site.Title, Locale: site.Locale, Language: site.Language(),
			URL: u, Current: v.ID == e.entry.ID,
		})
	}
	if len(out) < 2 {
		out = []SiteLocalization{}
	}
	e.locs = &out

	return out, nil
}

// hreflangHead returns the alternate links of a page's versions: one per
// site with its locale, and x-default for the default site's, with
// absolute URLs. It is empty with fewer than two versions.
func hreflangHead(ctx context.Context, c *CMS, locs []SiteLocalization) head.Head {
	if len(locs) < 2 {
		return head.Head{}
	}
	def := c.siteHandle("")
	var h head.Head
	for _, l := range locs {
		href := absoluteURL(ctx, l.URL)
		h.Links = append(h.Links, head.Link{Rel: "alternate", Href: href, Hreflang: l.Locale})
		if l.Site == def {
			h.Links = append(h.Links, head.Link{Rel: "alternate", Href: href, Hreflang: "x-default"})
		}
		if l.Current {
			h.Meta = map[string]string{"og:locale": strings.ReplaceAll(l.Locale, "-", "_")}
		}
	}

	return h
}

// absoluteURL returns u as an absolute URL, on the request's host when it
// is a path.
func absoluteURL(ctx context.Context, u string) (out string) {
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	defer func() {
		if recover() != nil {
			out = u
		}
	}()

	return urls.To(ctx, u)
}

// siteViewFuncs returns the view functions about sites:
//
//	<html lang="{{skriveriLang}}">
//	{{range skriveriSites}}<a href="{{.URL}}"{{if .Current}} aria-current="true"{{end}}>{{.Title}}</a>{{end}}
//	{{with skriveriSite}}{{.Title}}{{end}}
func (c *CMS) siteViewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		// skriveriSite returns the site the page is in.
		"skriveriSite": func() *content.Site {
			return c.SiteFrom(ctx)
		},
		// skriveriLang returns the locale of the site the page is in, for
		// <html lang>.
		"skriveriLang": func() string {
			return c.SiteFrom(ctx).Locale
		},
		// skriveriSites returns every site, each with the URL of its home
		// page, the current one marked, for a language switcher on pages
		// that are not an entry's. An entry's page links to the entry's
		// own versions with .Entry.Localizations.
		"skriveriSites": func() []SiteLocalization {
			current := c.SiteFrom(ctx).Handle
			sites := c.Sites(ctx)
			out := make([]SiteLocalization, len(sites))
			for i, s := range sites {
				out[i] = SiteLocalization{
					Site: s.Handle, Title: s.Title, Locale: s.Locale, Language: s.Language(),
					URL: siteURL(s, "/"), Current: s.Handle == current,
				}
			}
			return out
		},
	}
}
