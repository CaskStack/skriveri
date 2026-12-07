package skriveri

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/caskstack/skriveri/content"
)

// Sites. One installation can serve several sites or languages, listed in
// the content directory's sites.yaml (see [content.ParseSites]); the first
// is the default site. Without the file there is one site,
// [content.DefaultSiteHandle], at "/".
//
// Storage keeps the default site as an empty string, whatever its handle,
// so content written before there was a sites.yaml is the default site's
// with nothing to move. So is the Go API: an entry's Site
// ([content.Entry.Site]) and a global's Site are empty for the default
// site, and a site's handle otherwise. The JSON the control panel, the
// commands, and the tools write names every site by its handle.
//
// The site a call works in comes from its context: [CMS.WithSite] sets
// it, and without one it is the default site. A query's Site
// ([content.EntryQuery.Site]) overrides it, and [content.AllSites] spans
// every site.

// sitesFile reads sites.yaml, again whenever the file changes, so an
// edited file applies without a restart (except to the public site's
// routes, which are registered once). A missing file has no sites.
type sitesFile struct {
	path string

	mu      sync.Mutex
	modTime time.Time
	size    int64
	read    bool
	sites   []*content.Site
	// good holds the sites of the last file that could be read, which a
	// broken file leaves in use.
	good []*content.Site
	err  error
}

// load returns the sites, whether the file exists, and what is wrong with
// it. While the file is broken, the sites are those of the last good file,
// if any.
func (f *sitesFile) load() ([]*content.Site, bool, error) {
	if f == nil || f.path == "" {
		return nil, false, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fi, err := os.Stat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		f.read, f.sites, f.err = false, nil, nil
		return nil, false, nil
	}
	if err != nil {
		return f.good, true, &content.ConfigError{Kind: content.KindSite, Handle: "sites", File: f.path, Err: err}
	}
	if !f.read || !fi.ModTime().Equal(f.modTime) || fi.Size() != f.size {
		f.read, f.modTime, f.size = true, fi.ModTime(), fi.Size()
		sites, err := content.LoadSites(f.path)
		f.err = err
		if err == nil {
			f.sites, f.good = sites, sites
		} else {
			f.sites = f.good
		}
	}

	return f.sites, true, f.err
}

// sitesSource returns the sites file of a content directory.
func sitesSource(cfg Config, base string) *sitesFile {
	dir := cfg.ContentPath
	if dir == "" {
		return &sitesFile{}
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(base, dir)
	}

	return &sitesFile{path: filepath.Join(dir, content.SitesFile)}
}

// implicitSite is the one site of an installation without a sites.yaml.
func implicitSite() *content.Site {
	return &content.Site{Handle: content.DefaultSiteHandle, Title: "Default", Locale: content.DefaultLocale, URL: "/"}
}

// siteConfig returns the sites, never none, whether sites.yaml defines
// them, and what is wrong with the file.
func (c *CMS) siteConfig() (sites []*content.Site, configured bool, err error) {
	sites, configured, err = c.sites.load()
	if len(sites) == 0 {
		sites = []*content.Site{implicitSite()}
	}

	return sites, configured, err
}

// Sites returns the sites in the order sites.yaml lists them, the default
// site first; without the file, the one implicit site. While sites.yaml
// cannot be read, it returns the sites of the last version that could
// (or the implicit site), and [CMS.Problems] reports the file.
func (c *CMS) Sites(ctx context.Context) []*content.Site {
	sites, _, _ := c.siteConfig()
	out := make([]*content.Site, len(sites))
	for i, s := range sites {
		out[i] = s.Clone()
	}

	return out
}

// DefaultSite returns the default site: the first in sites.yaml, or the
// implicit one.
func (c *CMS) DefaultSite(ctx context.Context) *content.Site {
	sites, _, _ := c.siteConfig()

	return sites[0].Clone()
}

// MultiSite reports whether sites.yaml defines more than one site, as the
// control panel's site switcher and the public site's language links
// need.
func (c *CMS) MultiSite(ctx context.Context) bool {
	sites, _, _ := c.siteConfig()

	return len(sites) > 1
}

// Site returns the site with a handle, or for an empty handle the default
// site. An unknown handle is a *content.UnknownSiteError listing the
// sites there are.
func (c *CMS) Site(ctx context.Context, handle string) (*content.Site, error) {
	sites, _, _ := c.siteConfig()
	if handle == "" {
		return sites[0].Clone(), nil
	}
	for _, s := range sites {
		if s.Handle == handle {
			return s.Clone(), nil
		}
	}

	return nil, unknownSite(sites, handle)
}

func unknownSite(sites []*content.Site, handle string) *content.UnknownSiteError {
	return &content.UnknownSiteError{Site: handle, Sites: siteHandles(sites)}
}

// siteHandles returns the handles of sites.
func siteHandles(sites []*content.Site) []string {
	out := make([]string, len(sites))
	for i, s := range sites {
		out[i] = s.Handle
	}

	return out
}

// siteCtxKey is the context key of the site a call works in.
type siteCtxKey struct{}

// WithSite returns a copy of ctx in which the service layer works in the
// site with a handle: queries without a site of their own select its
// entries, new entries are created in it, and globals are read and saved
// in it. An empty handle means the default site. An unknown handle is a
// *content.UnknownSiteError, with ctx returned unchanged.
func (c *CMS) WithSite(ctx context.Context, handle string) (context.Context, error) {
	site, err := c.Site(ctx, handle)
	if err != nil {
		return ctx, err
	}

	return context.WithValue(ctx, siteCtxKey{}, site.Handle), nil
}

// SiteFrom returns the site ctx works in: the one [CMS.WithSite] set, or
// the default site. A site that sites.yaml no longer defines is the
// default site.
func (c *CMS) SiteFrom(ctx context.Context) *content.Site {
	sites, _, _ := c.siteConfig()
	if h := contextSite(ctx); h != "" {
		for _, s := range sites {
			if s.Handle == h {
				return s.Clone()
			}
		}
	}

	return sites[0].Clone()
}

// contextSite returns the handle WithSite put in ctx, or "".
func contextSite(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	h, _ := ctx.Value(siteCtxKey{}).(string)

	return h
}

// siteKey returns the storage form of a site's handle: empty for the
// default site.
func siteKey(sites []*content.Site, handle string) string {
	if handle == sites[0].Handle {
		return ""
	}

	return handle
}

// siteHandle returns the handle of a site in its storage form: the
// default site's handle for an empty key.
func (c *CMS) siteHandle(key string) string {
	if key != "" {
		return key
	}
	sites, _, _ := c.siteConfig()

	return sites[0].Handle
}

// resolveSite returns the storage form of the site a call names, for the
// actor in ctx: an empty site is the context's site, a handle that site,
// and [content.AllSites] every site, which needs access to each. An
// unknown handle is a *content.UnknownSiteError, and a site the actor may
// not work in a *ForbiddenError.
func (c *CMS) resolveSite(ctx context.Context, site string) (string, error) {
	sites, _, _ := c.siteConfig()
	if site == content.AllSites {
		set, err := c.permissionsOf(ctx)
		if err != nil {
			return "", err
		}
		for _, s := range sites {
			if set != nil && !set.CanSite(s.Handle, sites[0].Handle) {
				return "", &ForbiddenError{Permission: content.PermAccessSites, Site: s.Handle, Action: "access"}
			}
		}
		return content.AllSites, nil
	}
	handle := site
	if handle == "" {
		handle = contextSite(ctx)
		if handle == "" {
			handle = sites[0].Handle
		}
	}
	if !slices.ContainsFunc(sites, func(s *content.Site) bool { return s.Handle == handle }) {
		return "", unknownSite(sites, handle)
	}
	if err := c.allowSite(ctx, handle); err != nil {
		return "", err
	}

	return siteKey(sites, handle), nil
}

// allowSite checks that the actor in ctx may work in the site with a
// handle.
func (c *CMS) allowSite(ctx context.Context, handle string) error {
	set, err := c.permissionsOf(ctx)
	if err != nil || set == nil {
		return err
	}
	sites, _, _ := c.siteConfig()
	if set.CanSite(handle, sites[0].Handle) {
		return nil
	}

	return &ForbiddenError{Permission: content.SitePermission(handle), Site: handle, Action: "access"}
}

// allowKey is allowSite for a site in its storage form.
func (c *CMS) allowKey(ctx context.Context, key string) error {
	return c.allowSite(ctx, c.siteHandle(key))
}

// AccessibleSites returns the sites the actor in ctx may work in, in
// order: every site for a context without an actor or a super actor; for
// one whose roles give no site permission, the default site only.
func (c *CMS) AccessibleSites(ctx context.Context) []*content.Site {
	var out []*content.Site
	for _, s := range c.Sites(ctx) {
		if c.allowSite(ctx, s.Handle) == nil {
			out = append(out, s)
		}
	}

	return out
}

// scopeQuery returns q with its site resolved for the actor in ctx; see
// resolveSite.
func (c *CMS) scopeQuery(ctx context.Context, q content.EntryQuery) (content.EntryQuery, error) {
	key, err := c.resolveSite(ctx, q.Site)
	if err != nil {
		return q, err
	}
	q.Site = key

	return q, nil
}

// siteURL returns where a path on a site is: path under the site's
// prefix, and for a site with an absolute URL, an absolute URL. An empty
// path stays empty.
func siteURL(s *content.Site, path string) string {
	if path == "" || s == nil {
		return path
	}
	p := s.Prefix()
	switch {
	case p == "":
		p = path
	case path != "/":
		p += path
	}
	if !s.Absolute() {
		return p
	}
	u, err := url.Parse(s.URL)
	if err != nil {
		return p
	}

	return u.Scheme + "://" + u.Host + p
}

// siteOf returns the site with a key in its storage form, or nil when
// sites.yaml does not define it.
func (c *CMS) siteOf(key string) *content.Site {
	sites, _, _ := c.siteConfig()
	if key == "" {
		return sites[0]
	}
	for _, s := range sites {
		if s.Handle == key {
			return s
		}
	}

	return nil
}

// notInSite is the validation problem of saving content in a site that
// its collection or global set is not in.
func notInSite(kind, handle, site string, sites []string, def, file string) content.FieldError {
	in := sites
	if len(in) == 0 {
		in = []string{def}
	}

	return content.FieldError{
		Field:  content.AttrSite,
		Rule:   "site",
		Params: map[string]any{"site": site, "sites": in},
		Message: fmt.Sprintf("%s %q is not in site %q: it is in %s; save it in one of those, or add %s to the sites in %s",
			kind, handle, site, strings.Join(in, ", "), site, file),
	}
}
