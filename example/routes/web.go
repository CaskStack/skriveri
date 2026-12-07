// Package routes declares the application's routes.
package routes

import (
	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

// Web registers the public site. Skriveri adds the control panel's routes
// (/cp) itself, and the framework answers /up and serves files in public/.
func Web(route *routing.Router, cfg *config.Config) {
	// The home page reads its posts with the skriveriEntries view function.
	route.View("/", "home", nil).Name("home")

	route.Get("/blog", skriveri.Index("blog", "blog.index", skriveri.PerPage(5))).Name("blog.index")
	route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show")).
		Name("blog.show").
		Where("slug", content.ValidSlug)

	// Tags: content/taxonomies/tags.yaml, used by the blog's tags field.
	// A tag's page lists its published posts; the index lists every tag in
	// use, with its count.
	route.Get("/tags", skriveri.TermIndex("tags", "tags.index")).Name("tags.index")
	route.Get("/tags/{slug}", skriveri.ShowTerm("tags", "tags.show", skriveri.PerPage(5))).
		Name("tags.show").
		Where("slug", content.ValidSlug)

	// Pages answer at the top level, so /about shows content/collections/pages/about.md.
	// Laravel matches routes before it serves files from public/, so Show
	// serves a file such as public/robots.txt itself when no page has its
	// name. That is also why the route has no Where constraint: a path that
	// fails one answers 404 before Show runs.
	route.Get("/{slug}", skriveri.Show("pages", "pages.show")).Name("pages.show")
}
