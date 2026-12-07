package skriveri

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// globalRoutes adds the control panel's globals pages: one page per global
// set, which shows and saves its values.
func (c *CMS) globalRoutes(panel *routing.Router) {
	panel.Get("/globals/{global}", c.globalsEdit).Name("globals.edit")
	panel.Put("/globals/{global}", c.globalsUpdate).Name("globals.update")
}

// globalsNav returns the shared prop nav.globals: the global sets the
// actor in ctx may view, in the panel's site, empty when they cannot be
// read.
func (c *CMS) globalsNav(ctx context.Context) []map[string]any {
	sets, err := c.Globals(ctx)
	if err != nil {
		return []map[string]any{}
	}
	nav := make([]map[string]any, 0, len(sets))
	for _, set := range sets {
		if c.inPanelSite(ctx, set.InSite) {
			nav = append(nav, map[string]any{"handle": set.Handle, "title": globalTitle(set)})
		}
	}

	return nav
}

// globalsCan returns can.globals: what the actor in ctx, with the
// permissions perms, may do with each global set it may view.
func (c *CMS) globalsCan(ctx context.Context, perms *content.PermissionSet) map[string]any {
	out := map[string]any{}
	sets, err := c.Globals(ctx)
	if err != nil {
		return out
	}
	for _, g := range sets {
		abilities := map[string]bool{}
		for _, a := range content.GlobalActions {
			abilities[string(a)] = perms.CanGlobals(a, g.Handle)
		}
		out[g.Handle] = abilities
	}

	return out
}

// globalsEdit answers GET /globals/{global}: the Globals/Edit page, in
// the panel's site.
func (c *CMS) globalsEdit(r *web.Request) *web.Response {
	g, res := c.routeGlobal(r)
	if res != nil {
		return res
	}
	related := map[string]any{}
	terms := map[string]any{}
	for _, f := range g.Blueprint.Fields {
		switch f.Type {
		case "entries":
			opts, err := c.entriesFieldOptions(r, globalEntryTargets(f), entryIDs(g.Data[f.Handle]))
			if err != nil {
				return c.unavailable(r, err)
			}
			related[f.Handle] = opts
		case content.TermsFieldType:
			opts, err := c.termsFieldOptions(r, f, stringList(g.Data[f.Handle]))
			if err != nil {
				return c.unavailable(r, err)
			}
			terms[f.Handle] = opts
		}
	}

	global := globalJSON(g)
	props := inertia.Props{
		"global":    global,
		"blueprint": blueprintJSON(g.Blueprint, nil),
		"values":    dataJSON(g.Data, g.Blueprint),
		"options":   map[string]any{"entries": related, "terms": terms},
	}
	sites, err := c.globalSiteProps(r, g, global)
	if err != nil {
		return c.unavailable(r, err)
	}
	for k, v := range sites {
		props[k] = v
	}

	return inertia.Render("Globals/Edit", props)
}

// globalEntryTargets returns the collections an entries field of a global
// set links to: its config's collection. A global set has no collection
// of its own to fall back on, so a field that names none links to a
// collection that does not exist, which the field reports.
func globalEntryTargets(f content.Field) []string {
	handle, _ := f.Config["collection"].(string)

	return []string{handle}
}

// globalPayload is the JSON body of PUT /globals/{global}.
type globalPayload struct {
	Data map[string]any `json:"data"`
	// Message says what changed and why, for the set's history.
	Message string `json:"message"`
}

// globalsUpdate answers PUT /globals/{global}: it saves the set's values,
// all of them, as the page sends them. A user who may not edit the set is
// refused with the edit permission named, even when they may not view it.
func (c *CMS) globalsUpdate(r *web.Request) *web.Response {
	if err := c.allowGlobals(r, content.ActionEdit, r.PathValue("global")); err != nil {
		return c.unavailable(r, err)
	}
	g, res := c.routeGlobal(r)
	if res != nil {
		return res
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	p := &globalPayload{}
	if err := dec.Decode(p); err != nil {
		return web.Abortf(http.StatusBadRequest, `The request body must be a JSON object such as {"data": {"site_name": "My site"}}: %v`, err)
	}
	if _, err := c.SaveGlobal(c.panelChange(r, p.Message), g.Set.Handle, p.Data); err != nil {
		return c.globalSaveFailure(r, g, err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("%s saved.", g.Title()))
	if r.Header.Get("Referer") != "" {
		return web.Back()
	}

	return web.RedirectRoute("skriveri.globals.edit", "global", g.Set.Handle)
}

// globalSaveFailure maps an error from SaveGlobal to a response: validation
// errors keyed data.<field handle>, worded for people, or a failure.
func (c *CMS) globalSaveFailure(r *web.Request, g *Global, err error) *web.Response {
	var verr *content.ValidationError
	if ferr := asForbidden(err); ferr != nil {
		return forbidden(r, ferr)
	}
	switch {
	case errors.As(err, &verr):
		var invalid validation.Errors
		for _, fe := range verr.Errors {
			key := "data." + fe.Field
			if len(invalid.Messages(key)) == 0 {
				invalid.Add(key, panelMessage(fe, g.Blueprint))
			}
		}
		return invalidResponse(r, invalid)
	case errors.Is(err, storage.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(fmt.Errorf("skriveri: saving global set %q: %w", g.Set.Handle, err))
}

// routeGlobal returns the global set the route names, with its values, or
// a 404 for an unknown set and a 403 for one the user may not view.
func (c *CMS) routeGlobal(r *web.Request) (*Global, *web.Response) {
	g, err := c.Global(r, r.PathValue("global"))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, web.Abort(http.StatusNotFound)
	}
	if ferr := asForbidden(err); ferr != nil {
		return nil, forbidden(r, ferr)
	}
	if err != nil {
		return nil, c.unavailable(r, err)
	}

	return g, nil
}

// globalJSON returns a GlobalSet as the panel's contract describes it.
func globalJSON(g *Global) map[string]any {
	return map[string]any{
		"handle":     g.Set.Handle,
		"title":      g.Title(),
		"blueprint":  g.Blueprint.Handle,
		"updated_at": timeOrNull(g.UpdatedAt),
		"revisions":  g.Set.Revisions,
	}
}
