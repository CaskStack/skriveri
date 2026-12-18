package skriveri

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

type pageTreeRow struct {
	Scheduled bool           `json:"scheduled"`
	Entry     string         `json:"entry"`
	Title     string         `json:"title"`
	Slug      string         `json:"slug"`
	Status    content.Status `json:"status"`
	Children  []pageTreeRow  `json:"children"`
}

func (c *CMS) pageTreeEdit(r *web.Request) *web.Response {
	col, res := c.routeCollection(r)
	if res != nil {
		return res
	}
	if !col.Tree {
		return web.Abort(http.StatusNotFound)
	}
	tree, err := c.PageTree(r, col.Handle)
	if err != nil {
		return c.PanelFailure(r, err)
	}
	entries, err := c.Entries(r, content.NewQuery(col.Handle))
	if err != nil {
		return c.PanelFailure(r, err)
	}
	byID := make(map[string]*content.Entry, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
	}
	now := clockNow(r)
	var rows func([]content.PageTreeItem) []pageTreeRow
	rows = func(items []content.PageTreeItem) []pageTreeRow {
		out := make([]pageTreeRow, 0, len(items))
		for _, item := range items {
			e := byID[item.Entry]
			if e == nil {
				continue
			}
			out = append(out, pageTreeRow{Entry: e.ID, Title: entryTitle(e), Slug: e.Slug, Status: e.Status, Scheduled: scheduled(e, now), Children: rows(item.Children)})
		}
		return out
	}
	return c.render(r, &PanelPage{Component: "PageTrees/Edit", Props: inertia.Props{
		"collection": collectionJSON(col), "items": rows(tree.Items), "can_edit": c.Can(r, EntryAbility(content.ActionEdit, col.Handle)),
		"live_version": storage.PageTreeVersion(tree),
	}})
}

func (c *CMS) pageTreeSave(r *web.Request) *web.Response {
	col, res := c.routeCollection(r)
	if res != nil {
		return res
	}
	if !col.Tree {
		return web.Abort(http.StatusNotFound)
	}
	if err := c.Authorize(r, EntryAbility(content.ActionEdit, col.Handle)); err != nil {
		return c.PanelFailure(r, err)
	}
	var body struct {
		Version string                 `json:"version"`
		Items   []content.PageTreeItem `json:"items"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Items == nil {
		return web.Abortf(http.StatusBadRequest, "Send one page tree with an items array.")
	}
	if err := c.SavePageTree(WithExpectedVersion(r, body.Version), &content.PageTree{Collection: col.Handle, Items: body.Items}); err != nil {
		if errors.Is(err, ErrVersionConflict) {
			return panelConflict(r)
		}
		if cfg, ok := errors.AsType[*content.ConfigError](err); ok {
			var invalid validation.Errors
			invalid.Add("items", strings.Join(cfg.Problems, " "))
			return invalidResponse(r, invalid)
		}
		return c.PanelFailure(r, err)
	}
	inertia.Flash(r, "success", "Page tree saved.")
	return web.RedirectRoute("skriveri.page-tree.edit", "collection", col.Handle)
}
