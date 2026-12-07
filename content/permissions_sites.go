package content

import (
	"fmt"
	"slices"
	"strings"
)

// PermAccessSites is the permission to work in every site.
const PermAccessSites = "access sites"

// SitePermission returns the permission to work in one site, such as
// "access no site", or for every site, when site is empty, "access sites".
func SitePermission(site string) string {
	if site == "" {
		return PermAccessSites
	}

	return "access " + site + " site"
}

// IsSite reports whether p is a site permission: [PermAccessSites], or
// one naming a site.
func (p Permission) IsSite() bool { return p.Name == PermAccessSites || p.Site != "" }

// ValidSitePermissions lists the site permissions for the given site
// handles: "access sites", then "access <site> site" for each.
func ValidSitePermissions(sites []string) []string {
	out := []string{PermAccessSites}
	for _, s := range sites {
		out = append(out, SitePermission(s))
	}

	return out
}

// parseSitePermission parses a site permission from its words. ok is
// false when the words are not one; err is set when they look like one
// but name an invalid site handle.
func parseSitePermission(s string, words []string, name string) (p Permission, ok bool, err error) {
	if name == PermAccessSites {
		return Permission{Name: name}, true, nil
	}
	if len(words) != 3 || words[0] != "access" || words[2] != "site" {
		return Permission{}, false, nil
	}
	if !ValidSiteHandle(words[1]) {
		return Permission{}, true, &PermissionError{Permission: s, Valid: invalidPermissionHint()}
	}

	return Permission{Name: name, Site: words[1]}, true, nil
}

// addSite adds a site permission.
func (s *PermissionSet) addSite(p Permission) {
	if s.sites == nil {
		s.sites = map[string]bool{}
	}
	s.sites[p.Site] = true
}

// CanSite reports whether the set allows working in a site, given the
// default site's handle: with super or [PermAccessSites], every site;
// with "access <site> site", that site; and a set with no site permission
// at all, the default site only, so roles written before there were sites
// keep working in the one there was.
func (s *PermissionSet) CanSite(site, defaultSite string) bool {
	switch {
	case s == nil:
		return false
	case s.super:
		return true
	case len(s.sites) == 0:
		return site == defaultSite
	}

	return s.sites[""] || s.sites[site]
}

// CheckSites returns what is wrong with the role's site permissions, given
// the handles of the sites that exist: one message per permission naming
// a site that does not exist, listing the valid site permissions.
func (r *Role) CheckSites(sites []string) []string {
	var out []string
	valid := strings.Join(ValidSitePermissions(sites), ", ")
	for _, s := range r.Permissions {
		p, err := ParsePermission(s)
		if err == nil && p.Site != "" && !slices.Contains(sites, p.Site) {
			out = append(out, fmt.Sprintf("skriveri: role %q has the permission %q, but there is no site %q: use one of %s", r.Handle, s, p.Site, valid))
		}
	}

	return out
}
