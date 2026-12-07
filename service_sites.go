package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The service layer for translations. A localisation is an entry of its
// own, in another site, whose Origin is the ID of the entry it
// translates: the original. An original and its localisations have at
// most one entry per site, and every localisation's origin is the
// original itself, never another localisation.

// targetSite returns the handle of the site a new entry with site goes
// in: site, or without one the site ctx works in.
func targetSite(ctx context.Context, sites []*content.Site, site string) string {
	if site != "" {
		return site
	}

	return cmp.Or(contextSite(ctx), sites[0].Handle)
}

// checkOrigin checks the origin of a new entry, ent, whose site is set,
// and reports what is wrong with fail.
func (c *CMS) checkOrigin(ctx context.Context, s storage.Store, ent *content.Entry, fail func(field, rule, message string)) error {
	orig, err := s.Entries().Find(ctx, ent.Origin)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		fail(content.AttrOrigin, "exists", fmt.Sprintf("origin %s is not an entry: use the ID of the entry this one translates", ent.Origin))
		return nil
	case err != nil:
		return err
	case orig.Collection != ent.Collection:
		fail(content.AttrOrigin, "collection", fmt.Sprintf("origin %s is an entry of collection %q, not %q: a localisation is in its original's collection", orig.ID, orig.Collection, ent.Collection))
		return nil
	case orig.Origin != "":
		fail(content.AttrOrigin, "original", fmt.Sprintf("entry %s is itself a localisation of %s: use %s as the origin", orig.ID, orig.Origin, orig.Origin))
		return nil
	case orig.Site == ent.Site:
		fail(content.AttrOrigin, "localization_exists", fmt.Sprintf("origin %s is itself in site %q: a localisation is in another site than its original", orig.ID, c.siteHandle(ent.Site)))
		return nil
	}
	loc, err := localizationIn(ctx, s, orig, ent.Site)
	if err != nil {
		return err
	}
	if loc != nil && loc.ID != ent.ID {
		fail(content.AttrOrigin, "localization_exists", (&content.LocalizationExistsError{Collection: orig.Collection, Origin: orig.ID, Site: c.siteHandle(ent.Site), Entry: loc.ID, Slug: loc.Slug}).Message())
	}

	return nil
}

// localizationIn returns the localisation of an original in a site (in
// its storage form), or nil when it has none there.
func localizationIn(ctx context.Context, s storage.Store, orig *content.Entry, site string) (*content.Entry, error) {
	q := content.NewQuery(orig.Collection).WithSite(site).Where(content.AttrOrigin, content.Eq, orig.ID).OrderBy(content.AttrID, content.Asc).WithLimit(1)
	list, err := s.Entries().Query(ctx, q)
	if err != nil || len(list) == 0 {
		return nil, err
	}

	return list[0], nil
}

// Localization is one version of an entry in one site, as
// [CMS.Localizations] lists them.
type Localization struct {
	// Site is the site's handle.
	Site string
	// Locale is the site's locale, or empty for a site that sites.yaml
	// does not define.
	Locale string
	// Entry is the entry in that site.
	Entry *content.Entry
	// Original is set for the original, which the others translate.
	Original bool
	// URL is the entry's URL on the public site, or empty when its
	// collection has no route in that site; see [CMS.EntryURL].
	URL string
}

// Localizations returns an entry's original and every localisation of
// it, whichever of them id names: one per site, in the order sites.yaml
// lists the sites, then any in sites it does not define, by handle. An
// original whose localisations are all gone lists only itself. Sites the
// actor in ctx may not work in are left out; it needs view on the
// collection.
func (c *CMS) Localizations(ctx context.Context, id string) ([]Localization, error) {
	e, err := c.Entry(ctx, id)
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	root := e
	if e.Origin != "" {
		root, err = s.Entries().Find(ctx, e.Origin)
		if errors.Is(err, storage.ErrNotFound) {
			root = nil
		} else if err != nil {
			return nil, err
		}
	}
	originID := cmp.Or(e.Origin, e.ID)
	list, err := s.Entries().Query(ctx, content.NewQuery(e.Collection).WithSite(content.AllSites).Where(content.AttrOrigin, content.Eq, originID).OrderBy(content.AttrID, content.Asc))
	if err != nil {
		return nil, err
	}
	if root != nil {
		list = append([]*content.Entry{root}, list...)
	}
	col, err := s.Collections().Find(ctx, e.Collection)
	if err != nil {
		return nil, err
	}
	sites, _, _ := c.siteConfig()
	order := func(key string) int {
		if i := slices.IndexFunc(sites, func(s *content.Site) bool { return siteKey(sites, s.Handle) == key }); i >= 0 {
			return i
		}
		return len(sites)
	}
	slices.SortStableFunc(list, func(a, b *content.Entry) int {
		return cmp.Or(cmp.Compare(order(a.Site), order(b.Site)), strings.Compare(a.Site, b.Site))
	})
	out := make([]Localization, 0, len(list))
	seen := map[string]bool{}
	for _, l := range list {
		if seen[l.Site] || c.allowKey(ctx, l.Site) != nil {
			continue
		}
		seen[l.Site] = true
		loc := Localization{Site: c.siteHandle(l.Site), Entry: l, Original: l.Origin == ""}
		if site := c.siteOf(l.Site); site != nil {
			loc.Locale = site.Locale
		}
		loc.URL = c.entryURLIn(col, l)
		out = append(out, loc)
	}

	return out, nil
}

// LocalizeEntry creates a localisation of an entry in another site, and
// returns it: a draft copy of the original's slug, date, and data, whose
// Origin is the original's ID, to be translated and published. id may
// name the original or any of its localisations. The slug is the
// original's when it is free in the site, and otherwise the original's
// followed by the site's handle (and a number, if that is taken too).
//
// It refuses with a *content.LocalizationExistsError when the original or
// a localisation of it is in the site already, with a
// *content.UnknownSiteError for a site sites.yaml does not define, and
// with a *content.ValidationError on "site" when the collection is not in
// the site. An actor in ctx needs create on the collection, and access to
// both sites. The new entry is saved through [CMS.SaveEntry], so it is
// recorded in the collection's revisions.
func (c *CMS) LocalizeEntry(ctx context.Context, id, site string) (*content.Entry, error) {
	e, err := c.Entry(ctx, id)
	if err != nil {
		return nil, err
	}
	if site == "" {
		sites, _, _ := c.siteConfig()
		return nil, fmt.Errorf("skriveri: name the site to localise entry %s in: use one of %s", id, strings.Join(siteHandles(sites), ", "))
	}
	key, err := c.resolveSite(ctx, site)
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	orig := e
	if e.Origin != "" {
		if orig, err = s.Entries().Find(ctx, e.Origin); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				return nil, fmt.Errorf("skriveri: entry %s is a localisation of %s, which does not exist any more: localise another entry, or create the entry in site %q yourself", e.ID, e.Origin, site)
			}
			return nil, err
		}
	}
	if orig.Site == key {
		return nil, &content.LocalizationExistsError{Collection: orig.Collection, Origin: orig.ID, Site: c.siteHandle(key), Entry: orig.ID, Slug: orig.Slug}
	}
	loc, err := localizationIn(ctx, s, orig, key)
	if err != nil {
		return nil, err
	}
	if loc != nil {
		return nil, &content.LocalizationExistsError{Collection: orig.Collection, Origin: orig.ID, Site: c.siteHandle(key), Entry: loc.ID, Slug: loc.Slug}
	}
	slug, err := freeSlug(ctx, s, orig.Collection, key, orig.Slug, c.siteHandle(key))
	if err != nil {
		return nil, err
	}
	copied := orig.Clone()

	return c.SaveEntry(ctx, &content.Entry{
		Collection: orig.Collection,
		Site:       c.siteHandle(key),
		Origin:     orig.ID,
		Slug:       slug,
		Status:     content.StatusDraft,
		Date:       orig.Date,
		Data:       copied.Data,
	})
}

// freeSlug returns slug when no entry of the collection has it in the
// site, and otherwise slug followed by suffix, then a number.
func freeSlug(ctx context.Context, s storage.Store, collection, site, slug, suffix string) (string, error) {
	try := slug
	for n := 1; ; n++ {
		_, err := s.Entries().FindBySlugInSite(ctx, collection, site, try)
		if errors.Is(err, storage.ErrNotFound) {
			return try, nil
		}
		if err != nil {
			return "", err
		}
		if n == 1 {
			try = slug + "-" + suffix
		} else {
			try = fmt.Sprintf("%s-%s-%d", slug, suffix, n)
		}
	}
}
