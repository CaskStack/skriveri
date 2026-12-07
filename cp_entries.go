package skriveri

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// perPage is how many entries the entries index shows on a page.
const perPage = 25

// maxEntryOptions caps the entries a relationship field offers on the edit
// page. A collection with more needs a search endpoint, which the contract
// does not have yet.
const maxEntryOptions = 500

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

	return inertia.Render("Dashboard", inertia.Props{"collections": list, "problems": problems})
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

// indexQuery is the entries index's query string.
type indexQuery struct {
	Search string `json:"search"`
	Status string `json:"status"`
	Page   int    `json:"page"`
}

// entriesIndex answers GET /collections/{collection}.
func (c *CMS) entriesIndex(r *web.Request) *web.Response {
	col, res := c.routeCollection(r)
	if res != nil {
		return res
	}
	filters := indexQuery{Page: 1}
	if err := r.QueryInto(&filters); err != nil {
		return web.Fail(err)
	}
	filters.Search = strings.TrimSpace(filters.Search)
	q := defaultQuery(col)
	switch s := content.Status(filters.Status); s {
	case content.StatusDraft, content.StatusPublished:
		q = q.WithStatus(s)
	default:
		filters.Status = ""
	}
	filters.Page = max(filters.Page, 1)
	q = q.WithLimit(perPage).WithOffset((filters.Page - 1) * perPage)
	entries, total, err := c.SearchEntries(r, q, filters.Search)
	if err != nil {
		return c.unavailable(r, err)
	}
	now := clockNow(r)
	list := make([]map[string]any, len(entries))
	for i, e := range entries {
		list[i] = entrySummaryJSON(e, now)
	}

	return inertia.Render("Entries/Index", inertia.Props{
		"collection": collectionJSON(col),
		"entries":    list,
		"filters":    map[string]any{"search": filters.Search, "status": filters.Status},
		"pagination": map[string]any{"page": filters.Page, "per_page": perPage, "total": total},
	})
}

// entriesCreate answers GET /collections/{collection}/create.
func (c *CMS) entriesCreate(r *web.Request) *web.Response {
	col, res := c.routeCollection(r)
	if res != nil {
		return res
	}
	// The form would be refused on save; say so before it is filled in.
	if err := c.Allow(r, content.EntryPermission(content.ActionCreate, col.Handle)); err != nil {
		if ferr := asForbidden(err); ferr != nil {
			return forbidden(r, ferr)
		}
		return c.unavailable(r, err)
	}

	return c.editPage(r, col, nil)
}

// entriesEdit answers GET /collections/{collection}/{entry}.
func (c *CMS) entriesEdit(r *web.Request) *web.Response {
	col, e, res := c.routeEntry(r)
	if res != nil {
		return res
	}

	return c.editPage(r, col, e)
}

// editPage renders Entries/Edit for e, or for a new entry when e is nil.
func (c *CMS) editPage(r *web.Request, col *content.Collection, e *content.Entry) *web.Response {
	bp, err := c.Blueprint(r, col.Handle)
	if err != nil {
		return c.unavailable(r, err)
	}
	related := map[string]any{}
	for _, f := range bp.Fields {
		if f.Type != "entries" {
			continue
		}
		handle, _ := f.Config["collection"].(string)
		if handle == "" {
			handle = col.Handle
		}
		choices, err := c.entryOptions(r, handle)
		if err != nil {
			return c.unavailable(r, err)
		}
		related[f.Handle] = choices
	}
	var entry any
	if e != nil {
		entry = entryJSON(e, bp, clockNow(r))
	}

	return inertia.Render("Entries/Edit", inertia.Props{
		"collection": collectionJSON(col),
		"blueprint":  blueprintJSON(bp, col),
		"entry":      entry,
		"options":    map[string]any{"entries": related},
	})
}

// entryOptions lists up to maxEntryOptions entries of a collection as
// {id, title} choices, in the collection's default order. An unknown
// collection offers none.
func (c *CMS) entryOptions(r *web.Request, collection string) ([]map[string]string, error) {
	out := []map[string]string{}
	col, err := c.Collection(r, collection)
	if errors.Is(err, storage.ErrNotFound) || asForbidden(err) != nil {
		// A user who may not view the collection gets no choices from it.
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := c.Entries(r, defaultQuery(col).WithLimit(maxEntryOptions))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		out = append(out, map[string]string{"id": e.ID, "title": entryTitle(e)})
	}

	return out, nil
}

// entriesStore answers POST /collections/{collection}.
func (c *CMS) entriesStore(r *web.Request) *web.Response {
	col, res := c.routeCollection(r)
	if res != nil {
		return res
	}
	e := &content.Entry{Collection: col.Handle}
	if res := c.save(r, e); res != nil {
		return res
	}
	inertia.Flash(r, "success", "Entry created.")

	return web.RedirectRoute("skriveri.entries.edit", "collection", col.Handle, "entry", e.ID)
}

// entriesUpdate answers PUT /collections/{collection}/{entry}.
func (c *CMS) entriesUpdate(r *web.Request) *web.Response {
	col, e, res := c.routeEntry(r)
	if res != nil {
		return res
	}
	if res := c.save(r, e); res != nil {
		return res
	}
	inertia.Flash(r, "success", "Entry saved.")
	if r.Header.Get("Referer") != "" {
		return web.Back()
	}

	return web.RedirectRoute("skriveri.entries.edit", "collection", col.Handle, "entry", e.ID)
}

// entriesDestroy answers DELETE /collections/{collection}/{entry}.
func (c *CMS) entriesDestroy(r *web.Request) *web.Response {
	col, e, res := c.routeEntry(r)
	if res != nil {
		return res
	}
	if err := c.DeleteEntry(r, e.ID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if ferr := asForbidden(err); ferr != nil {
			return forbidden(r, ferr)
		}
		return web.Fail(err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Entry %q deleted.", entryTitle(e)))

	return web.RedirectRoute("skriveri.entries.index", "collection", col.Handle)
}

// entryPayload is the JSON body of POST and PUT.
type entryPayload struct {
	Slug   string         `json:"slug"`
	Status string         `json:"status"`
	Date   *string        `json:"date"`
	Data   map[string]any `json:"data"`
}

// save reads the request's payload into e and saves it through the
// service, setting e.ID. It returns nil on success, and otherwise the
// response to send: validation errors, or a failure.
func (c *CMS) save(r *web.Request, e *content.Entry) *web.Response {
	p, res := readPayload(r)
	if res != nil {
		return res
	}
	e.Slug = p.Slug
	e.Status = content.Status(p.Status)
	e.Data = p.Data
	e.Date = time.Time{}
	if p.Date != nil && *p.Date != "" {
		d, err := parseEntryDate(*p.Date)
		if err != nil {
			// Report the date with everything else that is wrong.
			err := c.ValidateEntry(r, e, content.FieldError{
				Field:   content.AttrDate,
				Rule:    dateFormatRule,
				Message: fmt.Sprintf("date %q is not a date: use RFC 3339, such as \"2024-05-01T14:30:00Z\", or YYYY-MM-DD", *p.Date),
			})
			return c.saveFailure(r, e, err)
		}
		e.Date = d
	}
	saved, err := c.SaveEntry(r, e)
	if err != nil {
		return c.saveFailure(r, e, err)
	}
	e.ID = saved.ID

	return nil
}

// readPayload decodes the JSON body. Numbers decode as json.Number, so an
// integer field receives the exact integer rather than a float64.
func readPayload(r *web.Request) (*entryPayload, *web.Response) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, web.Fail(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	p := &entryPayload{}
	if err := dec.Decode(p); err != nil {
		return nil, web.Abortf(http.StatusBadRequest, `The request body must be a JSON object such as {"slug": "hello", "status": "draft", "date": null, "data": {}}: %v`, err)
	}

	return p, nil
}

// dateFormatRule is the rule of the validation error the panel reports for
// a date it cannot read.
const dateFormatRule = "date_format"

// parseEntryDate reads an entry's date: RFC 3339, or YYYY-MM-DD for
// midnight UTC.
func parseEntryDate(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}

	return time.Parse(time.DateOnly, s)
}

// saveFailure maps an error from SaveEntry to a response: validation
// errors keyed slug, status, date, or data.<field handle>, worded for the
// people using the panel (see panelMessage), or a failure.
func (c *CMS) saveFailure(r *web.Request, e *content.Entry, err error) *web.Response {
	var verr *content.ValidationError
	var taken *storage.SlugTakenError
	if ferr := asForbidden(err); ferr != nil {
		return forbidden(r, ferr)
	}
	switch {
	case errors.As(err, &verr):
		bp, _ := c.Blueprint(r, e.Collection)
		var invalid validation.Errors
		for _, fe := range verr.Errors {
			key := fe.Field
			if !content.IsReserved(key) {
				key = "data." + key
			}
			if len(invalid.Messages(key)) == 0 {
				invalid.Add(key, panelMessage(fe, bp))
			}
		}
		return invalidResponse(r, invalid)
	case errors.As(err, &taken):
		var invalid validation.Errors
		invalid.Add(content.AttrSlug, fmt.Sprintf("Another entry in this collection already uses the slug %q: choose another, such as %q.", taken.Slug, taken.Slug+"-2"))
		return invalidResponse(r, invalid)
	case errors.Is(err, storage.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(fmt.Errorf("skriveri: saving entry %q in collection %q: %w", e.Slug, e.Collection, err))
}

// invalidResponse answers a failed save as the framework answers failed
// validation: a browser or Inertia visit goes back with the errors in the
// session, so Inertia puts them in the page's errors prop, and a JSON
// client gets a 422.
//
// Unlike the framework's own redirect, it flashes no old input: Inertia
// keeps the form's state on the client, and an entry's body can be larger
// than a cookie session holds.
func invalidResponse(r *web.Request, invalid validation.Errors) *web.Response {
	if r.HasSession() && !r.ExpectsJSON() {
		r.Session().FlashErrors("", invalid)
		return web.Back()
	}

	return web.InvalidErrors(invalid)
}

// sentence makes a validation message read on its own under a field: "is
// required: ..." becomes "This field is required: ...".
func sentence(msg string) string {
	if strings.HasPrefix(msg, "is ") || strings.HasPrefix(msg, "must ") {
		msg = "This field " + msg
	} else if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}

	return msg
}

// routeCollection returns the collection the route names, or a 404.
func (c *CMS) routeCollection(r *web.Request) (*content.Collection, *web.Response) {
	col, err := c.Collection(r, r.PathValue("collection"))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, web.Abort(http.StatusNotFound)
	}
	if ferr := asForbidden(err); ferr != nil {
		return nil, forbidden(r, ferr)
	}
	if err != nil {
		return nil, c.unavailable(r, err)
	}

	return col, nil
}

// unavailable answers a page that cannot read the content it shows, such
// as when the content store cannot open or the database has no entries
// table. A visit to a page goes to the dashboard, which lists the problem
// and what fixes it, with the error flashed; anything else, such as a save,
// fails as usual.
func (c *CMS) unavailable(r *web.Request, err error) *web.Response {
	if ferr := asForbidden(err); ferr != nil {
		return forbidden(r, ferr)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead || !r.HasSession() {
		return web.Fail(err)
	}
	inertia.Flash(r, "error", "The content can't be read right now, so that page can't be shown. The dashboard lists what to fix.")

	return web.RedirectRoute("skriveri.dashboard")
}

// routeEntry returns the collection and entry the route names, or a 404,
// including for an entry of another collection.
func (c *CMS) routeEntry(r *web.Request) (*content.Collection, *content.Entry, *web.Response) {
	col, res := c.routeCollection(r)
	if res != nil {
		return nil, nil, res
	}
	e, err := c.Entry(r, r.PathValue("entry"))
	if errors.Is(err, storage.ErrNotFound) || err == nil && e.Collection != col.Handle || asForbidden(err) != nil {
		// An entry of a collection the user may not view, given under the
		// route of one they may, is not this collection's: a 404.
		return nil, nil, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return nil, nil, c.unavailable(r, err)
	}

	return col, e, nil
}
