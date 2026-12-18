package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The taxonomy tools' names.
const (
	ToolListTaxonomies = "list_taxonomies"
	ToolListTerms      = "list_terms"
	ToolGetTerm        = "get_term"
	ToolSaveTerm       = "save_term"
	ToolRenameTerm     = "rename_term"
	ToolDeleteTerm     = "delete_term"
)

// Error codes of the taxonomy tools.
const (
	// CodeTaxonomyNotFound: no taxonomy has the handle; taxonomies lists
	// the handles that exist.
	CodeTaxonomyNotFound = "taxonomy_not_found"
	// CodeTermNotFound: the taxonomy has no such term: no entry uses it
	// and it has no stored data.
	CodeTermNotFound = "term_not_found"
	// CodeTermExists: rename_term's new slug is another term's; pass
	// merge to combine the two.
	CodeTermExists = "term_exists"
)

// TaxonomyService is the part of the service layer the taxonomy tools
// use. When the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, the server has the tools
// list_taxonomies and list_terms, and unless it is read-only save_term,
// rename_term, and delete_term. Missing taxonomies and terms are errors
// matching storage.ErrNotFound, of kind "taxonomy" or "term".
type TaxonomyService interface {
	// ListTaxonomiesJSON lists the taxonomies: [{handle, title, route,
	// blueprint, terms, schema}], where terms is how many terms each has
	// and schema the JSON Schema of a term's title and data.
	ListTaxonomiesJSON(ctx context.Context) ([]map[string]any, error)
	// ListTermsJSON lists a taxonomy's terms whose title or slug contains
	// search, the most used first: {taxonomy, total, terms: [{slug, title,
	// count, stored, updated_at, version}]}.
	ListTermsJSON(ctx context.Context, taxonomy, search string, limit, offset int) (map[string]any, error)
	// SaveTermJSON creates or changes a term's stored data. A nil title
	// keeps the term's title; data keys replace those fields, and a key
	// set to nil removes one. It returns {slug, title, data, count,
	// created_at, updated_at, version}. The write tools pass an optional
	// version in ctx, as storage.WithExpectedVersion sets it.
	SaveTermJSON(ctx context.Context, taxonomy, slug string, title *string, data map[string]any) (map[string]any, error)
	// RenameTermJSON gives a term a new slug in every entry that uses it,
	// and returns {taxonomy, from, to, merged, entries}. When the new
	// slug is another term's and merge is false, it fails with a
	// *TermExistsError.
	RenameTermJSON(ctx context.Context, taxonomy, from, to string, merge bool) (map[string]any, error)
	// DeleteTermJSON deletes a term's stored data and, with
	// removeFromEntries, removes it from every entry that uses it; it
	// returns {taxonomy, deleted, entries}.
	DeleteTermJSON(ctx context.Context, taxonomy, slug string, removeFromEntries bool) (map[string]any, error)
}

// TermReader is the optional part of the service layer behind get_term.
// It is a separate interface so that TaxonomyService, which others
// implement, gains no method. When the Service given to [NewServer]
// implements it as well as TaxonomyService, as (*skriveri.CMS).MCPService
// does, the server has the tool get_term, in read-only mode too.
type TermReader interface {
	// GetTermJSON returns one term without saving it, in the shape of
	// SaveTermJSON's result: {taxonomy, slug, title, data, count,
	// created_at, updated_at, version}. A term that entries use but that
	// has no stored data has empty data and null timestamps. A term with
	// neither is an error matching storage.ErrNotFound, of kind "term".
	GetTermJSON(ctx context.Context, taxonomy, slug string) (map[string]any, error)
}

// TermExistsError is the error of a rename onto a slug another term has.
type TermExistsError struct {
	Taxonomy, From, To string
}

func (e *TermExistsError) Error() string {
	return fmt.Sprintf("skriveri: term %q already exists in taxonomy %q: rename %q to another slug, or merge it into %q", e.To, e.Taxonomy, e.From, e.To)
}

// registerTaxonomies adds the taxonomy tools when the service has them,
// leaving out those that change terms when readOnly is set.
func (t *tools) registerTaxonomies(add func(*sdk.Tool, handler), readOnly bool) {
	if _, ok := t.svc.(TaxonomyService); !ok {
		return
	}
	no, yes := false, true
	add(&sdk.Tool{
		Name:        ToolListTaxonomies,
		Title:       "List taxonomies",
		Description: "List the taxonomies, such as tags or categories, which group entries by terms. Each has a handle, title, route (the URL pattern of its terms' pages, or null), blueprint (null when terms have only a title), terms (how many it has), and schema, the JSON Schema of a term's title and data for save_term. An entry's terms field (type terms, config.taxonomy naming the taxonomy) holds term slugs; call list_terms to reuse the existing ones.",
		InputSchema: objectSchema(nil),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, t.listTaxonomies)
	add(&sdk.Tool{
		Name:        ToolListTerms,
		Title:       "List a taxonomy's terms",
		Description: "List a taxonomy's terms, the most used first: slug, title, count (entries of every status that use it), stored (whether it has stored data), and updated_at. Before putting terms in an entry's terms field, list them and reuse the slugs that fit rather than inventing near-duplicates; a slug no entry used before creates a new term.",
		InputSchema: objectSchema(map[string]any{
			"taxonomy": prop("string", "The taxonomy's handle, such as \"tags\"; list_taxonomies lists them."),
			"search":   prop("string", "Only terms whose title or slug contains this text, ignoring case."),
			"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit, "default": defaultLimit, "description": "The most terms to return: 1 to 100, 25 unless set."},
			"offset":   map[string]any{"type": "integer", "minimum": 0, "default": 0, "description": "How many terms to skip, for paging."},
		}, "taxonomy"),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, t.listTerms)
	if _, ok := t.svc.(TermReader); ok {
		add(&sdk.Tool{
			Name:        ToolGetTerm,
			Title:       "Get a term",
			Description: "Read one term without changing it: slug, title, data (the fields of its taxonomy's blueprint), count (entries of every status that use it), created_at and updated_at (null when it has no stored data), and version, which if_version of save_term, rename_term, and delete_term takes. A term that entries use but that was never saved comes back with empty data. A slug nothing uses fails with term_not_found.",
			InputSchema: objectSchema(map[string]any{
				"taxonomy": prop("string", "The taxonomy's handle, such as \"tags\"; list_taxonomies lists them."),
				"slug":     prop("string", "The term's slug, as list_terms gives it."),
			}, "taxonomy", "slug"),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
		}, t.getTerm)
	}
	if readOnly {
		return
	}
	add(&sdk.Tool{
		Name:        ToolSaveTerm,
		Title:       "Create or update a term",
		Description: "Give a term a title and field values, creating its stored data when it has none, and return it. Entries need no stored term to use one; save a term to give it a title (\"Laravel Go\" rather than the slug made readable) or the fields of its taxonomy's blueprint (see list_taxonomies' schema). Only what you pass changes: title replaces the title, data keys replace those fields, a data key set to null removes it. A group, grid, or replicator field is replaced whole: to change one row, send the field's full value. A failed validation lists every problem at once, and names a nested field by its path, such as blocks.2.caption.",
		InputSchema: objectSchema(map[string]any{
			"taxonomy": prop("string", "The taxonomy's handle, such as \"tags\"."),
			"slug":     prop("string", "The term's slug: lowercase letters and digits separated by single hyphens, such as \"laravel-go\". Derived from title when omitted: "+SlugRule+"."),
			"title":    prop("string", "The term's title: one line of at most 200 characters. \"\" removes it, so the term shows as its slug made readable."),
			"data": map[string]any{
				"type":        "object",
				"description": "Field values by handle, as the taxonomy's schema describes them, merged over the term's; null removes a field.",
			},
			"if_version": ifVersionProp("list_terms or save_term"),
		}, "taxonomy"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true, OpenWorldHint: &no},
	}, t.saveTerm)
	add(&sdk.Tool{
		Name:        ToolRenameTerm,
		Title:       "Rename a term",
		Description: "Give a term a new slug: it is replaced in every entry that uses it, in every collection, and its stored data moves with it. When the new slug is another term's, the call fails with term_exists unless merge is true; then the two become one term, which keeps the existing term's data. Returns how many entries changed.",
		InputSchema: objectSchema(map[string]any{
			"taxonomy":   prop("string", "The taxonomy's handle, such as \"tags\"."),
			"from":       prop("string", "The term's slug now."),
			"to":         prop("string", "The new slug: lowercase letters and digits separated by single hyphens."),
			"merge":      map[string]any{"type": "boolean", "default": false, "description": "Merge into an existing term with the new slug."},
			"if_version": ifVersionProp("list_terms or save_term, of the term named in from"),
		}, "taxonomy", "from", "to"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, t.renameTerm)
	add(&sdk.Tool{
		Name:        ToolDeleteTerm,
		Title:       "Delete a term",
		Description: "Delete a term: remove it from every entry that uses it and delete its stored data. With remove_from_entries false, only the stored data is deleted and entries keep the slug. Returns how many entries changed.",
		InputSchema: objectSchema(map[string]any{
			"taxonomy":            prop("string", "The taxonomy's handle, such as \"tags\"."),
			"slug":                prop("string", "The term's slug."),
			"remove_from_entries": map[string]any{"type": "boolean", "default": true, "description": "Remove the term from the entries that use it; true unless set."},
			"if_version":          ifVersionProp("list_terms or save_term"),
		}, "taxonomy", "slug"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, t.deleteTerm)
}

func (t *tools) listTaxonomies(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	list, err := t.svc.(TaxonomyService).ListTaxonomiesJSON(ctx)
	if err != nil {
		return nil, err
	}
	summary := plural(len(list), "taxonomy", "taxonomies") + "."
	if len(list) == 0 {
		summary = "There are no taxonomies yet; a person creates them with the skriveri:make:taxonomy command."
	}

	return success(summary, map[string]any{"taxonomies": list}), nil
}

func (t *tools) listTerms(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Taxonomy string      `json:"taxonomy"`
		Search   string      `json:"search"`
		Limit    json.Number `json:"limit"`
		Offset   json.Number `json:"offset"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("taxonomy", args.Taxonomy, `"tags"`); err != nil {
		return nil, err
	}
	limit, err := intArg("limit", args.Limit, defaultLimit, 1, maxLimit)
	if err != nil {
		return nil, err
	}
	offset, err := intArg("offset", args.Offset, 0, 0, -1)
	if err != nil {
		return nil, err
	}
	out, err := t.svc.(TaxonomyService).ListTermsJSON(ctx, args.Taxonomy, args.Search, limit, offset)
	if err != nil {
		return nil, err
	}
	terms, _ := out["terms"].([]map[string]any)

	return success(fmt.Sprintf("%s of %v in taxonomy %q.", plural(len(terms), "term", "terms"), out["total"], args.Taxonomy), out), nil
}

func (t *tools) getTerm(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Taxonomy string `json:"taxonomy"`
		Slug     string `json:"slug"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("taxonomy", args.Taxonomy, `"tags"`); err != nil {
		return nil, err
	}
	if err := requireArg("slug", args.Slug, `"golang"`); err != nil {
		return nil, err
	}
	term, err := t.svc.(TermReader).GetTermJSON(ctx, args.Taxonomy, args.Slug)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Term %q of taxonomy %q.", args.Slug, args.Taxonomy), map[string]any{"term": term}), nil
}

// intArg reads an integer argument from lo to hi (no upper bound when hi
// is negative), or def when it is unset.
func intArg(name string, n json.Number, def, lo, hi int) (int, error) {
	if n == "" {
		return def, nil
	}
	v, err := n.Int64()
	if err != nil || v < int64(lo) || hi >= 0 && v > int64(hi) {
		if hi >= 0 {
			return 0, invalidArgs(name, "The argument %q must be a whole number from %d to %d; got %s.", name, lo, hi, n)
		}
		return 0, invalidArgs(name, "The argument %q must be a whole number of at least %d; got %s.", name, lo, n)
	}

	return int(v), nil
}

func (t *tools) saveTerm(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Taxonomy  string         `json:"taxonomy"`
		Slug      string         `json:"slug"`
		Title     *string        `json:"title"`
		Data      map[string]any `json:"data"`
		IfVersion *string        `json:"if_version"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("taxonomy", args.Taxonomy, `"tags"`); err != nil {
		return nil, err
	}
	ctx, err := withIfVersion(ctx, args.IfVersion, "list_terms")
	if err != nil {
		return nil, err
	}
	slug := args.Slug
	if slug == "" {
		if args.Title == nil || Slugify(*args.Title) == "" {
			return nil, invalidArgs("slug", "Pass slug, such as \"laravel-go\", or a title to derive it from.")
		}
		slug = Slugify(*args.Title)
	}
	term, err := t.svc.(TaxonomyService).SaveTermJSON(ctx, args.Taxonomy, slug, args.Title, args.Data)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Saved term %q of taxonomy %q.", slug, args.Taxonomy), map[string]any{"term": term}), nil
}

func (t *tools) renameTerm(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Taxonomy  string  `json:"taxonomy"`
		From      string  `json:"from"`
		To        string  `json:"to"`
		Merge     bool    `json:"merge"`
		IfVersion *string `json:"if_version"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	for _, a := range [][3]string{{"taxonomy", args.Taxonomy, `"tags"`}, {"from", args.From, `"golang"`}, {"to", args.To, `"go"`}} {
		if err := requireArg(a[0], a[1], a[2]); err != nil {
			return nil, err
		}
	}
	ctx, err := withIfVersion(ctx, args.IfVersion, "list_terms")
	if err != nil {
		return nil, err
	}
	out, err := t.svc.(TaxonomyService).RenameTermJSON(ctx, args.Taxonomy, args.From, args.To, args.Merge)
	if err != nil {
		return nil, err
	}
	verb := "Renamed"
	if merged, _ := out["merged"].(bool); merged {
		verb = "Merged"
	}
	n, _ := out["entries"].(int)

	return success(fmt.Sprintf("%s term %q to %q; %s changed.", verb, args.From, args.To, plural(n, "entry", "entries")), out), nil
}

func (t *tools) deleteTerm(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Taxonomy          string  `json:"taxonomy"`
		Slug              string  `json:"slug"`
		RemoveFromEntries *bool   `json:"remove_from_entries"`
		IfVersion         *string `json:"if_version"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("taxonomy", args.Taxonomy, `"tags"`); err != nil {
		return nil, err
	}
	if err := requireArg("slug", args.Slug, `"golang"`); err != nil {
		return nil, err
	}
	ctx, err := withIfVersion(ctx, args.IfVersion, "list_terms")
	if err != nil {
		return nil, err
	}
	remove := args.RemoveFromEntries == nil || *args.RemoveFromEntries
	out, err := t.svc.(TaxonomyService).DeleteTermJSON(ctx, args.Taxonomy, args.Slug, remove)
	if err != nil {
		return nil, err
	}
	n, _ := out["entries"].(int)

	return success(fmt.Sprintf("Deleted term %q of taxonomy %q; %s changed.", args.Slug, args.Taxonomy, plural(n, "entry", "entries")), out), nil
}

// taxonomyFailure turns a taxonomy error into a tool error, or returns nil
// when err is not one.
func (t *tools) taxonomyFailure(ctx context.Context, err error) *toolError {
	var exists *TermExistsError
	var notFound *storage.NotFoundError
	switch {
	case errors.As(err, &exists):
		return &toolError{
			Code:    CodeTermExists,
			Message: fmt.Sprintf("Taxonomy %q already has a term %q. Call rename_term again with merge true to combine the two (the existing term keeps its data), or choose another slug.", exists.Taxonomy, exists.To),
			Details: map[string]any{"taxonomy": exists.Taxonomy, "from": exists.From, "to": exists.To},
		}
	case errors.As(err, &notFound) && notFound.Kind == "taxonomy":
		handles := []string{}
		if svc, ok := t.svc.(TaxonomyService); ok {
			if list, err := svc.ListTaxonomiesJSON(ctx); err == nil {
				for _, tax := range list {
					if h, ok := tax["handle"].(string); ok {
						handles = append(handles, h)
					}
				}
			}
		}
		msg := fmt.Sprintf("There is no taxonomy %q.", notFound.Key)
		if len(handles) == 0 {
			msg += " There are no taxonomies yet; a person creates them with the skriveri:make:taxonomy command."
		} else {
			msg += fmt.Sprintf(" Use one of: %s.", strings.Join(handles, ", "))
		}
		return &toolError{Code: CodeTaxonomyNotFound, Message: msg, Details: map[string]any{"taxonomy": notFound.Key, "taxonomies": handles}}
	case errors.As(err, &notFound) && notFound.Kind == "term":
		taxonomy, slug, _ := strings.Cut(notFound.Key, "/")
		return &toolError{
			Code:    CodeTermNotFound,
			Message: fmt.Sprintf("Taxonomy %q has no term %q: no entry uses it and it has no stored data. Find terms with list_terms.", taxonomy, slug),
			Details: map[string]any{"taxonomy": taxonomy, "term": slug},
		}
	}

	return nil
}

// termValidation words a term's validation error, or returns nil when err
// is not one.
func termValidation(err error) *toolError {
	var verr *content.ValidationError
	if !errors.As(err, &verr) || verr.Taxonomy == "" {
		return nil
	}
	list, lines := fieldErrors(verr.Errors)

	return &toolError{
		Code:    CodeValidationFailed,
		Message: fmt.Sprintf("The term %q of taxonomy %q is invalid: %s. Fix each field listed in errors and call the tool again; list_taxonomies shows the taxonomy's schema.", verr.Term, verr.Taxonomy, plural(len(verr.Errors), "problem", "problems")),
		Details: map[string]any{"errors": list, "taxonomy": verr.Taxonomy, "term": orNull(verr.Term), "blueprint": orNull(verr.Blueprint)},
		Lines:   lines,
	}
}
