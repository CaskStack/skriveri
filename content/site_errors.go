package content

import (
	"fmt"
	"strings"
)

// Error codes of the site errors, in the MCP tools' and the control
// panel's JSON errors.
const (
	// CodeSiteNotFound is the code of an [UnknownSiteError].
	CodeSiteNotFound = "site_not_found"
	// CodeLocalizationExists is the code of a [LocalizationExistsError].
	CodeLocalizationExists = "localization_exists"
)

// UnknownSiteError reports a site handle that sites.yaml does not define.
type UnknownSiteError struct {
	// Site is the handle as given.
	Site string
	// Sites lists the handles of the sites there are, the default first.
	Sites []string
}

// Code returns [CodeSiteNotFound].
func (e *UnknownSiteError) Code() string { return CodeSiteNotFound }

// Message says which site is unknown and which there are, without the
// "skriveri:" prefix.
func (e *UnknownSiteError) Message() string {
	if len(e.Sites) == 1 {
		return fmt.Sprintf("there is no site %q: this installation has one site, %s; define more in %s", e.Site, e.Sites[0], SitesFile)
	}

	return fmt.Sprintf("there is no site %q: use one of %s", e.Site, strings.Join(e.Sites, ", "))
}

// Error implements error.
func (e *UnknownSiteError) Error() string { return "skriveri: " + e.Message() }

// LocalizationExistsError reports a localisation that cannot be created
// because the entry already has one in the site: an entry and its
// localisations have at most one entry per site.
type LocalizationExistsError struct {
	// Collection is the entry's collection.
	Collection string
	// Origin is the ID of the original entry.
	Origin string
	// Site is the site's handle.
	Site string
	// Entry is the ID of the localisation that exists, and Slug its slug.
	Entry string
	Slug  string
}

// Code returns [CodeLocalizationExists].
func (e *LocalizationExistsError) Code() string { return CodeLocalizationExists }

// Message says which localisation exists, without the "skriveri:" prefix.
func (e *LocalizationExistsError) Message() string {
	return fmt.Sprintf("entry %s of collection %q already has a localisation in site %q: entry %s (slug %q); edit that entry instead", e.Origin, e.Collection, e.Site, e.Entry, e.Slug)
}

// Error implements error.
func (e *LocalizationExistsError) Error() string { return "skriveri: " + e.Message() }
