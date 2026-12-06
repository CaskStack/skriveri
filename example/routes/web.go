// Package routes declares the application's routes.
package routes

import (
	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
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

	// Pages answer at the top level, so /about shows content/collections/pages/about.md.
	//
	// Laravel matches routes before it serves files from public/, and a path
	// that fails a route's Where constraint answers 404 rather than falling
	// through. So /{slug} would hide public/robots.txt; serve the files that
	// must live at the root explicitly. (Assets in subdirectories, such as
	// /css/site.css, aren't affected: /{slug} matches one segment only.)
	route.Get("/robots.txt", func(r *web.Request) *web.Response {
		return web.File("public/robots.txt")
	})
	route.Get("/{slug}", skriveri.Show("pages", "pages.show")).
		Name("pages.show").
		Where("slug", content.ValidSlug)
}
