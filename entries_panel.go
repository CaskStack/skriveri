package skriveri

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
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

// indexQuery is the entries index's query string.
type indexQuery struct {
	Search   string `json:"search"`
	FullText string `json:"full_text"`
	Status   string `json:"status"`
	Page     int    `json:"page"`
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
	q := defaultQuery(col).WithFullText(filters.FullText == "1")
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
		"filters":    map[string]any{"search": filters.Search, "full_text": q.FullText, "status": filters.Status},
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
	if err := c.allowEntries(r, content.ActionCreate, col.Handle); err != nil {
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
	var data map[string]any
	if e != nil {
		data = e.Data
	}
	working, draft, err := c.panelWorkingCopy(r, e, bp)
	if err != nil {
		return c.unavailable(r, err)
	}
	if draft != nil {
		data = draft.Data
	}
	options, err := c.fieldOptions(r, bp, col, data)
	if err != nil {
		return c.unavailable(r, err)
	}
	var entry any
	props := inertia.Props{
		"collection": collectionJSON(col),
		"blueprint":  blueprintJSON(c.FieldTypes(), bp, col),
		"options":    options,
		"kept_sets":  c.keptSetsJSON(bp.Fields, data),
	}
	if e != nil {
		props["live_version"] = EntryVersion(e)
		entry = c.presentEntry(r, SurfacePanel, e, entryJSON(e, bp, clockNow(r)))
	}
	if working != nil {
		props["working_copy"] = working
	}
	props["entry"] = entry
	props["preview"] = c.previewProps(r, col, e)

	return c.render(r, &PanelPage{Component: "Entries/Edit", Props: props, Collection: col, Entry: e})
}

// entryTargets returns the handles of the collections an entries field
// links to: its config's collection, or the collection the field is shown
// for when it names none.
func entryTargets(f content.Field, col *content.Collection) []string {
	if handle, _ := f.Config["collection"].(string); handle != "" {
		return []string{handle}
	}

	return []string{col.Handle}
}

// entryIDs returns an entries field's stored value as IDs, skipping
// anything that is not a string.
func entryIDs(v any) []string {
	var ids []string
	switch list := v.(type) {
	case []string:
		ids = append(ids, list...)
	case []any:
		for _, item := range list {
			if id, ok := item.(string); ok {
				ids = append(ids, id)
			}
		}
	}

	return ids
}

// Access to an entries field's target collection, as the edit page
// reports it.
const (
	accessOK        = "ok"
	accessForbidden = "forbidden"
	accessMissing   = "missing"
)

// entriesFieldOptions returns what the edit page sends for one entries
// field: its target collections, with whether the user may search them,
// and the entries it links to, as EntryOptions keyed by ID (null for an ID
// none of the targets the user may view holds). The field searches and
// looks up anything else through the JSON endpoints.
func (c *CMS) entriesFieldOptions(r *web.Request, targets []string, ids []string) (map[string]any, error) {
	collections := make([]map[string]any, 0, len(targets))
	selected := map[string]any{}
	var viewable []string
	for _, handle := range targets {
		target := map[string]any{"handle": handle, "title": titleize(handle), "access": accessOK}
		col, err := c.Collection(r, handle)
		switch {
		case asForbidden(err) != nil:
			// The user may not see the collection, or so much as its
			// title: the field shows the stored IDs as they are.
			target["access"] = accessForbidden
		case errors.Is(err, storage.ErrNotFound):
			target["access"] = accessMissing
		case err != nil:
			return nil, err
		default:
			target["title"] = collectionTitle(col)
			viewable = append(viewable, handle)
		}
		collections = append(collections, target)
	}
	if len(viewable) > 0 && len(ids) > 0 {
		now := clockNow(r)
		for _, id := range ids {
			selected[id] = nil
		}
		for start := 0; start < len(ids); start += MaxEntryLookups {
			batch := ids[start:min(start+MaxEntryLookups, len(ids))]
			for _, handle := range viewable {
				found, err := c.LookupEntries(r, handle, batch)
				if err != nil {
					return nil, err
				}
				for id, e := range found {
					if e != nil && selected[id] == nil {
						selected[id] = entryOptionJSON(e, now)
					}
				}
			}
		}
	}

	return map[string]any{"collections": collections, "selected": selected}, nil
}

// The limits of the relationship field's search endpoint.
const (
	defaultEntrySearchLimit = 20
	maxEntrySearchLimit     = 50
)

// entriesSearch answers GET /collections/{collection}/entries/search
// ?q=&limit=&exclude= with the entries a relationship field may pick:
// those whose title or slug contains q, ignoring case, in the
// collection's default order (every entry when q is empty), as
// {entries: EntryOption[], has_more}. exclude leaves out one ID, the entry
// being edited.
func (c *CMS) entriesSearch(r *web.Request) *web.Response {
	col, res := c.jsonCollection(r)
	if res != nil {
		return res
	}
	query := r.URL.Query()
	limit := defaultEntrySearchLimit
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxEntrySearchLimit {
			msg := fmt.Sprintf("limit must be a whole number from 1 to %d; got %q.", maxEntrySearchLimit, raw)
			return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, msg, map[string][]string{"limit": {msg}})
		}
		limit = n
	}
	exclude := query.Get("exclude")
	// One more than the page shows tells whether there are more, and one
	// more again makes up for the excluded entry, if it is among them.
	entries, _, err := c.SearchEntries(r, defaultQuery(col).WithLimit(limit+2), query.Get("q"))
	if err != nil {
		return entriesJSONFailure(err)
	}
	now := clockNow(r)
	out := make([]map[string]any, 0, limit)
	more := false
	for _, e := range entries {
		if exclude != "" && e.ID == exclude {
			continue
		}
		if len(out) == limit {
			more = true
			break
		}
		out = append(out, entryOptionJSON(e, now))
	}

	return web.JSON(map[string]any{"entries": out, "has_more": more})
}

// entriesLookup answers GET /collections/{collection}/entries/lookup
// ?id=a&id=b with {entries: {id: EntryOption | null}}: null for an ID with
// no entry in the collection.
func (c *CMS) entriesLookup(r *web.Request) *web.Response {
	col, res := c.jsonCollection(r)
	if res != nil {
		return res
	}
	q := r.URL.Query()
	ids := append(q["id"], q["id[]"]...)
	if len(ids) > MaxEntryLookups {
		msg := fmt.Sprintf("Ask for at most %d entries at once.", MaxEntryLookups)
		return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, msg,
			map[string][]string{"id": {fmt.Sprintf("Ask for at most %d IDs.", MaxEntryLookups)}})
	}
	found, err := c.LookupEntries(r, col.Handle, ids)
	if err != nil {
		return entriesJSONFailure(err)
	}
	now := clockNow(r)
	out := make(map[string]any, len(found))
	for id, e := range found {
		if e == nil {
			out[id] = nil
		} else {
			out[id] = entryOptionJSON(e, now)
		}
	}

	return web.JSON(map[string]any{"entries": out})
}

// jsonCollection returns the collection a JSON route names, or the JSON
// error to answer with: 404 collection_not_found, or 403 forbidden.
func (c *CMS) jsonCollection(r *web.Request) (*content.Collection, *web.Response) {
	col, err := c.Collection(r, r.PathValue("collection"))
	if err != nil {
		return nil, entriesJSONFailure(err)
	}

	return col, nil
}

// entriesJSONFailure answers an error from the entry service on a JSON
// route as {message, code, permission?}: 403 forbidden, or 404
// collection_not_found. Anything else fails as usual.
func entriesJSONFailure(err error) *web.Response {
	switch {
	case asForbidden(err) != nil:
		return forbiddenJSON(asForbidden(err))
	case errors.Is(err, storage.ErrNotFound):
		return assetJSONError(http.StatusNotFound, codeCollectionNotFound, "That collection doesn't exist. It may have been renamed or removed.", nil)
	}

	return web.Fail(err)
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
	if err := c.DeleteEntry(c.panelChange(r, deleteMessage(r)), e.ID); err != nil {
		if errors.Is(err, storage.ErrWorkingCopyConflict) {
			inertia.Flash(r, "error", "Discard the working copy before deleting this entry.")
			return web.RedirectRoute("skriveri.entries.edit", "collection", col.Handle, "entry", e.ID)
		}
		if cfg, ok := errors.AsType[*content.ConfigError](err); ok && col.Tree {
			inertia.Flash(r, "error", sentence(strings.Join(cfg.Problems, " ")))
			return web.RedirectRoute("skriveri.entries.edit", "collection", col.Handle, "entry", e.ID)
		}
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
	Version string         `json:"version"`
	Slug    string         `json:"slug"`
	Status  string         `json:"status"`
	Date    *string        `json:"date"`
	Data    map[string]any `json:"data"`
	// Message says what changed and why, for the entry's history.
	Message string `json:"message"`
}

// save reads the request's payload into e and saves it through the
// service, setting e.ID. It returns nil on success, and otherwise the
// response to send: validation errors, or a failure.
func (c *CMS) save(r *web.Request, e *content.Entry) *web.Response {
	p, res := readPayload(r)
	if res != nil {
		return res
	}
	keepStoredIntegers(p.Data, e.Data)
	if dateErr := p.apply(e); dateErr != nil {
		// Report the date with everything else that is wrong.
		return c.saveFailure(r, e, c.ValidateEntry(r, e, *dateErr))
	}
	ctx := c.panelChange(r, p.Message)
	if e.ID != "" {
		ctx = WithExpectedVersion(ctx, p.Version)
	}
	saved, err := c.SaveEntry(ctx, e)
	if err != nil {
		return c.saveFailure(r, e, err)
	}
	e.ID = saved.ID

	return nil
}

// apply sets e's slug, status, data, and date from the payload, as saving
// reads them. It returns nil, or the error to report for a date it cannot
// read, in which case e has no date.
func (p *entryPayload) apply(e *content.Entry) *content.FieldError {
	e.Slug = p.Slug
	e.Status = content.Status(p.Status)
	e.Data = p.Data
	e.Date = time.Time{}
	if p.Date == nil || *p.Date == "" {
		return nil
	}
	d, err := parseEntryDate(*p.Date)
	if err != nil {
		return &content.FieldError{
			Field:   content.AttrDate,
			Rule:    dateFormatRule,
			Message: fmt.Sprintf("date %q is not a date: use RFC 3339, such as \"2024-05-01T14:30:00Z\", or YYYY-MM-DD", *p.Date),
		}
	}
	e.Date = d

	return nil
}

// entryExample is the example a 400 shows for an entry's JSON body.
const entryExample = `{"slug": "hello", "status": "draft", "date": null, "data": {}}`

// readPayload decodes the JSON body. Numbers decode as json.Number, so an
// integer field receives the exact integer rather than a float64.
func readPayload(r *web.Request) (*entryPayload, *web.Response) {
	p := &entryPayload{}
	if res := readJSONBody(r, p, entryExample); res != nil {
		return nil, res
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
	case errors.Is(err, ErrVersionConflict):
		return panelConflict(r)
	case errors.As(err, &verr):
		return invalidResponse(r, c.panelErrors(r, e.Collection, e.Data, verr.Errors))
	case errors.As(err, &taken):
		var invalid validation.Errors
		if taken.File != "" {
			invalid.Add(content.AttrSlug, fmt.Sprintf("A file for the slug %q exists but could not be read, so saving would replace it: fix or remove %s, or choose another slug.", taken.Slug, taken.File))
			return invalidResponse(r, invalid)
		}
		invalid.Add(content.AttrSlug, fmt.Sprintf("Another entry in this collection already uses the slug %q: choose another, such as %q.", taken.Slug, taken.Slug+"-2"))
		return invalidResponse(r, invalid)
	case errors.Is(err, storage.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(fmt.Errorf("skriveri: saving entry %q in collection %q: %w", e.Slug, e.Collection, err))
}

// panelErrors words validation errors for the people using the panel, keyed
// as the panel's form keys its fields: slug, status, and date as they are,
// anything else data.<value path>, with label.<key> for a nested value.
// collection and data are the entry's, to read the errors against.
func (c *CMS) panelErrors(ctx context.Context, collection string, data map[string]any, errs []content.FieldError) validation.Errors {
	bp, _ := c.Blueprint(ctx, collection)
	scope := errorScope{types: c.FieldTypes(), bp: bp, data: data}
	var invalid validation.Errors
	for _, fe := range errs {
		key := fe.Field
		if !content.IsReserved(key) {
			key = "data." + key
		}
		scope.addError(&invalid, key, fe)
	}

	return invalid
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

// panelConflict lets Inertia preserve unsaved input while a fresh GET
// provides the current version. Never flash the submitted content.
func panelConflict(r *web.Request) *web.Response {
	const msg = "The saved version changed or is missing. Review the latest values before submitting again."
	if r.ExpectsJSON() || !r.HasSession() {
		return web.JSON(map[string]string{"code": "version_conflict", "message": msg}).WithStatus(http.StatusConflict)
	}
	var invalid validation.Errors
	invalid.Add("version_conflict", msg)
	return invalidResponse(r, invalid)
}
