package skriveri

import (
	"fmt"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// controlPanelRoutes adds the control panel to the application's web
// routes. The panel is an Inertia application of its own: it has its own
// root view and its own pre-built bundle, served from /vendor/skriveri/,
// so it works whether or not the application uses Inertia itself.
func (c *CMS) controlPanelRoutes(route *routing.Router, _ *config.Config) {
	// The gate runs first, so every panel route is guarded and a visitor
	// who may not use the panel costs no Inertia work.
	//
	// The Inertia middleware runs inside the application's own Inertia
	// middleware, when it has one, and replaces its root view and shared
	// props for the panel's routes. Version stays unset on purpose: the
	// application's middleware checks each visit's version first, so both
	// must agree.
	panel := route.Prefix(c.cfg.ControlPanelPath).Name("skriveri.").Middleware(
		gate{authorize: c.cfg.Authorize, home: c.cfg.ControlPanelPath},
		inertia.Middleware{
			RootView: namespace + "::cp",
			RootID:   namespace,
			Share:    c.share,
		},
	)

	panel.Get("/", c.dashboard).Name("dashboard")
	panel.Get("/collections/{collection}", c.entriesIndex).Name("entries.index")
	panel.Get("/collections/{collection}/create", c.entriesCreate).Name("entries.create")
	panel.Post("/collections/{collection}", c.entriesStore).Name("entries.store")
	panel.Get("/collections/{collection}/{entry}", c.entriesEdit).Name("entries.edit")
	panel.Put("/collections/{collection}/{entry}", c.entriesUpdate).Name("entries.update")
	panel.Delete("/collections/{collection}/{entry}", c.entriesDestroy).Name("entries.destroy")
	c.assetRoutes(panel)
}

// gate lets through only the visitors who may use the control panel.
//
// With no authorize function, the panel is open in the local environment
// and closed to everyone elsewhere. With one, a guest fails as
// auth.Authenticate fails them (a redirect to the route named login, or a
// 401), and a signed-in user gets the panel only when authorize allows.
type gate struct {
	authorize func(r *web.Request) (bool, error)
	// home is the panel's path, where a denied Inertia visit that isn't a
	// GET goes to show its error.
	home string
}

// Handle answers the panel's requests that the gate refuses, and passes
// the rest on.
func (g gate) Handle(r *web.Request, next web.Next) *web.Response {
	if res := g.refuse(r); res != nil {
		return g.leaveInertia(r, res)
	}

	return next(r)
}

// refuse returns the response for a visitor who may not use the panel, or
// nil for one who may.
func (g gate) refuse(r *web.Request) *web.Response {
	if g.authorize == nil {
		cfg := config.From(r)
		if cfg.App.Env == config.Local {
			return nil
		}
		if cfg.App.Debug {
			return web.Abortf(http.StatusForbidden, "The Skriveri control panel is open only in the local environment, and this one is %q. Set Authorize in skriveri.New to decide who may use it.", cfg.App.Env)
		}

		return web.Abort(http.StatusForbidden)
	}

	// auth.ID, unlike auth.Authenticate, doesn't panic in an application
	// without auth.Session: every visitor there is a guest.
	if auth.ID(r) == "" {
		return web.Fail(auth.ErrUnauthenticated)
	}
	allowed, err := g.authorize(r)
	switch {
	case err != nil:
		return web.Fail(fmt.Errorf("skriveri: authorizing a control panel request: %w", err))
	case !allowed:
		return web.Abort(http.StatusForbidden)
	}

	return nil
}

// leaveInertia makes a refused Inertia visit a full page visit, so the
// browser shows the refusal (the application's login page or its 403
// page) rather than the panel's client trying to render a page from the
// application's frontend, or the application's error page, as one of its
// own. Server errors pass through, as on any Inertia page.
func (g gate) leaveInertia(r *web.Request, res *web.Response) *web.Response {
	if r.Header.Get("X-Inertia") == "" || res.Status >= http.StatusInternalServerError {
		return res
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return inertia.Location(r.FullURL())
	}

	return inertia.Location(urls.To(r, g.home))
}

// share returns the props every control panel page receives. The user
// prop holds the signed-in user's ID; it is absent for a guest, who sees
// the panel only in the local environment. nav lists the collections, and
// links the Assets page; its collections are empty when they cannot be read, such as when the content store cannot
// open, so the panel still renders and the dashboard can explain the
// problem. Flash messages are not props: handlers flash them with
// inertia.Flash.
func (c *CMS) share(r *web.Request) (inertia.Props, error) {
	nav := []map[string]any{}
	if cols, err := c.Collections(r); err == nil {
		for _, col := range cols {
			nav = append(nav, map[string]any{"handle": col.Handle, "title": collectionTitle(col)})
		}
	}
	props := inertia.Props{
		"skriveri": map[string]any{
			"version": Version,
			"path":    c.cfg.ControlPanelPath,
		},
		"nav": map[string]any{
			"collections": nav,
			"assets":      map[string]any{"url": c.cfg.ControlPanelPath + "/assets"},
		},
	}
	if id := auth.ID(r); id != "" {
		props["user"] = map[string]any{"id": id}
	}

	return props, nil
}
