package skriveri

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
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
		gate{authorize: c.cfg.Authorize, user: c.cfg.User, home: c.cfg.ControlPanelPath},
		panelSite{cms: c},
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
	panel.Post("/collections/{collection}/{entry}/localize", c.entriesLocalize).Name("entries.localize")
	// The relationship field's JSON endpoints. Their paths have one
	// segment more than an entry's, so no entry ID can shadow them.
	api := panel.JSON()
	api.Get("/collections/{collection}/entries/search", c.entriesSearch).Name("entries.search")
	api.Get("/collections/{collection}/entries/lookup", c.entriesLookup).Name("entries.lookup")
	c.assetRoutes(panel)
	c.taxonomyRoutes(panel)
	c.globalRoutes(panel)
	c.revisionRoutes(panel)
}

// gate lets through only the visitors who may use the control panel.
//
// With no authorize function, the panel is open in the local environment
// and closed to everyone elsewhere. With one, a guest fails as
// auth.Authenticate fails them (a redirect to the route named login, or a
// 401), and a signed-in user gets the panel only when authorize allows.
type gate struct {
	authorize func(r *web.Request) (bool, error)
	// user describes the panel's user, whose roles decide what they may
	// do, or is nil, when everyone let in may do everything.
	user func(r *web.Request) (User, error)
	// home is the panel's path, where a denied Inertia visit that isn't a
	// GET goes to show its error.
	home string
}

// Handle answers the panel's requests that the gate refuses, and passes
// the rest on. With a user function, it passes them on acting for the
// user (see WithActor), so the service layer allows only what the user's
// roles allow.
func (g gate) Handle(r *web.Request, next web.Next) *web.Response {
	if res := g.refuse(r); res != nil {
		return g.leaveInertia(r, res)
	}
	if g.user != nil {
		u, err := g.user(r)
		if err != nil {
			return g.leaveInertia(r, web.Fail(fmt.Errorf("skriveri: describing the control panel's user (Config.User): %w", err)))
		}
		if u.ID == "" {
			u.ID = auth.ID(r)
		}
		u.Roles = slices.Clone(u.Roles)
		r = r.WithContext(WithActor(r, Actor(u)))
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
// prop holds the signed-in user's ID, and with Config.User their name and
// email; it is absent for a guest, who sees the panel only in the local
// environment. nav lists the collections and global sets the user may
// view, and links the Assets page; its collections are empty when they cannot be read, such
// as when the content store cannot open, so the panel still renders and
// the dashboard can explain the problem. With Config.User, can says what
// the user may do, so the panel hides what they may not. Flash messages
// are not props: handlers flash them with inertia.Flash.
//
// With several sites, site is the site the panel works in and sites those
// the user may work in, and nav lists only the collections and global
// sets in the panel's site.
func (c *CMS) share(r *web.Request) (inertia.Props, error) {
	nav := []map[string]any{}
	cols, err := c.Collections(r)
	if err == nil {
		for _, col := range cols {
			if c.inPanelSite(r, col.InSite) {
				nav = append(nav, map[string]any{"handle": col.Handle, "title": collectionTitle(col)})
			}
		}
	}
	props := inertia.Props{
		"skriveri": map[string]any{
			"version": Version,
			"path":    c.cfg.ControlPanelPath,
		},
		"nav": map[string]any{
			"collections": nav,
			"globals":     c.globalsNav(r),
			"assets":      map[string]any{"url": c.cfg.ControlPanelPath + "/assets"},
			"taxonomies":  c.taxonomyNav(r),
		},
	}
	c.shareSites(r, props)
	if a, ok := ActorFrom(r); ok {
		user := map[string]any{"id": a.ID}
		if a.Name != "" {
			user["name"] = a.Name
		}
		if a.Email != "" {
			user["email"] = a.Email
		}
		props["user"] = user
		props["can"] = c.canProps(r, cols)
	} else if id := auth.ID(r); id != "" {
		props["user"] = map[string]any{"id": id}
	}

	return props, nil
}

// canProps returns the shared prop can: what the actor in ctx may do with
// each collection and global set it may view, with assets, and whether it may see the
// content's problems, and with several sites, which sites it may work in.
// An actor whose roles can't be read may do nothing.
func (c *CMS) canProps(ctx context.Context, cols []*content.Collection) map[string]any {
	set, err := c.permissionsOf(ctx)
	if err != nil {
		set = content.NewPermissionSet()
	}
	if set == nil {
		set = content.NewPermissionSet(content.Permission{Name: content.PermSuper})
	}
	collections := map[string]any{}
	for _, col := range cols {
		perms := map[string]bool{}
		for _, a := range content.EntryActions {
			perms[string(a)] = set.CanEntries(a, col.Handle)
		}
		collections[col.Handle] = perms
	}

	out := map[string]any{
		"collections": collections,
		"assets": map[string]bool{
			"view":    set.CanAssets(content.PermViewAssets),
			"upload":  set.CanAssets(content.PermUploadAssets),
			"delete":  set.CanAssets(content.PermDeleteAssets),
			"folders": set.CanAssets(content.PermManageAssetFolders),
		},
		"problems":   set.CanViewProblems(),
		"taxonomies": c.taxonomyCan(ctx, set),
		"globals":    c.globalsCan(ctx, set),
	}
	if sites := c.sitesCan(ctx, set); sites != nil {
		out["sites"] = sites
	}

	return out
}

// forbidden answers a request the service layer refused with a
// *ForbiddenError: JSON {message, code: "forbidden", permission} to a
// client that expects JSON, and otherwise the Forbidden page, which an
// Inertia visit shows in place, with a 403 status either way.
func forbidden(r *web.Request, ferr *ForbiddenError) *web.Response {
	if r.Header.Get("X-Inertia") == "" && r.ExpectsJSON() {
		return forbiddenJSON(ferr)
	}

	return inertia.Render("Forbidden", inertia.Props{
		"status":     http.StatusForbidden,
		"code":       content.CodeForbidden,
		"message":    forbiddenMessage(ferr),
		"permission": ferr.Permission,
	}).WithStatus(http.StatusForbidden)
}

// forbiddenJSON answers a refused JSON request: 403
// {message, code: "forbidden", permission}.
func forbiddenJSON(ferr *ForbiddenError) *web.Response {
	return web.JSON(map[string]any{
		"message":    forbiddenMessage(ferr),
		"code":       content.CodeForbidden,
		"permission": ferr.Permission,
	}).WithStatus(http.StatusForbidden)
}

// forbiddenMessage words a refusal for the panel's users.
func forbiddenMessage(ferr *ForbiddenError) string {
	return fmt.Sprintf("You don't have permission to do that: it needs the %q permission. Ask an administrator if you need it.", ferr.Permission)
}

// asForbidden returns err's *ForbiddenError, or nil.
func asForbidden(err error) *ForbiddenError {
	var ferr *ForbiddenError
	if errors.As(err, &ferr) {
		return ferr
	}

	return nil
}
