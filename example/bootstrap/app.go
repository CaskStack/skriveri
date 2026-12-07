// Package bootstrap configures the application: its packages, routes,
// views, and head metadata. main.go and the tests both start from Options.
package bootstrap

import (
	"github.com/caskstack/skriveri"
	laravel "go.laravel.com"
	"go.laravel.com/head"

	"app/resources"
	"app/routes"
)

// Options returns the application's configuration.
func Options() laravel.Options {
	return laravel.Options{
		// Skriveri brings the content store, the control panel at /cp, the
		// skriveri:* console commands, and the MCP server for agents.
		Packages: []laravel.Package{skriveri.New()},
		Routes: laravel.Routes{
			Web:    routes.Web,
			Health: "/up",
		},
		Views: resources.Views,
		Head: head.Config{
			Defaults: head.Head{
				Description: "A small site built with Skriveri, a CMS for Laravel Go: flat files in Git, blueprints, a control panel, and an MCP server for agents.",
				Canonical:   head.CurrentURL("page"),
				Type:        "website",
				SiteName:    "Skriveri",
			},
		},
	}
}
