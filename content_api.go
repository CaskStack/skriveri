package skriveri

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// ContentRoutes adds a read-only JSON index and detail route under
// /api/v1/entries/{collection}, once per public site. Only collections
// named in expose are public here. Each value lists explicit leaf definition
// paths such as "title", "seo.title", "cast.name" and "blocks.text.body".
// Selecting a compound by itself grants no access to its children. Use
// [CMS.ContentExposure] to review a selection before upgrading from v0.12.
//
// Register these routes before a catch-all page route. For private clients
// pass a router with the application's authentication middleware attached.
// See docs/content-api.md for the wire format and limits.
func (c *CMS) ContentRoutes(route *routing.Router, expose map[string][]string) {
	if len(expose) == 0 {
		return
	}
	fields := make(map[string][]string, len(expose))
	for handle, names := range expose {
		fields[handle] = slices.Clone(names)
	}
	register := func(route *routing.Router, name string, in func(*content.Collection) bool) {
		const path = "/api/v1/entries/{collection}"
		api := route.JSON()
		prefix := "skriveri.content." + name
		api.Get(path, c.contentHandler(fields, in, false)).Name(prefix + "index")
		api.Get(path+"/{slug}", c.contentHandler(fields, in, true)).Name(prefix + "show")
	}
	if pr, ok := hook[PublicRouter](c); ok {
		pr.PublicRoutes(route, register)
		return
	}
	register(route, "", nil)
}

type contentItem struct {
	Slug   string         `json:"slug"`
	Date   string         `json:"date,omitempty"`
	Fields map[string]any `json:"fields"`
}

func (c *CMS) contentHandler(expose map[string][]string, in func(*content.Collection) bool, detail bool) web.Handler {
	return func(r *web.Request) *web.Response {
		handle, slug := r.PathValue("collection"), r.PathValue("slug")
		fields, ok := expose[handle]
		if !ok || !content.ValidHandle(handle) || (detail && !content.ValidSlug(slug)) {
			return contentFailure(storage.ErrNotFound)
		}
		col, err := c.Collection(r, handle)
		if err != nil {
			return contentFailure(err)
		}
		if in != nil && !in(col) {
			return contentFailure(storage.ErrNotFound)
		}
		page, size, ok := contentPage(r.URL.RawQuery, detail)
		if !ok {
			return contentError(http.StatusBadRequest, "invalid_query", "Use only page (1–1000000) and per_page (1–100) on the index, and no parameters on a single entry.")
		}
		q := defaultQuery(col).WithLimit(size).WithOffset((page - 1) * size)
		if detail {
			q = content.NewQuery(handle).Where(content.AttrSlug, content.Eq, slug).WithLimit(1)
		}
		// Use the public service before its live preview overlay, even if
		// application middleware already loaded an editor's preview.
		entries, total, err := c.published(r, q, false)
		if err != nil {
			return contentFailure(err)
		}
		if detail && len(entries) == 0 {
			return contentFailure(storage.ErrNotFound)
		}
		bp, err := c.Blueprint(r, handle)
		if err != nil {
			return contentFailure(err)
		}
		project := c.contentFields(bp, fields)
		items := make([]contentItem, 0, len(entries))
		for _, e := range entries {
			item := contentItem{Slug: e.Slug, Fields: project(e)}
			if !e.Date.IsZero() {
				item.Date = e.Date.UTC().Format(time.RFC3339Nano)
			}
			items = append(items, item)
		}
		if detail {
			return contentJSON(map[string]any{"data": items[0]})
		}
		return contentJSON(map[string]any{"data": items, "meta": map[string]int{"page": page, "per_page": size, "total": total}})
	}
}

// Parse the raw query so a malformed parameter cannot silently disappear.
func contentPage(raw string, detail bool) (int, int, bool) {
	page, size := 1, DefaultPerPage
	params, err := url.ParseQuery(raw)
	if err != nil || (detail && len(params) > 0) {
		return 0, 0, false
	}
	for key, values := range params {
		if len(values) != 1 {
			return 0, 0, false
		}
		n, err := strconv.Atoi(values[0])
		if err != nil || n < 1 || values[0][0] == '+' {
			return 0, 0, false
		}
		switch {
		case key == "page" && n <= 1000000:
			page = n
		case key == "per_page" && n <= 100:
			size = n
		default:
			return 0, 0, false
		}
	}
	return page, size, true
}

func contentJSON(body any) *web.Response {
	return web.JSON(body).WithHeader("Cache-Control", "no-store").WithHeader("X-Content-Type-Options", "nosniff")
}

func contentError(status int, code, message string) *web.Response {
	return contentJSON(map[string]any{"error": map[string]string{"code": code, "message": message}}).WithStatus(status)
}

func contentFailure(err error) *web.Response {
	var denied *ForbiddenError
	if errors.Is(err, storage.ErrNotFound) || errors.As(err, &denied) {
		return contentError(http.StatusNotFound, "not_found", "Content not found.")
	}
	return contentError(http.StatusInternalServerError, "server_error", "Could not read content.")
}
