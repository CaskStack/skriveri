// Package routes declares the application's routes.
package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/routing"

	"app/handlers/feed"
	"app/handlers/sessions"
	"app/handlers/sitemap"
)

// Web registers the site's own pages. The posts, the blog index, and the
// pages are routed from their collections' YAML by cms.Routes in
// bootstrap/app.go; Skriveri adds the control panel's routes (/cp) itself;
// and the framework answers /up and serves the files in public/.
func Web(route *routing.Router, cfg *config.Config) {
	// The home page reads its posts with the skriveriEntries view function.
	route.View("/", "home", nil).Name("home")

	// The contact page draws the form in content/forms/contact.yaml with
	// Skriveri's form partial. Skriveri itself routes the form's POST (at
	// /skriveri/forms/contact), so no handler is needed here.
	route.View("/contact", "contact", nil).Name("contact").WithHead(head.Head{
		Title:       "Contact",
		Description: "Send a message to the people behind this site.",
	})

	route.Get("/feed.xml", feed.Show).Name("feed")
	route.Get("/sitemap.xml", sitemap.Show).Name("sitemap")

	// Signing in is for the control panel. There is no registration: create
	// users with `laravel user:create`.
	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
	})
	route.Middleware(auth.Authenticate{}).Post("/logout", sessions.Destroy).Name("logout")
}
