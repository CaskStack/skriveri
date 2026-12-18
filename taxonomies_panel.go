package skriveri

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The control panel's taxonomy pages: a taxonomy's terms, a term's page,
// and the terms field's search endpoint.

// Error codes of the taxonomy JSON endpoints.
const (
	codeTaxonomyNotFound = "taxonomy_not_found"
	codeTermNotFound     = "term_not_found"
)

// termsPerPage is how many terms the terms index shows on a page.
const termsPerPage = 50

// termEntriesShown is how many of the entries that use a term its page
// lists.
const termEntriesShown = 10

// The limits of the terms field's search endpoint.
const (
	defaultTermSearchLimit = 10
	maxTermSearchLimit     = 50
)

// taxonomyRoutes adds the taxonomy pages to the panel. Creating a term
// lives under terms/, as the search endpoint does, so no term slug is
// shadowed by a route: a term's own pages have one segment fewer.
func (c *CMS) taxonomyRoutes(panel *routing.Router) {
	panel.Get("/taxonomies/{taxonomy}", c.termsIndex).Name("terms.index")
	panel.Get("/taxonomies/{taxonomy}/terms/create", c.termsCreate).Name("terms.create")
	panel.Post("/taxonomies/{taxonomy}", c.termsStore).Name("terms.store").Limits(panelContentLimits)
	panel.Get("/taxonomies/{taxonomy}/{term}", c.termsEdit).Name("terms.edit")
	panel.Put("/taxonomies/{taxonomy}/{term}", c.termsUpdate).Name("terms.update").Limits(panelContentLimits)
	panel.Delete("/taxonomies/{taxonomy}/{term}", c.termsDestroy).Name("terms.destroy")
	panel.Post("/taxonomies/{taxonomy}/{term}/rename", c.termsRename).Name("terms.rename")
	panel.JSON().Get("/taxonomies/{taxonomy}/terms/search", c.termsSearch).Name("terms.search")
}

// taxonomyNav returns the taxonomies the actor in ctx may view, for the
// shared prop nav, or none when they cannot be read.
func (c *CMS) taxonomyNav(r *web.Request) []map[string]any {
	nav := []map[string]any{}
	all, err := c.Taxonomies(r)
	if err != nil {
		return nav
	}
	for _, t := range all {
		nav = append(nav, map[string]any{"handle": t.Handle, "title": t.TaxonomyTitle()})
	}

	return nav
}

// taxonomyCan returns, for the shared prop can, what ctx may do with each
// taxonomy: {view, edit, delete} keyed by the handle of each taxonomy it
// may view.
func (c *CMS) taxonomyCan(ctx context.Context) map[string]any {
	out := map[string]any{}
	s, err := c.Store()
	if err != nil {
		return out
	}
	all, err := s.Taxonomies().All(ctx)
	if err != nil {
		return out
	}
	for _, t := range all {
		if !c.Can(ctx, TermAbility(content.TermView, t.Handle)) {
			continue
		}
		out[t.Handle] = map[string]bool{
			string(content.TermView):   true,
			string(content.TermEdit):   c.Can(ctx, TermAbility(content.TermEdit, t.Handle)),
			string(content.TermDelete): c.Can(ctx, TermAbility(content.TermDelete, t.Handle)),
		}
	}

	return out
}

// taxonomyJSON returns a Taxonomy as the panel reads it.
func taxonomyJSON(t *content.Taxonomy) map[string]any {
	return map[string]any{
		"handle":    t.Handle,
		"title":     t.TaxonomyTitle(),
		"route":     nullIfEmpty(t.Route),
		"blueprint": nullIfEmpty(t.Blueprint),
	}
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}

	return s
}

// termURL returns a term's page on the site, or nil when the taxonomy has
// no route with {slug}.
func termURL(t *content.Taxonomy, slug string) any {
	if !strings.Contains(t.Route, "{slug}") {
		return nil
	}

	return strings.ReplaceAll(t.Route, "{slug}", slug)
}

// termSummaryJSON returns a TermSummary as the panel reads it.
func termSummaryJSON(sum TermSummary) map[string]any {
	out := map[string]any{
		"slug":       sum.Slug,
		"title":      sum.Title,
		"count":      sum.Count,
		"stored":     sum.Stored,
		"updated_at": nil,
	}
	if !sum.UpdatedAt.IsZero() {
		out["updated_at"] = sum.UpdatedAt.UTC().Format(time.RFC3339)
	}

	return out
}

// termsIndexQuery is the terms index's query string.
type termsIndexQuery struct {
	Search    string `json:"search"`
	Sort      string `json:"sort"`
	Direction string `json:"direction"`
	Page      int    `json:"page"`
}

// termsIndex answers GET /taxonomies/{taxonomy} with the taxonomy's terms,
// searched, sorted by title, slug, or count, and paged.
func (c *CMS) termsIndex(r *web.Request) *web.Response {
	tax, res := c.routeTaxonomy(r)
	if res != nil {
		return res
	}
	filters := termsIndexQuery{Page: 1}
	if err := r.QueryInto(&filters); err != nil {
		return web.Fail(err)
	}
	filters.Search = strings.TrimSpace(filters.Search)
	switch filters.Sort {
	case TermSortTitle, TermSortSlug, TermSortCount:
	default:
		filters.Sort = TermSortTitle
	}
	if filters.Direction != "desc" {
		filters.Direction = "asc"
	}
	filters.Page = max(filters.Page, 1)
	list, total, err := c.Terms(r, tax.Handle, TermsOptions{
		Search: filters.Search,
		Sort:   filters.Sort,
		Desc:   filters.Direction == "desc",
		Limit:  termsPerPage,
		Offset: (filters.Page - 1) * termsPerPage,
	})
	if err != nil {
		return c.unavailable(r, err)
	}
	terms := make([]map[string]any, len(list))
	for i, sum := range list {
		terms[i] = termSummaryJSON(sum)
	}

	return inertia.Render("Taxonomies/Index", inertia.Props{
		"taxonomy":   taxonomyJSON(tax),
		"terms":      terms,
		"filters":    map[string]any{"search": filters.Search, "sort": filters.Sort, "direction": filters.Direction},
		"pagination": map[string]any{"page": filters.Page, "per_page": termsPerPage, "total": total},
	})
}

// termsCreate answers GET /taxonomies/{taxonomy}/terms/create.
func (c *CMS) termsCreate(r *web.Request) *web.Response {
	tax, res := c.routeTaxonomy(r)
	if res != nil {
		return res
	}
	if err := c.allowTerms(r, content.TermEdit, tax.Handle); err != nil {
		return c.unavailable(r, err)
	}

	return c.termPage(r, tax, nil)
}

// termsEdit answers GET /taxonomies/{taxonomy}/{term}.
func (c *CMS) termsEdit(r *web.Request) *web.Response {
	tax, t, res := c.routeTerm(r)
	if res != nil {
		return res
	}

	return c.termPage(r, tax, t)
}

// termPage renders Terms/Edit for t, or for a new term when t is nil.
func (c *CMS) termPage(r *web.Request, tax *content.Taxonomy, t *content.Term) *web.Response {
	bp, err := c.TaxonomyBlueprint(r, tax.Handle)
	if err != nil {
		return c.unavailable(r, err)
	}
	owner := &content.Collection{Handle: tax.Handle, Title: tax.TaxonomyTitle()}
	var data map[string]any
	if t != nil {
		data = t.Data
	}
	options, err := c.fieldOptions(r, bp, owner, data)
	if err != nil {
		return c.unavailable(r, err)
	}
	var term any
	version := ""
	entries := []map[string]any{}
	if t != nil {
		if version, err = c.termLiveVersion(r, t); err != nil {
			return c.unavailable(r, err)
		}
		count, err := c.TermUsage(r, tax.Handle, t.Slug)
		if err != nil {
			return c.unavailable(r, err)
		}
		using, _, err := c.TermEntries(r, tax.Handle, t.Slug, content.EntryQuery{Limit: termEntriesShown})
		if err != nil {
			return c.unavailable(r, err)
		}
		now := clockNow(r)
		for _, e := range using {
			item := entryOptionJSON(e, now)
			item["collection"] = e.Collection
			entries = append(entries, item)
		}
		term = map[string]any{
			"slug":       t.Slug,
			"title":      t.Title,
			"display":    t.DisplayTitle(),
			"data":       dataJSON(t.Data, bp),
			"stored":     !t.CreatedAt.IsZero(),
			"count":      count,
			"url":        termURL(tax, t.Slug),
			"created_at": timeOrNull(t.CreatedAt),
			"updated_at": timeOrNull(t.UpdatedAt),
		}
	}

	return inertia.Render("Terms/Edit", inertia.Props{
		"live_version": version,
		"taxonomy":     taxonomyJSON(tax),
		"blueprint":    blueprintJSON(c.FieldTypes(), bp, owner),
		"term":         term,
		"entries":      entries,
		"options":      options,
		"kept_sets":    c.keptSetsJSON(bp.Fields, data),
	})
}

// termLiveVersion returns the version of t's stored data that a save
// from its page names: [storage.TermVersion] of nil while it has none.
func (c *CMS) termLiveVersion(r *web.Request, t *content.Term) (string, error) {
	s, err := c.Store()
	if err != nil {
		return "", err
	}
	stored, err := s.Terms().Find(r, t.Taxonomy, t.Slug)
	if errors.Is(err, storage.ErrNotFound) {
		return storage.TermVersion(nil), nil
	}
	if err != nil {
		return "", err
	}

	return storage.TermVersion(stored), nil
}

// fieldOptions returns the edit form's options prop for a blueprint's
// fields holding data: what its relationship fields (entries), terms
// fields (terms), and form fields (forms) show of the values they hold.
// owner is the collection whose entries an entries field without a
// collection links to.
func (c *CMS) fieldOptions(r *web.Request, bp *content.Blueprint, owner *content.Collection, data map[string]any) (map[string]any, error) {
	return c.relationOptions(r, bp.Fields, data, func(f content.Field) []string { return entryTargets(f, owner) })
}

// relationOptions returns options for fields holding data, as {entries,
// terms, forms}, each keyed by the field's definition path (see
// content.DefinitionPath): the handle for a top-level field, and for one
// inside a group, grid, or replicator the path through the handles, such
// as "address.contact" or "blocks.image.photo". Every such field has an
// entry, even when no row holds a value. What a nested field shows is
// what the values of all its rows and sets hold, so one entry serves them
// all. targets gives the collections an entries field links to.
func (c *CMS) relationOptions(r *web.Request, fields []content.Field, data map[string]any, targets func(content.Field) []string) (map[string]any, error) {
	related := map[string]any{}
	terms := map[string]any{}
	types := c.FieldTypes()
	entryValues := fieldValues(types, fields, data, "entries")
	termValues := fieldValues(types, fields, data, content.TermsFieldType)
	for _, n := range fieldsOfType(fields, "entries") {
		var ids []string
		for _, v := range entryValues[n.Path] {
			for _, id := range entryIDs(v) {
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		opts, err := c.entriesFieldOptions(r, targets(n.Field), ids)
		if err != nil {
			return nil, err
		}
		related[n.Path] = opts
	}
	for _, n := range fieldsOfType(fields, content.TermsFieldType) {
		var slugs []string
		for _, v := range termValues[n.Path] {
			for _, slug := range stringList(v) {
				if !slices.Contains(slugs, slug) {
					slugs = append(slugs, slug)
				}
			}
		}
		opts, err := c.termsFieldOptions(r, n.Field, slugs)
		if err != nil {
			return nil, err
		}
		terms[n.Path] = opts
	}
	forms, err := c.formFieldsOptions(r, fields, data)
	if err != nil {
		return nil, err
	}

	return map[string]any{"entries": related, "terms": terms, "forms": forms}, nil
}

// fieldsOfType returns the definitions of the fields of one type at every
// depth, in definition order.
func fieldsOfType(fields []content.Field, typeName string) []content.FieldNode {
	var out []content.FieldNode
	_ = content.WalkFields(fields, func(n content.FieldNode) error {
		if n.Field.Type == typeName {
			out = append(out, n)
		}
		return nil
	})

	return out
}

// fieldValues returns the values data holds for the fields of one type at
// every depth, grouped by the fields' definition paths: for a nested
// field, one value for each row or set that has one.
func fieldValues(types *content.FieldTypes, fields []content.Field, data map[string]any, typeName string) map[string][]any {
	out := map[string][]any{}
	for _, n := range content.FindValues(types, fields, data, func(f content.Field) bool { return f.Type == typeName }) {
		out[n.DefinitionPath] = append(out[n.DefinitionPath], n.Value)
	}

	return out
}

// termsFieldOptions returns what a terms field shows of the terms it
// holds: {taxonomy: {handle, title, access}, selected: {slug: {slug,
// title, stored}}}. access is "ok", "forbidden" when the user may not view
// the taxonomy's terms (the field then shows each slug made readable and
// offers no suggestions), or "missing".
func (c *CMS) termsFieldOptions(r *web.Request, f content.Field, slugs []string) (map[string]any, error) {
	handle := content.TermsTaxonomy(f)
	target := map[string]any{"handle": handle, "title": titleize(handle), "access": accessOK}
	selected := map[string]any{}
	for _, slug := range slugs {
		selected[slug] = map[string]any{"slug": slug, "title": content.TermTitle(slug), "stored": false}
	}
	tax, err := c.Taxonomy(r, handle)
	switch {
	case asForbidden(err) != nil:
		target["access"] = accessForbidden
	case errors.Is(err, storage.ErrNotFound):
		target["access"] = accessMissing
	case err != nil:
		return nil, err
	default:
		target["title"] = tax.TaxonomyTitle()
		if len(slugs) > 0 {
			s, err := c.Store()
			if err != nil {
				return nil, err
			}
			stored, err := s.Terms().All(r, handle)
			if err != nil {
				return nil, err
			}
			for _, t := range stored {
				if _, ok := selected[t.Slug]; ok {
					selected[t.Slug] = map[string]any{"slug": t.Slug, "title": t.DisplayTitle(), "stored": true}
				}
			}
		}
	}

	return map[string]any{"taxonomy": target, "selected": selected}, nil
}

// termPayload is the JSON body of a term's POST and PUT. The slug is read
// only when creating; renaming has its own route.
type termPayload struct {
	// Version is the live_version the term's page was read at; an update
	// needs it, a create ignores it.
	Version string         `json:"version"`
	Slug    string         `json:"slug"`
	Title   string         `json:"title"`
	Data    map[string]any `json:"data"`
}

// termsStore answers POST /taxonomies/{taxonomy}: it creates a term. A
// slug with stored data already is refused; a slug that only entries use
// gets the data.
func (c *CMS) termsStore(r *web.Request) *web.Response {
	tax, res := c.routeTaxonomy(r)
	if res != nil {
		return res
	}
	var p termPayload
	if res := readJSONBody(r, &p, `{"slug": "laravel-go", "title": "Laravel Go", "data": {}}`); res != nil {
		return res
	}
	s, err := c.Store()
	if err != nil {
		return web.Fail(err)
	}
	if err := c.allowTerms(r, content.TermEdit, tax.Handle); err != nil {
		return c.termFailure(r, tax, nil, err)
	}
	if content.ValidSlug(p.Slug) {
		if _, err := s.Terms().Find(r, tax.Handle, p.Slug); err == nil {
			var invalid validation.Errors
			invalid.Add(content.TermAttrSlug, fmt.Sprintf("%s already has a term with the slug %q: choose another, or edit that term.", tax.TaxonomyTitle(), p.Slug))
			return invalidResponse(r, invalid)
		}
	}
	saved, err := c.SaveTerm(r, &content.Term{Taxonomy: tax.Handle, Slug: p.Slug, Title: p.Title, Data: p.Data})
	if err != nil {
		return c.termFailure(r, tax, p.Data, err)
	}
	inertia.Flash(r, "success", "Term created.")

	return web.RedirectRoute("skriveri.terms.edit", "taxonomy", tax.Handle, "term", saved.Slug)
}

// termsUpdate answers PUT /taxonomies/{taxonomy}/{term}: it saves the
// term's title and data.
func (c *CMS) termsUpdate(r *web.Request) *web.Response {
	tax, t, res := c.routeTerm(r)
	if res != nil {
		return res
	}
	var p termPayload
	if res := readJSONBody(r, &p, `{"title": "Laravel Go", "data": {}}`); res != nil {
		return res
	}
	keepStoredIntegers(p.Data, t.Data)
	if _, err := c.SaveTerm(WithExpectedVersion(r, p.Version), &content.Term{Taxonomy: tax.Handle, Slug: t.Slug, Title: p.Title, Data: p.Data}); err != nil {
		return c.termFailure(r, tax, p.Data, err)
	}
	inertia.Flash(r, "success", "Term saved.")

	return web.RedirectRoute("skriveri.terms.edit", "taxonomy", tax.Handle, "term", t.Slug)
}

// renamePayload is the JSON body of a term's rename.
type renamePayload struct {
	Slug  string `json:"slug"`
	Merge bool   `json:"merge"`
}

// termsRename answers POST /taxonomies/{taxonomy}/{term}/rename with
// {slug, merge}: it gives the term a new slug in every entry that uses it,
// merging it into an existing term only when merge is set.
func (c *CMS) termsRename(r *web.Request) *web.Response {
	tax, t, res := c.routeTerm(r)
	if res != nil {
		return res
	}
	var p renamePayload
	if res := readJSONBody(r, &p, `{"slug": "golang", "merge": false}`); res != nil {
		return res
	}
	p.Slug = strings.TrimSpace(p.Slug)
	verb := "renamed"
	if p.Merge && p.Slug != t.Slug && content.ValidSlug(p.Slug) {
		if _, err := c.Term(r, tax.Handle, p.Slug); err == nil {
			verb = "merged"
		}
	}
	n, err := c.RenameTerm(c.panelChange(r, ""), tax.Handle, t.Slug, p.Slug, p.Merge)
	if err != nil {
		var verr *content.ValidationError
		switch {
		case errors.As(err, &verr):
			var invalid validation.Errors
			msg := "Use lowercase letters, digits, and single hyphens, such as laravel-go."
			if suggested := content.Slugify(p.Slug); suggested != "" && suggested != p.Slug {
				msg = fmt.Sprintf("Use lowercase letters, digits, and single hyphens, such as %q.", suggested)
			}
			invalid.Add(content.TermAttrSlug, msg)
			return invalidResponse(r, invalid)
		case errors.Is(err, ErrExists):
			var invalid validation.Errors
			invalid.Add(content.TermAttrSlug, fmt.Sprintf("%s already has a term with the slug %q. Choose Merge to combine the two terms, or choose another slug.", tax.TaxonomyTitle(), p.Slug))
			invalid.Add("merge", "required")
			return invalidResponse(r, invalid)
		}
		return c.termFailure(r, tax, nil, err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Term %s; %s changed.", verb, count(int64(n), "entry", "entries")))

	return web.RedirectRoute("skriveri.terms.edit", "taxonomy", tax.Handle, "term", p.Slug)
}

// termsDestroy answers DELETE /taxonomies/{taxonomy}/{term}: it removes
// the term from every entry that uses it and deletes its data.
func (c *CMS) termsDestroy(r *web.Request) *web.Response {
	tax, t, res := c.routeTerm(r)
	if res != nil {
		return res
	}
	n, err := c.DeleteTerm(c.panelChange(r, ""), tax.Handle, t.Slug, true)
	if err != nil {
		return c.termFailure(r, tax, nil, err)
	}
	inertia.Flash(r, "success", fmt.Sprintf("Term %q deleted and removed from %s.", t.DisplayTitle(), count(int64(n), "entry", "entries")))

	return web.RedirectRoute("skriveri.terms.index", "taxonomy", tax.Handle)
}

// termsSearch answers GET /taxonomies/{taxonomy}/terms/search?q=&limit=
// with the terms a terms field may suggest: those whose title or slug
// contains q, ignoring case, the most used first, as {terms: [{slug,
// title, count}], has_more}.
func (c *CMS) termsSearch(r *web.Request) *web.Response {
	handle := r.PathValue("taxonomy")
	query := r.URL.Query()
	limit := defaultTermSearchLimit
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxTermSearchLimit {
			msg := fmt.Sprintf("limit must be a whole number from 1 to %d; got %q.", maxTermSearchLimit, raw)
			return assetJSONError(http.StatusUnprocessableEntity, codeInvalidArgumentsJSON, msg, map[string][]string{"limit": {msg}})
		}
		limit = n
	}
	list, _, err := c.Terms(r, handle, TermsOptions{Search: query.Get("q"), Sort: TermSortCount, Desc: true, Limit: limit + 1})
	if err != nil {
		if ferr := asForbidden(err); ferr != nil {
			return forbiddenJSON(ferr)
		}
		if errors.Is(err, storage.ErrNotFound) {
			return assetJSONError(http.StatusNotFound, codeTaxonomyNotFound, "That taxonomy doesn't exist. It may have been renamed or removed.", nil)
		}
		return web.Fail(err)
	}
	// Most used first; among equals, by title rather than by slug.
	slices.SortStableFunc(list, func(a, b TermSummary) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
	})
	more := len(list) > limit
	list = list[:min(len(list), limit)]
	out := make([]map[string]any, len(list))
	for i, sum := range list {
		out[i] = map[string]any{"slug": sum.Slug, "title": sum.Title, "count": sum.Count}
	}

	return web.JSON(map[string]any{"terms": out, "has_more": more})
}

// termFailure maps an error from the term service to a response:
// validation errors keyed slug, title, or data.<value path>, worded for
// people (see errorScope.addError), a 403, a 404, or a failure.
func (c *CMS) termFailure(r *web.Request, tax *content.Taxonomy, data map[string]any, err error) *web.Response {
	var verr *content.ValidationError
	switch {
	case asForbidden(err) != nil:
		return forbidden(r, asForbidden(err))
	case errors.Is(err, ErrVersionConflict):
		return panelConflict(r)
	case errors.As(err, &verr):
		bp, _ := c.TaxonomyBlueprint(r, tax.Handle)
		scope := errorScope{types: c.FieldTypes(), bp: bp, data: data}
		var invalid validation.Errors
		for _, fe := range verr.Errors {
			key := fe.Field
			if !content.IsTermReserved(key) {
				key = "data." + key
			}
			scope.addError(&invalid, key, fe)
		}
		return invalidResponse(r, invalid)
	case errors.Is(err, storage.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(fmt.Errorf("skriveri: changing a term of taxonomy %q: %w", tax.Handle, err))
}

// routeTaxonomy returns the taxonomy the route names, or a 404 or 403.
func (c *CMS) routeTaxonomy(r *web.Request) (*content.Taxonomy, *web.Response) {
	tax, err := c.Taxonomy(r, r.PathValue("taxonomy"))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return nil, c.unavailable(r, err)
	}

	return tax, nil
}

// routeTerm returns the taxonomy and term the route names, or a 404: a
// term exists while it has stored data or an entry uses it.
func (c *CMS) routeTerm(r *web.Request) (*content.Taxonomy, *content.Term, *web.Response) {
	tax, res := c.routeTaxonomy(r)
	if res != nil {
		return nil, nil, res
	}
	t, err := c.Term(r, tax.Handle, r.PathValue("term"))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil, web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return nil, nil, c.unavailable(r, err)
	}

	return tax, t, nil
}

// readJSONBody decodes a JSON object body into v, with numbers as
// json.Number, or returns a 400 that shows example.
func readJSONBody(r *web.Request, v any, example string) *web.Response {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return web.Abortf(http.StatusBadRequest, "The request body must be a JSON object such as %s: %v", example, err)
	}

	return nil
}
