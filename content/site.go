package content

import "fmt"

// Sites partition content. An entry, a global set's values, and the
// revisions of those values carry a site ([Entry.Site]): empty for the
// default site, the only one there is unless an extension partitions
// content by site (see the skriveri package's SiteScoper). A site is
// named by a handle; storage keeps the default site as an empty string,
// and every other site by its handle.
//
// A collection's and a global set's Sites list the sites their content
// may be in, for such an extension to read; Skriveri itself only checks
// that they are valid handles.

// SiteHandleRule says what a site handle may be, for error messages.
const SiteHandleRule = HandleRule + `, other than "values"`

// ValidSiteHandle reports whether s can be a site's handle: a valid handle
// ([ValidHandle]) other than "values", the name of a global set's default
// values file.
func ValidSiteHandle(s string) bool {
	return ValidHandle(s) && s != "values"
}

// checkSiteList reports invalid or repeated handles in a collection's or
// global set's sites.
func checkSiteList(sites []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, h := range sites {
		if !ValidSiteHandle(h) {
			out = append(out, fmt.Sprintf("sites: %q is not a valid site handle: %s", h, SiteHandleRule))
			continue
		}
		if seen[h] {
			out = append(out, fmt.Sprintf("sites: %q is listed more than once", h))
		}
		seen[h] = true
	}
	return out
}

// InSite reports whether the collection's entries may be in the site with
// the given handle: one of its Sites, or with none, the default site.
func (c *Collection) InSite(handle, defaultHandle string) bool {
	return inSites(c.Sites, handle, defaultHandle)
}

// InSite reports whether the set has values in the site with the given
// handle: one of its Sites, or with none, the default site.
func (g *GlobalSet) InSite(handle, defaultHandle string) bool {
	return inSites(g.Sites, handle, defaultHandle)
}

func inSites(sites []string, handle, defaultHandle string) bool {
	if len(sites) == 0 {
		return handle == defaultHandle
	}
	for _, s := range sites {
		if s == handle {
			return true
		}
	}
	return false
}
