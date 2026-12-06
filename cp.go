package skriveri

import (
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// controlPanelRoutes adds the control panel to the application's web
// routes. The panel is an Inertia application of its own: it has its own
// root view and its own pre-built bundle, served from /vendor/skriveri/,
// so it works whether or not the application uses Inertia itself.
func (c *CMS) controlPanelRoutes(route *routing.Router, _ *config.Config) {
	// This middleware runs inside the application's own Inertia middleware,
	// when it has one, and replaces its root view and shared props for the
	// panel's routes. Version stays unset on purpose: the application's
	// middleware checks each visit's version first, so both must agree.
	panel := route.Prefix(c.cfg.ControlPanelPath).Name("skriveri.").Middleware(inertia.Middleware{
		RootView: namespace + "::cp",
		RootID:   namespace,
		Share:    c.share,
	})

	panel.Get("/", c.dashboard).Name("dashboard")
}

// share returns the props every control panel page receives.
func (c *CMS) share(*web.Request) (inertia.Props, error) {
	return inertia.Props{
		"skriveri": map[string]any{
			"version": Version,
			"path":    c.cfg.ControlPanelPath,
		},
	}, nil
}

// dashboard answers GET /cp with the control panel's home page.
func (c *CMS) dashboard(*web.Request) *web.Response {
	return inertia.Render("Dashboard")
}
