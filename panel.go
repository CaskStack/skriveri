package skriveri

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
)

// panelContentLimits are the request limits of the control panel's routes
// that save content data: entries, global sets, and terms. The framework's
// defaults (1000 fields, 2 MiB) suit a form, but the framework counts every
// object member and array element of a JSON body, so a replicator of about
// 170 sets with a few fields each already got a 413. A list may hold
// [content.MaxListItems] (500) rows or sets, and compound fields nest
// [content.MaxNestingDepth] (4) deep, so a body must be able to carry a full
// list of sets: 500 sets of up to about 60 members and elements each,
// nested lists included, is 30000 fields. The body is 8 MiB, 16 KiB for
// each of those 500 sets (markdown text is the bulk of it); the framework's
// cap on the JSON keys is ten times that. Routes that take no content data
// keep the defaults.
var panelContentLimits = web.Limits{Fields: 30000, Body: 8 << 20}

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
	mw := append(c.panelGate(), inertia.Middleware{
		RootView: namespace + "::cp",
		RootID:   namespace,
		Share:    c.share,
	})
	panel := route.Prefix(c.cfg.ControlPanelPath).Name("skriveri.").Middleware(mw...)

	panel.Get("/", c.dashboard).Name("dashboard")
	panel.Get("/structure", c.structureIndex).Name("structure.index")
	panel.Get("/collections/{collection}", c.entriesIndex).Name("entries.index")
	panel.Get("/collections/{collection}/tree", c.pageTreeEdit).Name("page-tree.edit")
	panel.Put("/collections/{collection}/tree", c.pageTreeSave).Name("page-tree.update").Limits(panelContentLimits)
	panel.Get("/collections/{collection}/create", c.entriesCreate).Name("entries.create")
	panel.Post("/collections/{collection}", c.entriesStore).Name("entries.store").Limits(panelContentLimits)
	panel.Get("/collections/{collection}/{entry}", c.entriesEdit).Name("entries.edit")
	panel.Put("/collections/{collection}/{entry}", c.entriesUpdate).Name("entries.update").Limits(panelContentLimits)
	const working = "/collections/{collection}/{entry}/working-copy"
	panel.Post(working, c.workingCopyAction("save")).Name("entries.working-copy.save").Limits(panelContentLimits)
	panel.Post(working+"/publish", c.workingCopyAction("publish")).Name("entries.working-copy.publish").Limits(panelContentLimits)
	panel.Post(working+"/discard", c.workingCopyAction("discard")).Name("entries.working-copy.discard").Limits(panelContentLimits)
	panel.Delete("/collections/{collection}/{entry}", c.entriesDestroy).Name("entries.destroy")

	// The relationship field's JSON endpoints. Their paths have one
	// segment more than an entry's, so no entry ID can shadow them.
	api := panel.JSON()
	api.Post("/structure", c.structureSave).Name("structure.save").Limits(panelContentLimits)
	api.Get("/collections/{collection}/entries/search", c.entriesSearch).Name("entries.search")
	api.Get("/collections/{collection}/entries/lookup", c.entriesLookup).Name("entries.lookup")
	c.assetRoutes(panel)
	c.taxonomyRoutes(panel)
	c.globalRoutes(panel)
	c.navigationRoutes(panel)
	c.revisionRoutes(panel)
	c.formRoutes(panel)
	c.previewRoutes(panel)
	for _, h := range hooks[PanelRoutes](c) {
		h.PanelRoutes(panel)
	}
}

// panelGate returns the middleware that decide who may use the control
// panel and what context its handlers run in: the gate, then the
// extensions' PanelMiddleware. The public site runs them too, to decide
// whether a request may see a live preview.
func (c *CMS) panelGate() []web.Middleware {
	mw := []web.Middleware{gate{git: c.cfg.GitEnabled, authorize: c.cfg.Authorize, user: c.cfg.User, home: c.cfg.ControlPanelPath}}
	for _, h := range hooks[PanelMiddleware](c) {
		mw = append(mw, h.PanelMiddleware()...)
	}

	return mw
}

// gate lets through only the visitors who may use the control panel.
//
// With no authorize function, the panel is open in the local environment
// and closed to everyone elsewhere. With one, a guest fails as
// auth.Authenticate fails them (a redirect to the route named login, or a
// 401), and a signed-in user gets the panel only when authorize allows.
type gate struct {
	git       bool
	authorize func(r *web.Request) (bool, error)
	// user describes the panel's user, or is nil.
	user func(r *web.Request) (User, error)
	// home is the panel's path, where a denied Inertia visit that isn't a
	// GET goes to show its error.
	home string
}

// Handle answers the panel's requests that the gate refuses, and passes
// the rest on. With a user function, it passes them on acting for the
// user (see WithActor).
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

		r = r.WithContext(WithActor(r, Actor(u)))
	} else if g.git {
		// Credit signed-in editors without changing the authorization actor.
		r = r.WithContext(context.WithValue(r, gitSource{}, auth.ID(r)))
	}

	if g.git && r.Method != http.MethodGet && r.Header.Get("X-Inertia") == "true" {
		var failed atomic.Bool
		res := next(r.WithContext(context.WithValue(r, gitFailureKey{}, &failed)))
		if failed.Load() {
			inertia.Flash(r, "error", "Content saved, but Git reported an error. Ask an administrator to check the commit. Do not repeat the save.")
		}
		return res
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
// view, and links the Assets page; its collections are empty when they
// cannot be read, such as when the content store cannot open, so the
// panel still renders and the dashboard can explain the problem. With an
// Authorizer installed, can says what the user may do, so the panel hides
// what they may not. Flash messages are not props: handlers flash them
// with inertia.Flash. The PanelSharers add to them last.
func (c *CMS) share(r *web.Request) (inertia.Props, error) {
	nav := []map[string]any{}
	cols, err := c.Collections(r)
	if err == nil {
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
			"globals":     c.globalsNav(r),
			"navigation":  c.navigationVisible(r),
			"structure":   c.Can(r, StructureAbility()),
			"assets":      map[string]any{"url": c.cfg.ControlPanelPath + "/assets"},
			"taxonomies":  c.taxonomyNav(r),
			"forms":       c.formsNav(r),
		},
	}

	if a, ok := ActorFrom(r); ok {
		user := map[string]any{"id": a.ID}
		if a.Name != "" {
			user["name"] = a.Name
		}
		if a.Email != "" {
			user["email"] = a.Email
		}
		props["user"] = user
	} else if id := auth.ID(r); id != "" {
		props["user"] = map[string]any{"id": id}
	}
	if c.authorizes() {
		props["can"] = c.canProps(r, cols)
	}
	for _, h := range hooks[PanelSharer](c) {
		if err := h.PanelShare(r, props); err != nil {
			return nil, err
		}
	}

	return props, nil
}

// canProps returns the shared prop can: what ctx may do with each
// collection and global set it may view, with assets, and whether it may
// see the content's problems, as the installed Authorizers say.
func (c *CMS) canProps(ctx context.Context, cols []*content.Collection) map[string]any {
	collections := map[string]any{}
	for _, col := range cols {
		perms := map[string]bool{}
		for _, a := range content.EntryActions {
			perms[string(a)] = c.Can(ctx, EntryAbility(a, col.Handle))
		}
		collections[col.Handle] = perms
	}
	asset := func(action string) bool { return c.Can(ctx, Ability{Action: action, Kind: AbilityAssets}) }

	return map[string]any{
		"collections": collections,
		"assets": map[string]bool{
			"view":    asset("view"),
			"upload":  asset("upload"),
			"delete":  asset("delete"),
			"folders": c.Can(ctx, Ability{Action: "manage", Kind: AbilityAssetFolders}),
		},
		"problems":   c.problemsAllowed(ctx),
		"taxonomies": c.taxonomyCan(ctx),
		"globals":    c.globalsCan(ctx),
		"forms":      c.formsCan(ctx),
	}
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

// dashboard answers GET / with the collections, their entry counts, and the
// content's problems. It renders even when the content cannot be read, such
// as when the store cannot open or the database has no entries table, and
// lists why among the problems, so the panel explains what to fix rather
// than failing.
func (c *CMS) dashboard(r *web.Request) *web.Response {
	problems := c.Problems(r)
	if problems == nil {
		problems = []Problem{}
	}
	// A user who may not see problems sees none, but still sees why the
	// collections can't be listed.
	showProblems := c.problemsAllowed(r)
	list := []map[string]any{}
	cols, err := c.Collections(r)
	if err != nil {
		// Problems reports a store that cannot open; report anything else.
		problems = addProblem(problems, c.problem(c.cfg.ContentPath, ProblemUnreadable, err.Error()))
	}
	var countErr error
	for _, col := range cols {
		n := 0
		if countErr == nil {
			n, countErr = c.CountEntries(r, content.NewQuery(col.Handle))
			if countErr != nil {
				n = 0
				p := c.problem(col.Handle, ProblemUnreadable, countErr.Error())
				if c.usesDatabase() {
					p = c.databaseProblem(countErr)
				}
				if showProblems {
					problems = addProblem(problems, p)
				}
			}
		}
		item := collectionJSON(col)
		item["count"] = n
		list = append(list, item)
	}

	return inertia.Render("Dashboard", inertia.Props{"collections": list, "problems": problems, "forms": c.dashboardForms(r)})
}

// addProblem appends p unless a problem with the same path or message is
// already listed.
func addProblem(problems []Problem, p Problem) []Problem {
	for _, q := range problems {
		if q.Path == p.Path || q.Message == p.Message {
			return problems
		}
	}

	return append(problems, p)
}
