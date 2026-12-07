package skriveri

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// siteProblems lists what is wrong with the sites, for [CMS.Problems]:
//
//   - a sites.yaml that cannot be read or is invalid (such as two sites
//     with one url);
//   - a collection or global set whose sites name a site that sites.yaml
//     does not define;
//   - entries, or a global set's values, in a site that is not defined, or
//     that their collection or set is not in;
//   - a localisation whose origin is missing, in another collection, itself
//     a localisation, or in the localisation's own site; and two
//     localisations of one original in the same site.
//
// The checks of entries read every entry only when some entry is outside
// the default site.
func (c *CMS) siteProblems(ctx context.Context, s storage.Store, configPath string, cols []*content.Collection) []Problem {
	sites, configured, err := c.siteConfig()
	var out []Problem
	if err != nil {
		msg := err.Error()
		if configured {
			msg += ": until it is fixed, the sites are those of the last version that could be read, or one default site"
		}
		out = append(out, c.problem(c.sites.path, ProblemInvalid, msg))
	}
	handles := siteHandles(sites)
	def := handles[0]
	known := func(h string) bool { return slices.Contains(handles, h) }
	use := "use " + strings.Join(handles, ", ") + ", or define the site in " + content.SitesFile
	for _, col := range cols {
		for _, h := range col.Sites {
			if !known(h) {
				out = append(out, c.problem(configFile(s, configPath, "collections", col.Handle), ProblemInvalid,
					fmt.Sprintf("skriveri: collection %q lists site %q, which is not defined: %s", col.Handle, h, use)))
			}
		}
	}
	if sets, err := s.GlobalSets().All(ctx); err == nil {
		for _, set := range sets {
			for _, h := range set.Sites {
				if !known(h) {
					out = append(out, c.problem(configFile(s, configPath, "globals", set.Handle), ProblemInvalid,
						fmt.Sprintf("skriveri: global set %q lists site %q, which is not defined: %s", set.Handle, h, use)))
				}
			}
		}
		if all, err := s.Globals().All(ctx); err == nil {
			byHandle := map[string]*content.GlobalSet{}
			for _, set := range sets {
				byHandle[set.Handle] = set
			}
			for _, v := range all {
				set := byHandle[v.Handle]
				if v.Site == "" || set == nil {
					continue
				}
				switch {
				case !known(v.Site):
					out = append(out, c.problem(c.globalSiteValuesPath(s, configPath, v.Handle, v.Site), ProblemInvalid,
						fmt.Sprintf("skriveri: global set %q has values in site %q, which is not defined, so they are never used: %s, or delete them", v.Handle, v.Site, use)))
				case !set.InSite(v.Site, def):
					out = append(out, c.problem(c.globalSiteValuesPath(s, configPath, v.Handle, v.Site), ProblemInvalid,
						fmt.Sprintf("skriveri: global set %q has values in site %q, but the set is not in that site, so they are never used: add %s to the set's sites, or delete them", v.Handle, v.Site, v.Site)))
				}
			}
		}
	}
	for _, col := range cols {
		out = append(out, c.entrySiteProblems(ctx, s, configPath, col, handles)...)
	}

	return out
}

// entrySiteProblems lists the site problems of a collection's entries.
func (c *CMS) entrySiteProblems(ctx context.Context, s storage.Store, configPath string, col *content.Collection, handles []string) []Problem {
	all, err := s.Entries().Count(ctx, content.NewQuery(col.Handle).WithSite(content.AllSites))
	if err != nil {
		return nil
	}
	inDefault, err := s.Entries().Count(ctx, content.NewQuery(col.Handle))
	if err != nil || all == inDefault {
		return nil
	}
	list, err := s.Entries().Query(ctx, content.NewQuery(col.Handle).WithSite(content.AllSites).OrderBy(content.AttrID, content.Asc))
	if err != nil {
		return nil
	}
	def := handles[0]
	byID := make(map[string]*content.Entry, len(list))
	for _, e := range list {
		byID[e.ID] = e
	}
	var out []Problem
	use := "use " + strings.Join(handles, ", ") + ", or define the site in " + content.SitesFile
	undeclared := map[string]bool{}
	notIn := map[string]bool{}
	seen := map[string]*content.Entry{}
	for _, e := range list {
		handle := c.siteHandle(e.Site)
		switch {
		case !slices.Contains(handles, handle):
			if !undeclared[e.Site] {
				undeclared[e.Site] = true
				out = append(out, c.problem(c.siteEntriesPath(s, configPath, col.Handle, e.Site), ProblemInvalid,
					fmt.Sprintf("skriveri: collection %q has entries in site %q, which is not defined, so no site shows them: %s, or move or delete the entries", col.Handle, e.Site, use)))
			}
		case !col.InSite(handle, def):
			if !notIn[handle] {
				notIn[handle] = true
				out = append(out, c.problem(c.siteEntriesPath(s, configPath, col.Handle, e.Site), ProblemInvalid,
					fmt.Sprintf("skriveri: collection %q has entries in site %q, but the collection is not in that site, so it does not show them: add %s to the sites in collections/%s.yaml, or move or delete the entries", col.Handle, handle, handle, col.Handle)))
			}
		}
		if e.Origin == "" {
			continue
		}
		path := c.entryPath(s, configPath, e)
		orig, ok := byID[e.Origin]
		if !ok {
			msg := fmt.Sprintf("skriveri: entry %s in site %q is a localisation of %s, which is not an entry of collection %q: set its origin to the entry it translates, or remove its origin", e.ID, handle, e.Origin, col.Handle)
			if other, err := s.Entries().Find(ctx, e.Origin); err == nil {
				msg = fmt.Sprintf("skriveri: entry %s in site %q is a localisation of %s, which is an entry of collection %q, not %q: a localisation is in its original's collection; set its origin to an entry of %q, or remove it", e.ID, handle, e.Origin, other.Collection, col.Handle, col.Handle)
			}
			out = append(out, c.problem(path, ProblemInvalid, msg))
			continue
		}
		switch {
		case orig.Origin != "":
			out = append(out, c.problem(path, ProblemInvalid,
				fmt.Sprintf("skriveri: entry %s is a localisation of %s, which is itself a localisation of %s: set its origin to %s", e.ID, orig.ID, orig.Origin, orig.Origin)))
			continue
		case orig.Site == e.Site:
			out = append(out, c.problem(path, ProblemInvalid,
				fmt.Sprintf("skriveri: entry %s is a localisation of %s, but both are in site %q: a localisation is in another site than its original; remove its origin, or move it", e.ID, orig.ID, handle)))
			continue
		}
		key := e.Origin + "\x00" + e.Site
		if first, dup := seen[key]; dup {
			out = append(out, c.problem(path, ProblemInvalid,
				fmt.Sprintf("skriveri: entries %s and %s are both localisations of %s in site %q: an entry has at most one localisation per site; delete one, or remove its origin", first.ID, e.ID, e.Origin, handle)))
			continue
		}
		seen[key] = e
	}

	return out
}

// configFile returns the path of a collection's or global set's
// definition, for a problem.
func configFile(s storage.Store, contentPath, dir, handle string) string {
	rel := filepath.Join(dir, handle+".yaml")
	if rooted, ok := s.(interface{ Root() string }); ok {
		return filepath.Join(rooted.Root(), rel)
	}
	if contentPath != "" {
		return filepath.Join(contentPath, rel)
	}

	return rel
}

// contentRoot returns the directory of the content files, or "".
func contentRoot(s storage.Store, contentPath string) string {
	if rooted, ok := s.(interface{ Root() string }); ok {
		return rooted.Root()
	}

	return contentPath
}

// siteEntriesPath names where a collection's entries in a site are, for a
// problem: their directory, or with the database driver their rows.
func (c *CMS) siteEntriesPath(s storage.Store, contentPath, collection, site string) string {
	if c.usesDatabase() {
		return c.databaseWhere() + ", table " + database.Table + ", collection " + collection + ", site " + site
	}

	return filepath.Join(contentRoot(s, contentPath), "collections", collection, site)
}

// entryPath names where an entry is, for a problem: its file, or with the
// database driver its row.
func (c *CMS) entryPath(s storage.Store, contentPath string, e *content.Entry) string {
	if c.usesDatabase() {
		return c.databaseWhere() + ", table " + database.Table + ", entry " + e.ID
	}

	return filepath.Join(contentRoot(s, contentPath), "collections", e.Collection, e.Site, e.Slug+".md")
}

// globalSiteValuesPath names where a set's values in a site are, for a
// problem.
func (c *CMS) globalSiteValuesPath(s storage.Store, contentPath, handle, site string) string {
	if c.usesDatabase() {
		return c.databaseWhere() + ", table " + database.GlobalsTable + ", global set " + handle + ", site " + site
	}

	return filepath.Join(contentRoot(s, contentPath), "globals", handle, site+".yaml")
}

// databaseWhere names the database content is in, for problems.
func (c *CMS) databaseWhere() string {
	if c.cfg.DatabaseConnection != "" {
		return "database connection " + c.cfg.DatabaseConnection
	}

	return "database"
}
