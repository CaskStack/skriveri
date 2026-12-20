// Package sitemap serves /sitemap.xml for search engines.
package sitemap

import (
	"encoding/xml"
	"time"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// URLSet is a sitemap (https://www.sitemaps.org/protocol.html).
type URLSet struct {
	XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
	URLs    []URL    `xml:"url"`
}

// URL is one page of the sitemap.
type URL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// Show answers the sitemap: the home page, the blog index, and every public
// entry of a collection that has a route. Drafts and scheduled entries are
// never in it.
func Show(r *web.Request) *web.Response {
	cms := skriveri.From(r)
	set := URLSet{URLs: []URL{{Loc: urls.To(r, "/")}, {Loc: urls.To(r, "/blog")}}}

	cols, err := cms.Collections(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, col := range cols {
		if col.Route == "" {
			continue
		}
		q, err := cms.DefaultQuery(r, col.Handle)
		if err != nil {
			return web.Fail(err)
		}
		entries, _, err := cms.Published(r, q)
		if err != nil {
			return web.Fail(err)
		}
		// EntryURLs reads a tree collection's page tree once for the list.
		paths, err := cms.EntryURLs(r, entries)
		if err != nil {
			return web.Fail(err)
		}
		for i, e := range entries {
			set.URLs = append(set.URLs, URL{Loc: urls.To(r, paths[i]), LastMod: lastMod(e)})
		}
	}

	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return web.Fail(err)
	}
	res := web.Text(xml.Header + string(out) + "\n")
	res.Header.Set("Content-Type", "application/xml; charset=utf-8")

	return res
}

func lastMod(e *content.Entry) string {
	if e.UpdatedAt.IsZero() {
		return ""
	}

	return e.UpdatedAt.UTC().Format(time.DateOnly)
}
