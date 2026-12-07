package content

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Sites let one installation serve several sites or languages, such as
// example.com in English and example.com/no in Norwegian, with content per
// site and links between translations. They are configuration: the
// content directory's sites.yaml, an ordered mapping of site handles to
// their settings, whose first site is the default site:
//
//	en:
//	  title: English
//	  locale: en-US
//	  url: /
//	no:
//	  title: Norsk
//	  locale: nb-NO
//	  url: /no
//
// Without the file there is one site, [DefaultSiteHandle], at "/".

// SitesFile is the name of the sites file in the content directory.
const SitesFile = "sites.yaml"

// KindSite is the Kind of a [ConfigError] about sites.yaml, and of a
// storage NotFoundError for a site that is not defined.
const KindSite = "site"

// DefaultSiteHandle is the handle of the one site an installation without
// a sites.yaml has.
const DefaultSiteHandle = "default"

// DefaultLocale is the locale of the one site an installation without a
// sites.yaml has, when the application's configuration gives none.
const DefaultLocale = "en"

// SiteHandleRule says what a site handle may be, for error messages.
const SiteHandleRule = HandleRule + `, other than "values"`

// ValidSiteHandle reports whether s can be a site's handle: a valid handle
// ([ValidHandle]) other than "values", the name of a global set's default
// values file.
func ValidSiteHandle(s string) bool {
	return ValidHandle(s) && s != "values"
}

// Site is one site of an installation.
type Site struct {
	// Handle identifies the site, such as "en" or "no". It names the
	// directory a site's entries are in, and the --site and site
	// arguments of the commands and tools.
	Handle string `yaml:"-"`
	// Title is the site's name, such as "Norsk", shown in the control
	// panel's site switcher and a language switcher.
	Title string `yaml:"title,omitempty"`
	// Locale is the site's language as a BCP 47 tag, such as "nb-NO",
	// used for <html lang> and hreflang.
	Locale string `yaml:"locale,omitempty"`
	// URL is where the site is: a path prefix, such as "/" or "/no", or an
	// absolute URL, such as "https://example.no" or
	// "https://example.com/no". Its entries' URLs start with it.
	URL string `yaml:"url,omitempty"`
}

// Clone returns a copy of s.
func (s *Site) Clone() *Site {
	if s == nil {
		return nil
	}
	c := *s
	return &c
}

// Absolute reports whether the site's URL is an absolute URL with a host,
// rather than a path prefix.
func (s *Site) Absolute() bool {
	return strings.HasPrefix(s.URL, "http://") || strings.HasPrefix(s.URL, "https://")
}

// Host returns the host (and port) of an absolute site URL, or "" for a
// path prefix.
func (s *Site) Host() string {
	if !s.Absolute() {
		return ""
	}
	u, err := url.Parse(s.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// Prefix returns the path the site's URLs start with, without a trailing
// slash: "" for "/" or "https://example.no", "/no" for "/no" or
// "https://example.com/no".
func (s *Site) Prefix() string {
	p := s.URL
	if s.Absolute() {
		u, err := url.Parse(s.URL)
		if err != nil {
			return ""
		}
		p = u.Path
	}
	return strings.TrimRight(p, "/")
}

// Language returns the primary language subtag of the site's locale, such
// as "nb" for "nb-NO".
func (s *Site) Language() string {
	lang, _, _ := strings.Cut(s.Locale, "-")
	return strings.ToLower(lang)
}

var (
	localeRE     = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)
	sitePrefixRE = regexp.MustCompile(`^(/[a-z0-9]+(?:[-_][a-z0-9]+)*)+$`)
)

// check validates one site's settings.
func (s *Site) check() []string {
	var out []string
	if !ValidSiteHandle(s.Handle) {
		out = append(out, fmt.Sprintf("site handle %q is invalid: %s", s.Handle, SiteHandleRule))
	}
	if s.Locale != "" && !localeRE.MatchString(s.Locale) {
		out = append(out, fmt.Sprintf("site %q: locale %q is not a BCP 47 language tag: use one such as \"en\", \"en-US\", or \"nb-NO\"", s.Handle, s.Locale))
	}
	switch {
	case s.URL == "":
		out = append(out, fmt.Sprintf("site %q has no url: use a path prefix such as \"/\" or \"/no\", or an absolute URL such as \"https://example.no\"", s.Handle))
	case s.Absolute():
		u, err := url.Parse(s.URL)
		if err != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil || (u.Path != "" && u.Path != "/" && !sitePrefixRE.MatchString(strings.TrimRight(u.Path, "/"))) {
			out = append(out, fmt.Sprintf("site %q: url %q is not a usable absolute URL: use a scheme, a host, and at most a path such as \"https://example.no\" or \"https://example.com/no\"", s.Handle, s.URL))
		}
	case s.URL == "/":
	case !sitePrefixRE.MatchString(s.URL):
		out = append(out, fmt.Sprintf("site %q: url %q is not a path prefix: use \"/\", or a path of lowercase segments without a trailing slash such as \"/no\"; or an absolute URL such as \"https://example.no\"", s.Handle, s.URL))
	}
	return out
}

// ParseSites parses sites.yaml: an ordered mapping of site handles to
// their title, locale, and url. The first site is the default. Unknown
// keys, a site without a url, duplicate handles or URLs, and a path prefix
// that another site's path lies under (such as "/no" and "/no/nn") are
// errors; "/" is the root, which every other prefix lies under. A site
// without a title is titled from its handle. It returns a *ConfigError.
func ParseSites(data []byte) ([]*Site, error) {
	cerr := &ConfigError{Kind: KindSite, Handle: "sites"}
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		cerr.Err = err
		return nil, cerr
	}
	if len(doc.Content) == 0 {
		cerr.Problems = append(cerr.Problems, "the file lists no sites: list at least one, such as en: {title: English, locale: en, url: /}, or remove the file for one site")
		return nil, cerr
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		cerr.Problems = append(cerr.Problems, "the file must be a mapping of site handles to their settings, such as en: {title: English, locale: en, url: /}")
		return nil, cerr
	}
	var sites []*Site
	seen := map[string]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		kn, vn := m.Content[i], m.Content[i+1]
		site := &Site{Handle: kn.Value}
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		if err := enc.Encode(vn); err != nil {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("site %q: %v", kn.Value, err))
			continue
		}
		if vn.Kind != yaml.MappingNode {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("site %q must be a mapping with title, locale, and url", kn.Value))
			continue
		}
		if err := decodeStrict(buf.Bytes(), site); err != nil {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("site %q: %v", kn.Value, err))
			continue
		}
		site.Handle = kn.Value
		if seen[site.Handle] {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("site %q is listed more than once", site.Handle))
			continue
		}
		seen[site.Handle] = true
		cerr.Problems = append(cerr.Problems, site.check()...)
		if site.Title == "" {
			site.Title = site.Handle
		}
		sites = append(sites, site)
	}
	cerr.Problems = append(cerr.Problems, siteURLProblems(sites)...)
	if len(sites) == 0 && len(cerr.Problems) == 0 {
		cerr.Problems = append(cerr.Problems, "the file lists no sites")
	}
	if len(cerr.Problems) > 0 {
		return nil, cerr
	}
	return sites, nil
}

// siteURLProblems reports sites that share a URL, and path prefixes that
// lie under another site's on the same host.
func siteURLProblems(sites []*Site) []string {
	var out []string
	for i, a := range sites {
		for _, b := range sites[i+1:] {
			if a.Host() != b.Host() {
				continue
			}
			pa, pb := a.Prefix(), b.Prefix()
			switch {
			case pa == pb:
				out = append(out, fmt.Sprintf("sites %q and %q have the same url %q: give each site its own path prefix or host", a.Handle, b.Handle, cmpURL(a, b)))
			case pa != "" && pb != "" && (strings.HasPrefix(pb+"/", pa+"/") || strings.HasPrefix(pa+"/", pb+"/")):
				out = append(out, fmt.Sprintf("the urls of sites %q (%s) and %q (%s) overlap: one site's path may not lie under another's, except under \"/\"", a.Handle, a.URL, b.Handle, b.URL))
			}
		}
	}
	return out
}

func cmpURL(a, _ *Site) string { return a.URL }

// LoadSites reads sites.yaml from path. A missing file is (nil, nil): the
// installation has one implicit site. Other errors are a *ConfigError
// naming the file.
func LoadSites(path string) ([]*Site, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &ConfigError{Kind: KindSite, Handle: "sites", File: path, Err: err}
	}
	sites, err := ParseSites(data)
	return sites, withFile(err, path)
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
