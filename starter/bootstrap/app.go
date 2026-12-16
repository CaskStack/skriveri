// Package bootstrap configures the application: its packages, routes,
// middleware, database, views, and head metadata. main.go and the tests
// both start from Options.
package bootstrap

import (
	"net/http"

	"github.com/caskstack/skriveri"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/head"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/handlers/appearance"
	"app/models"
	"app/resources"
	"app/routes"
	"app/site"
)

// Options returns the application's configuration.
func Options() laravel.Options {
	// Skriveri brings the content store, the control panel at /cp, the
	// skriveri:* console commands, and the MCP server for agents.
	cms := skriveri.New(func(cfg *skriveri.Config) {
		// Only signed-in users reach the control panel, in every
		// environment. Skriveri sends guests to the route named "login"
		// first, and back to the panel once they have signed in. Every
		// user may use the panel: create users with `user:create`.
		cfg.Authorize = func(r *web.Request) (bool, error) {
			return models.CurrentUser(r) != nil, nil
		}
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			user := models.CurrentUser(r)
			if user == nil {
				return skriveri.User{}, nil
			}
			return skriveri.User{ID: auth.ID(r), Name: user.Name, Email: user.Email}, nil
		}
	})

	return laravel.Options{
		Services: laravel.BuildServices(appearance.New),
		Packages: []laravel.Package{cms},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, cfg *config.Config) {
				routes.Web(route, cfg)
				// A Show route for every collection with a route in its
				// YAML (blog: /blog/{slug}, pages: /{slug}), and the blog's
				// index at /blog. They render resources/views/blog/show.html,
				// blog/index.html, and pages/show.html.
				cms.Routes(route, skriveri.PerPage(site.PostsPerPage), skriveri.WithHead(site.EntryHead))
			},
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{}, web.MiddlewareFunc(site.Share))
		},
		Views:     resources.Views,
		ViewFuncs: site.ViewFuncs,
		Head: head.Config{
			Defaults: head.Head{
				// site.Share adds the site's name (APP_NAME) and its feed.
				Description: "A blog and pages built with Skriveri, a CMS for Laravel Go.",
				Canonical:   head.CurrentURL("page"),
				Type:        "website",
				TwitterCard: "summary",
				ThemeColors: []head.ThemeColor{
					{Color: "#fbfaf7"},
					{Color: "#17181c", Media: head.Dark},
				},
				Icons: []head.Icon{{Href: "/favicon.svg", Type: "image/svg+xml"}},
			},
			Errors: func(status int) head.Head {
				if status == http.StatusNotFound {
					return head.Head{
						Robots:      "noindex, follow",
						Description: "There is no page at this address.",
					}
				}

				return head.Head{Robots: "noindex, nofollow"}
			},
		},

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands: commands.All,
	}
}
