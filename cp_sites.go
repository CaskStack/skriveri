package skriveri

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"

	"go.laravel.com/cookie"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The control panel of an installation with several sites. The panel
// works in one site at a time: the one the site switcher picked, which
// the ?site= query parameter names and a cookie remembers. Lists,
// searches, pickers, and globals are that site's; an entry's page is in
// the entry's site. With one site, none of this shows, and the panel's
// props and URLs are as they were before sites.

// siteCookie is the cookie that remembers the panel's site.
const siteCookie = "skriveri_site"

// panelSite makes the site the panel's user works in the one each panel
// request works in: the site ?site= names, or else the one the cookie
// remembers, or else the first the user may work in. Naming a site
// remembers it. A site the user may not work in, or that sites.yaml does
// not define, is passed over. With one site it does nothing.
type panelSite struct {
	cms *CMS
}

// Handle implements web.Middleware.
func (m panelSite) Handle(r *web.Request, next web.Next) *web.Response {
	c := m.cms
	if !c.MultiSite(r) {
		return next(r)
	}
	sites := c.AccessibleSites(r)
	has := func(h string) bool {
		return h != "" && slices.ContainsFunc(sites, func(s *content.Site) bool { return s.Handle == h })
	}
	asked, remembered := r.URL.Query().Get("site"), r.CookieValue(siteCookie)
	var site string
	switch {
	case has(asked):
		site = asked
	case has(remembered):
		site = remembered
	case len(sites) > 0:
		site = sites[0].Handle
	default:
		return next(r)
	}
	res := next(r.WithContext(context.WithValue(r.Context(), siteCtxKey{}, site)))
	if res != nil && has(asked) && asked != remembered {
		ck := cookie.Forever(siteCookie, site)
		ck.Path = c.cfg.ControlPanelPath
		if ck.Path == "" {
			ck.Path = "/"
		}
		ck.SameSite = http.SameSiteLaxMode
		res = res.WithCookie(ck)
	}

	return res
}

// siteJSON returns a site as the panel's contract describes it.
func siteJSON(s *content.Site, def string) map[string]any {
	return map[string]any{
		"handle":  s.Handle,
		"title":   s.Title,
		"locale":  s.Locale,
		"url":     s.URL,
		"default": s.Handle == def,
	}
}

// shareSites adds the shared props of an installation with several
// sites: site, the site the panel works in, and sites, those the user
// may work in. It adds none with one site.
func (c *CMS) shareSites(r *web.Request, props map[string]any) {
	if !c.MultiSite(r) {
		return
	}
	def := c.DefaultSite(r).Handle
	props["site"] = siteJSON(c.SiteFrom(r), def)
	list := []map[string]any{}
	for _, s := range c.AccessibleSites(r) {
		list = append(list, siteJSON(s, def))
	}
	props["sites"] = list
}

// inPanelSite reports whether a collection's or global set's sites
// include the site the panel works in, with one site always.
func (c *CMS) inPanelSite(ctx context.Context, in func(handle, def string) bool) bool {
	if !c.MultiSite(ctx) {
		return true
	}

	return in(c.SiteFrom(ctx).Handle, c.DefaultSite(ctx).Handle)
}

// sitesCan returns can.sites: for each site, whether the actor may work
// in it, or nil with one site.
func (c *CMS) sitesCan(ctx context.Context, set *content.PermissionSet) map[string]bool {
	if !c.MultiSite(ctx) {
		return nil
	}
	def := c.DefaultSite(ctx).Handle
	out := map[string]bool{}
	for _, s := range c.Sites(ctx) {
		out[s.Handle] = set.CanSite(s.Handle, def)
	}

	return out
}

// entrySiteRedirect returns, for a GET of an entry's page in another site
// than the panel's, a redirect to the page in the entry's site, which
// switches the panel to it; otherwise nil.
func (c *CMS) entrySiteRedirect(r *web.Request, e *content.Entry) *web.Response {
	if r.Method != http.MethodGet || !c.MultiSite(r) {
		return nil
	}
	site := c.siteHandle(e.Site)
	if site == c.SiteFrom(r).Handle {
		return nil
	}

	return web.RedirectRoute("skriveri.entries.edit", "collection", e.Collection, "entry", e.ID, "site", site)
}

// localizationProps returns the edit page's props about an entry's
// versions in other sites, or nil with one site: localizations, the entry
// and its versions, one per site, and localize_to, the sites a version
// may be created in.
func (c *CMS) localizationProps(r *web.Request, col *content.Collection, e *content.Entry) (map[string]any, error) {
	if !c.MultiSite(r) {
		return nil, nil
	}
	locs, err := c.Localizations(r, e.ID)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	list := make([]map[string]any, 0, len(locs))
	for _, l := range locs {
		have[l.Site] = true
		title := l.Site
		if s, err := c.Site(r, l.Site); err == nil {
			title = s.Title
		}
		list = append(list, map[string]any{
			"site":     l.Site,
			"title":    title,
			"locale":   l.Locale,
			"id":       l.Entry.ID,
			"slug":     l.Entry.Slug,
			"status":   status(l.Entry),
			"original": l.Original,
			"current":  l.Entry.ID == e.ID,
			"url":      stringOrNull(l.URL),
			"cp_url":   fmt.Sprintf("%s/collections/%s/%s?site=%s", c.cfg.ControlPanelPath, col.Handle, l.Entry.ID, l.Site),
		})
	}
	def := c.DefaultSite(r).Handle
	to := []map[string]any{}
	for _, s := range c.AccessibleSites(r) {
		if !have[s.Handle] && col.InSite(s.Handle, def) {
			to = append(to, map[string]any{"handle": s.Handle, "title": s.Title})
		}
	}

	return map[string]any{"localizations": list, "localize_to": to}, nil
}

// stringOrNull returns s, or nil when it is empty.
func stringOrNull(s string) any {
	if s == "" {
		return nil
	}

	return s
}

// entriesLocalize answers POST /collections/{collection}/{entry}/localize
// with a JSON body {"site": "no"}: it creates the entry's version in the
// site, a draft copy of the original, and goes to its page in that site.
func (c *CMS) entriesLocalize(r *web.Request) *web.Response {
	col, e, res := c.routeEntry(r)
	if res != nil {
		return res
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	var p struct {
		Site string `json:"site"`
	}
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&p); err != nil {
		return web.Abortf(http.StatusBadRequest, `The request body must be a JSON object such as {"site": "no"}: %v`, err)
	}
	var invalid validation.Errors
	if p.Site == "" {
		invalid.Add(content.AttrSite, "Choose the site to translate this entry for.")
		return invalidResponse(r, invalid)
	}
	loc, err := c.LocalizeEntry(c.panelChange(r, ""), e.ID, p.Site)
	var exists *content.LocalizationExistsError
	var unknown *content.UnknownSiteError
	var verr *content.ValidationError
	if ferr := asForbidden(err); ferr != nil {
		return forbidden(r, ferr)
	}
	switch {
	case errors.As(err, &exists):
		invalid.Add(content.AttrSite, sentence(exists.Message()))
		return invalidResponse(r, invalid)
	case errors.As(err, &unknown):
		invalid.Add(content.AttrSite, sentence(unknown.Message()))
		return invalidResponse(r, invalid)
	case errors.As(err, &verr):
		for _, fe := range verr.Errors {
			if len(invalid.Messages(content.AttrSite)) == 0 {
				invalid.Add(content.AttrSite, sentence(fe.Message))
			}
		}
		return invalidResponse(r, invalid)
	case errors.Is(err, storage.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case err != nil:
		return web.Fail(err)
	}
	title := p.Site
	if s, err := c.Site(r, p.Site); err == nil {
		title = s.Title
	}
	inertia.Flash(r, "success", fmt.Sprintf("Created a draft for %s. Translate it, then publish it.", title))

	return web.RedirectRoute("skriveri.entries.edit", "collection", col.Handle, "entry", loc.ID, "site", p.Site)
}

// globalSiteProps returns the globals page's props about sites, or nil
// with one site: inherited, the fields whose values are the default
// site's, and defaults, the default site's values, which a field shows
// while it has no value of its own (null in the default site). It adds
// site, the site the values are for, to the global prop.
func (c *CMS) globalSiteProps(r *web.Request, g *Global, global map[string]any) (map[string]any, error) {
	if !c.MultiSite(r) {
		return nil, nil
	}
	global["site"] = c.siteHandle(g.Site)
	out := map[string]any{
		"inherited": append([]string{}, g.Inherited...),
		"defaults":  nil,
	}
	if g.Site == "" {
		return out, nil
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	base, err := s.Globals().Find(r, g.Set.Handle)
	if err != nil {
		return nil, err
	}
	out["defaults"] = dataJSON(base.Data, g.Blueprint)

	return out, nil
}
