// Package site holds what the public site's pages share: the head metadata
// of entries, the functions views call, and a middleware for every page.
package site

import (
	"app/handlers/appearance"
	"context"
	"html/template"
	"math"
	"strings"
	"time"

	"github.com/caskstack/skriveri"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

// PostsPerPage is how many posts a page of the blog index lists.
const PostsPerPage = 4

// wordsPerMinute is the reading speed readingTime assumes.
const wordsPerMinute = 220

// Share is a middleware for every web page. It shares the request's path
// with the views, as {{shared "path"}}, so the navigation can mark the
// current page, and names the site in the head metadata from APP_NAME.
func Share(r *web.Request, next web.Next) *web.Response {
	name := config.From(r).App.Name
	head.Merge(r, head.Head{
		SiteName: name,
		Feeds:    []head.Feed{head.Atom("/feed.xml", name)},
	})

	return next(view.Share(r, "path", r.URL.Path))
}

// EntryHead is the head metadata of an entry's page: its title, a
// description from its excerpt (posts) or description (pages), and for a
// post, the Open Graph article type and dates.
func EntryHead(_ *web.Request, e *skriveri.SiteEntry) head.Head {
	h := head.Head{Title: e.Title}
	for _, field := range []string{"excerpt", "description"} {
		if s, ok := e.Get(field).(string); ok && strings.TrimSpace(s) != "" {
			h.Description = strings.TrimSpace(s)
			break
		}
	}
	if e.Collection == "blog" {
		h.Type = "article"
		h.Meta = map[string]string{"article:modified_time": e.UpdatedAt.UTC().Format(time.RFC3339)}
		if !e.Date.IsZero() {
			h.Meta["article:published_time"] = e.Date.UTC().Format(time.RFC3339)
		}
	}

	return h
}

// ViewFuncs returns the site's own view functions:
//
//	{{readingTime .Entry}}                 the minutes it takes to read an entry
//	{{isCurrent (shared "path") "/blog"}}  whether the page is that path or below it
func ViewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"canEditAppearance": func() bool { return appearance.Allowed(ctx) },
		"quoteOverride": func(block *skriveri.SiteValues) (template.HTML, error) {
			const name = "overrides.blocks.quote"
			if !view.Exists(ctx, name) {
				return "", nil
			}
			// Only a trusted, fixed HTML view can produce markup. Its fields
			// are escaped by html/template before reaching the host block.
			rendered, err := view.Render(ctx, name, block)
			return template.HTML(rendered), err
		},
		"readingTime": ReadingTime,
		"isCurrent":   IsCurrent,
	}
}

// IsCurrent reports whether the page at path current is the page at path,
// or a page below it: /blog/hello is under /blog. The home page, /, is
// current only on itself.
func IsCurrent(current any, path string) bool {
	s, _ := current.(string)
	if path == "/" {
		return s == "/"
	}

	return s == path || strings.HasPrefix(s, path+"/")
}

// ReadingTime returns how many minutes it takes to read an entry's
// content field, at least one.
func ReadingTime(e *skriveri.SiteEntry) int {
	text, _ := e.Get("content").(string)
	words := len(strings.Fields(text))

	return max(1, int(math.Round(float64(words)/wordsPerMinute)))
}
