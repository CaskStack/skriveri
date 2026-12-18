package skriveri

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func (c *CMS) navigationRoutes(panel *routing.Router) {
	panel.Get("/navigation", c.navigationIndex).Name("navigation.index")
	panel.Get("/navigation/create", c.navigationEdit).Name("navigation.create")
	panel.Get("/navigation/{menu}/edit", c.navigationEdit).Name("navigation.edit")
	panel.Post("/navigation", c.navigationSave).Name("navigation.store").Limits(panelContentLimits)
	panel.Put("/navigation/{menu}", c.navigationSave).Name("navigation.update").Limits(panelContentLimits)
	panel.Delete("/navigation/{menu}", c.navigationDestroy).Name("navigation.destroy")
}

func (c *CMS) navigationVisible(ctx context.Context) bool {
	if c.Can(ctx, NavigationAbility(content.ActionCreate, "")) {
		return true
	}
	menus, err := c.Navigations(ctx)
	return err == nil && len(menus) > 0
}

func (c *CMS) navigationIndex(r *web.Request) *web.Response {
	menus, err := c.Navigations(r)
	if err != nil {
		return c.PanelFailure(r, err)
	}
	rows := make([]map[string]any, 0, len(menus))
	for _, m := range menus {
		rows = append(rows, map[string]any{"handle": m.Handle, "title": m.Title,
			"can_edit":   c.Can(r, NavigationAbility(content.ActionEdit, m.Handle)),
			"can_delete": c.Can(r, NavigationAbility(content.ActionDelete, m.Handle))})
	}
	return c.render(r, &PanelPage{Component: "Navigation/Index", Props: inertia.Props{
		"menus": rows, "can_create": c.Can(r, NavigationAbility(content.ActionCreate, "")),
	}})
}

func (c *CMS) navigationEdit(r *web.Request) *web.Response {
	handle := r.PathValue("menu")
	creating := handle == ""
	m := &content.Navigation{}
	if creating {
		if err := c.Authorize(r, NavigationAbility(content.ActionCreate, "")); err != nil {
			return c.PanelFailure(r, err)
		}
	} else {
		var err error
		m, err = c.Navigation(r, handle)
		if err != nil {
			return c.PanelFailure(r, err)
		}
	}
	// Only the entries the menu links to: the picker searches for others.
	entries := []map[string]string{}
	seen := map[string]bool{}
	var link func([]content.NavigationItem)
	link = func(items []content.NavigationItem) {
		for _, it := range items {
			if it.Entry != "" && !seen[it.Entry] {
				seen[it.Entry] = true
				if e, err := c.Entry(r, it.Entry); err == nil && e != nil {
					entries = append(entries, map[string]string{"id": e.ID, "title": entryTitle(e), "collection": e.Collection, "slug": e.Slug})
				}
			}
			link(it.Children)
		}
	}
	link(m.Items)
	items := m.Items
	if items == nil {
		items = []content.NavigationItem{}
	}
	version := ""
	if !creating {
		version = storage.NavigationVersion(m)
	}
	return c.render(r, &PanelPage{Component: "Navigation/Edit", Props: inertia.Props{
		"menu":         map[string]any{"handle": handle, "title": m.Title, "items": items},
		"live_version": version,
		"creating":     creating, "entries": entries,
		"can_edit":   creating || c.Can(r, NavigationAbility(content.ActionEdit, handle)),
		"can_delete": !creating && c.Can(r, NavigationAbility(content.ActionDelete, handle)),
	}})
}

func (c *CMS) navigationSave(r *web.Request) *web.Response {
	handle := r.PathValue("menu")
	creating := r.Method == http.MethodPost
	action := content.ActionEdit
	if creating {
		action = content.ActionCreate
	}
	if err := c.Authorize(r, NavigationAbility(action, handle)); err != nil {
		return c.PanelFailure(r, err)
	}
	var body struct {
		Version string                   `json:"version"`
		Handle  string                   `json:"handle"`
		Title   string                   `json:"title"`
		Items   []content.NavigationItem `json:"items"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
		return web.Abortf(http.StatusBadRequest, "Send one menu with a handle, title and items array.")
	}
	m := &content.Navigation{Handle: strings.TrimSpace(body.Handle), Title: strings.TrimSpace(body.Title), Items: body.Items}
	var invalid validation.Errors
	if !content.ValidHandle(m.Handle) {
		invalid.Add("handle", "Use a valid menu handle, such as main.")
	}
	if !creating && m.Handle != handle {
		invalid.Add("handle", "A saved menu's handle cannot change.")
	}
	if m.Title == "" {
		invalid.Add("title", "Enter a menu title.")
	}
	if m.Items == nil {
		invalid.Add("items", "Send an array of links, or an empty array to clear the menu.")
	}
	if len(invalid) > 0 {
		return invalidResponse(r, invalid)
	}
	var err error
	if creating {
		err = c.CreateNavigation(r, m)
	} else {
		if _, err = c.Navigation(r, handle); err != nil {
			return c.PanelFailure(r, err)
		}
		err = c.SaveNavigation(WithExpectedVersion(r, body.Version), m)
	}
	if err != nil {
		var cfg *content.ConfigError
		switch {
		case errors.Is(err, ErrVersionConflict):
			return panelConflict(r)
		case errors.Is(err, ErrExists):
			invalid.Add("handle", "Choose a different handle. This menu already exists.")
		case errors.As(err, &cfg):
			invalid.Add("items", strings.Join(cfg.Problems, " "))
		default:
			return c.PanelFailure(r, err)
		}
		return invalidResponse(r, invalid)
	}
	inertia.Flash(r, "success", "Menu saved.")
	if !c.Can(r, NavigationAbility(content.ActionView, m.Handle)) {
		return web.RedirectRoute("skriveri.navigation.index")
	}
	return web.RedirectRoute("skriveri.navigation.edit", "menu", m.Handle)
}

func (c *CMS) navigationDestroy(r *web.Request) *web.Response {
	if err := c.DeleteNavigation(r, r.PathValue("menu")); err != nil {
		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", "Menu deleted.")
	return web.RedirectRoute("skriveri.navigation.index")
}
