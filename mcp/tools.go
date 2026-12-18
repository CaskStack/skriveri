package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The tools' names.
const (
	ToolListCollections = "list_collections"
	ToolGetCollection   = "get_collection"
	ToolListEntries     = "list_entries"
	ToolGetEntry        = "get_entry"
	ToolCreateEntry     = "create_entry"
	ToolUpdateEntry     = "update_entry"
	ToolDeleteEntry     = "delete_entry"
	ToolContentProblems = "content_problems"
)

// List limits for list_entries.
const (
	defaultLimit = 25
	maxLimit     = 100
)

// ops lists the query operators, for schemas and error messages.
var ops = []string{
	string(content.Eq), string(content.Ne), string(content.In), string(content.Lt),
	string(content.Lte), string(content.Gt), string(content.Gte), string(content.Contains),
}

// tools holds the service the tool handlers call, and the server's
// extensions.
type tools struct {
	svc  Service
	exts []Extension
}

// handler is a tool's logic.
type handler = Handler

// register adds the tools to server, leaving out those that change
// content when readOnly is set.
func (t *tools) register(server *sdk.Server, readOnly bool) {
	add := func(tool *sdk.Tool, h handler) {
		for _, x := range t.exts {
			if x.Wrap != nil {
				h = x.Wrap(tool, h)
			}
		}
		server.AddTool(tool, func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			var args json.RawMessage
			if req != nil && req.Params != nil {
				args = req.Params.Arguments
			}
			res, err := h(ctx, args)
			if err != nil {
				return t.fail(ctx, err).result(), nil
			}

			return res, nil
		})
	}
	no, yes := false, true
	readOnlyHints := &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no}

	add(&sdk.Tool{
		Name:        ToolListCollections,
		Title:       "List collections",
		Description: "List the content collections, such as blog or pages, with their handle, title, whether entries are dated, URL route, blueprint, and entry count. Start here; then call get_collection to learn a collection's fields before reading or writing its entries.",
		InputSchema: objectSchema(nil),
		Annotations: readOnlyHints,
	}, t.listCollections)

	add(&sdk.Tool{
		Name:        ToolGetCollection,
		Title:       "Get a collection and its blueprint",
		Description: "Describe one collection: its attributes, entry count, and default order; its blueprint's fields (handle, type, display name, instructions, whether required, and config such as a select field's options or a text field's max_length; a group, grid, or replicator field also has fields, or sets for a replicator, each with the same keys); and schema, the JSON Schema (draft 2020-12) that an entry's data must satisfy. Call it before create_entry or update_entry.",
		InputSchema: objectSchema(map[string]any{
			"collection": prop("string", "The collection's handle, such as \"blog\"; list_collections lists them."),
		}, "collection"),
		Annotations: readOnlyHints,
	}, t.getCollection)

	add(&sdk.Tool{
		Name:        ToolListEntries,
		Title:       "List and search entries",
		Description: "List a collection's entries as summaries (id, slug, title, status, scheduled, date, updated_at), with the total that match. scheduled is true for a published entry dated in the future, which the site does not show until its date passes. Without order_by they come in the collection's default order (newest first for a dated collection). Filter by status, by conditions in where (all must match), and by search, which ignores case and includes nested text. Use full_text for whole-word matches across fields. Page with limit (default 25, at most 100) and offset. Read an entry's data with get_entry.",
		InputSchema: objectSchema(map[string]any{
			"collection": prop("string", "The collection's handle, such as \"blog\"."),
			"status":     enumProp("Only entries with this status.", "draft", "published"),
			"search":     prop("string", "Only entries whose title, slug or nested text contains this text, ignoring case. Hidden blocks are included."),
			"full_text":  prop("boolean", "Match every whole word in search across the slug, top-level text fields and nested text, including hidden blocks. Defaults to false."),
			"where": map[string]any{
				"type":        "array",
				"description": "Conditions every listed entry must match. field is a built-in attribute (id, slug, status, date, created_at, updated_at) or a data field's handle. Strings compare case-sensitively; dates compare as instants, written as RFC 3339 or YYYY-MM-DD. A missing field matches only ne.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"field", "op", "value"},
					"properties": map[string]any{
						"field": prop("string", "An attribute or a data field's handle, such as \"status\" or \"category\"."),
						"op": map[string]any{
							"type":        "string",
							"enum":        ops,
							"description": "eq: equals value; ne: does not equal value (also matches a missing field); in: equals one item of value, which must be a list; lt, lte, gt, gte: before or after value (strings, numbers, dates); contains: a string field contains value as a substring, or a list field has value as an item.",
						},
						"value": map[string]any{"description": "The value to compare with. Not null; a list for in."},
					},
				},
			},
			"order_by": map[string]any{
				"type":        "array",
				"description": "Sort keys, applied in turn, replacing the collection's default order. Missing values sort last; ties are broken by id.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"field"},
					"properties": map[string]any{
						"field": prop("string", "An attribute or a data field's handle, such as \"date\" or \"title\"."),
						"dir":   enumProp("The direction; asc unless set.", "asc", "desc"),
					},
				},
			},
			"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit, "default": defaultLimit, "description": "The most entries to return: 1 to 100, 25 unless set."},
			"offset": map[string]any{"type": "integer", "minimum": 0, "default": 0, "description": "How many matching entries to skip, for paging."},
		}, "collection"),
		Annotations: readOnlyHints,
	}, t.listEntries)

	add(&sdk.Tool{
		Name:        ToolGetEntry,
		Title:       "Get an entry",
		Description: "Read one entry in full: id, collection, slug, status, scheduled (published but dated in the future, so not yet on the site), date, created_at, updated_at, and data, its field values by handle. Pass id, or collection and slug.",
		InputSchema: objectSchema(map[string]any{
			"id":         prop("string", "The entry's ID, a 26-character ULID such as \"01HZY3N7Q8V9W0X1Y2Z3A4B5C6\"."),
			"collection": prop("string", "The collection's handle, with slug, instead of id."),
			"slug":       prop("string", "The entry's slug, with collection, instead of id."),
		}),
		Annotations: readOnlyHints,
	}, t.getEntry)

	if !readOnly {
		add(&sdk.Tool{
			Name:        ToolCreateEntry,
			Title:       "Create an entry",
			Description: "Create an entry in a collection and return it. The entry is a draft unless status says \"published\"; publish only when you are asked to. In a dated collection, an entry created without a date is dated now. data must satisfy the collection's schema (see get_collection); null, \"\" and [] mean \"no value\". When slug is omitted it is derived from data.title: " + SlugRule + ". If the title gives no usable slug, or the slug is taken, the call fails and you pass slug yourself. A failed validation lists every problem at once, and names a nested field by its path, such as blocks.2.caption.",
			InputSchema: objectSchema(map[string]any{
				"collection": prop("string", "The collection's handle, such as \"blog\"."),
				"slug":       prop("string", "The entry's slug: lowercase letters and digits separated by single hyphens, such as \"my-first-post\", unique in the collection. Derived from data.title when omitted."),
				"status":     enumProp("draft (the default) or published.", "draft", "published"),
				"date":       prop("string", "The entry's publication date: RFC 3339, such as \"2024-05-01T14:30:00Z\", or YYYY-MM-DD for midnight UTC. Omitted, an entry of a dated collection is dated now, and an entry of an undated collection has none. A published entry dated in the future is scheduled: the site shows it once its date passes."),
				"data": map[string]any{
					"type":        "object",
					"description": "The entry's field values by field handle, as get_collection's schema describes them.",
				},
				"message": messageProp("entry"),
			}, "collection", "data"),
			Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no},
		}, t.createEntry)

		add(&sdk.Tool{
			Name:        ToolUpdateEntry,
			Title:       "Update an entry",
			Description: "Change an entry and return it as stored. Only the arguments you pass change: slug, status, and date replace the entry's (date null removes it, and an update never adds a date by itself); data keys you pass replace those fields' values, a data key set to null removes that field, and data keys you leave out keep their values. A group, grid, or replicator field is replaced whole: to change one row, send the field's full value. The whole entry is validated again, and a failed validation lists every problem at once, and names a nested field by its path, such as blocks.2.caption. An entry cannot move to another collection.",
			InputSchema: objectSchema(map[string]any{
				"if_version": versionProp(),
				"id":         prop("string", "The entry's ID, a 26-character ULID."),
				"slug":       prop("string", "A new slug: lowercase letters and digits separated by single hyphens, unique in the collection."),
				"status":     enumProp("A new status.", "draft", "published"),
				"date": map[string]any{
					"type":        []string{"string", "null"},
					"description": "A new publication date, RFC 3339 or YYYY-MM-DD, or null to remove it.",
				},
				"data": map[string]any{
					"type":        "object",
					"description": "Field values to change by handle, merged over the entry's data; null removes a field.",
				},
				"message": messageProp("entry"),
			}, "id", "if_version"),
			Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, IdempotentHint: true, OpenWorldHint: &no},
		}, t.updateEntry)

		add(&sdk.Tool{
			Name:        ToolDeleteEntry,
			Title:       "Delete an entry",
			Description: "Delete an entry. When its collection has revisions on, it can be restored with restore_revision (list_revisions lists a deleted entry's history by its ID); otherwise it is gone, unless the content is in Git. Prefer update_entry with status \"draft\" to unpublish an entry.",
			InputSchema: objectSchema(map[string]any{
				"id":         prop("string", "The entry's ID, a 26-character ULID."),
				"if_version": ifVersionProp("get_entry"),
				"message":    messageProp("entry"),
			}, "id"),
			Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
		}, t.deleteEntry)
	}

	t.registerAssets(add, readOnly)
	t.registerTaxonomies(add, readOnly)
	t.registerGlobals(add, readOnly)
	t.registerStructure(add, readOnly)
	t.registerWorkingCopies(add, readOnly)
	t.registerNavigation(add, readOnly)
	t.registerPageTree(add, readOnly)
	t.registerPatch(add, readOnly)
	t.registerPreview(add, readOnly)
	t.registerRevisions(add, readOnly)
	t.registerForms(add, readOnly)
	for _, x := range t.exts {
		for _, tool := range x.Tools {
			if tool.Writes && readOnly {
				continue
			}
			add(tool.Tool, tool.Handler)
		}
	}

	add(&sdk.Tool{
		Name:        ToolContentProblems,
		Title:       "List content problems",
		Description: "List what is wrong with the content: files Skriveri could not read (such as an entry with invalid front matter), entries with values that break their blueprint, collections whose blueprint is missing, when entries are stored in a database, a database Skriveri cannot use, and an assets disk that can't be used or has no public URLs. Each has a path (relative to the application's directory), a message saying how to fix it, and a kind: \"unreadable\" when the file was skipped, so its entry is not on the site, \"invalid\" when it was read and is still shown on the site, \"missing\" when the content directory was not found, so there is no content at all (the server is probably running from the wrong directory), or \"warning\" when nothing is lost but a developer should look, such as a kept set whose type left the blueprint (the site never shows it). Empty when all is well.",
		InputSchema: objectSchema(nil),
		Annotations: readOnlyHints,
	}, t.contentProblems)
}

func versionProp() map[string]any {
	return prop("string", "Pass the exact version from get_entry or get_global. On version_conflict read again and review intervening changes before retrying.")
}

// ifVersionProp describes the optional if_version of a write tool whose
// version comes from source, such as "get_navigation".
func ifVersionProp(source string) map[string]any {
	return prop("string", "Optional: the version from "+source+". Pass it to change only what you read: when someone changed it since, nothing is saved and the call fails with version_conflict, so read again, reconcile the changes, and retry with the new version.")
}

// withIfVersion limits the write to the version in an optional if_version
// argument. An empty one is a mistake, not a version that never matches.
func withIfVersion(ctx context.Context, version *string, source string) (context.Context, error) {
	if version == nil {
		return ctx, nil
	}
	if *version == "" {
		return nil, invalidArgs("if_version", "The argument \"if_version\" is empty: pass the version from %s, or leave it out.", source)
	}
	return storage.WithExpectedVersion(ctx, *version), nil
}

// objectSchema returns the JSON Schema of an object with the given
// properties, of which required are required, and no others.
func objectSchema(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}

	return s
}

func prop(typ, description string) map[string]any {
	return map[string]any{"type": typ, "description": description}
}

func enumProp(description string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": description}
}

// decode reads a tool's arguments into v, refusing unknown arguments and
// keeping numbers exact (as json.Number). Its errors name the argument and
// what it should be.
func decode(raw json.RawMessage, v any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, err := dec.Token(); err != io.EOF {
			return invalidArgs("", "The arguments must be one JSON object.")
		}
		return nil
	}
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &typeErr):
		field := typeErr.Field
		if field == "" {
			return invalidArgs("", "The arguments must be a JSON object; got %s.", typeErr.Value)
		}
		return invalidArgs(field, "The argument %q must be %s; got %s.", field, jsonType(typeErr.Type.Kind().String()), typeErr.Value)
	case errors.As(err, &syntaxErr):
		return invalidArgs("", "The arguments are not valid JSON: %v.", err)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		name := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return invalidArgs(name, "This tool has no argument %q; its input schema lists the arguments it takes.", name)
	}

	return invalidArgs("", "The arguments are invalid: %v.", err)
}

// jsonType names a Go kind as JSON.
func jsonType(kind string) string {
	switch kind {
	case "string":
		return "a string"
	case "int", "int64", "float64":
		return "a number"
	case "bool":
		return "true or false"
	case "slice":
		return "a list"
	case "map", "struct":
		return "an object"
	}

	return "a " + kind
}

// success returns a result with structured content and a text rendering:
// a summary line, then the same content as JSON.
func success(summary string, structured map[string]any) *sdk.CallToolResult {
	return &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: summary + "\n\n" + indentJSON(structured)}},
		StructuredContent: structured,
	}
}

// pageInfo is the paging of a list result, {total, limit, offset}: the
// same object skriveri:* --json commands print under "pagination".
func pageInfo(total, limit, offset int) map[string]any {
	return map[string]any{"total": total, "limit": limit, "offset": offset}
}

// requireArg fails unless s is set.
func requireArg(name, s, example string) error {
	if strings.TrimSpace(s) == "" {
		return invalidArgs(name, "The argument %q is required, such as %s.", name, example)
	}

	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}

	return fmt.Sprintf("%d %s", n, many)
}

// --- list_collections ---

func (t *tools) collectionsJSON(ctx context.Context) ([]map[string]any, error) {
	cols, err := t.svc.Collections(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, len(cols))
	for i, col := range cols {
		n, err := t.svc.CountEntries(ctx, content.NewQuery(col.Handle))
		if err != nil {
			return nil, err
		}
		item := t.svc.CollectionJSON(col)
		item["count"] = n
		list[i] = item
	}

	return list, nil
}

func (t *tools) listCollections(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	list, err := t.collectionsJSON(ctx)
	if err != nil {
		return nil, err
	}
	summary := plural(len(list), "collection", "collections") + "."
	if len(list) == 0 {
		summary = "There are no collections yet; a person creates them with the skriveri:make:collection command."
		for _, p := range t.svc.Problems(ctx) {
			if p.Kind == "missing" {
				// Most likely the server runs in the wrong directory.
				summary = "There are no collections, because " + strings.TrimPrefix(p.Message, "skriveri: ") + "."
				break
			}
		}
	}

	return success(summary, map[string]any{"collections": list}), nil
}

// --- get_collection ---

func (t *tools) getCollection(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Collection string `json:"collection"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("collection", args.Collection, `"blog"`); err != nil {
		return nil, err
	}
	col, err := t.svc.Collection(ctx, args.Collection)
	if err != nil {
		return nil, err
	}
	bp, err := t.svc.Blueprint(ctx, col.Handle)
	if err != nil {
		return nil, err
	}
	schema, err := t.svc.Schema(ctx, col.Handle)
	if err != nil {
		return nil, err
	}
	q, err := t.svc.DefaultQuery(ctx, col.Handle)
	if err != nil {
		return nil, err
	}
	n, err := t.svc.CountEntries(ctx, content.NewQuery(col.Handle))
	if err != nil {
		return nil, err
	}
	colJSON := t.svc.CollectionJSON(col)
	colJSON["count"] = n
	order := make([]map[string]any, len(q.Orders))
	for i, o := range q.Orders {
		order[i] = map[string]any{"field": o.Field, "dir": string(cmpDir(o.Dir))}
	}
	colJSON["default_order"] = order

	summary := fmt.Sprintf("Collection %q has %s and a blueprint with %s.", col.Handle, plural(n, "entry", "entries"), plural(len(bp.Fields), "field", "fields"))

	return success(summary, map[string]any{
		"collection": colJSON,
		"blueprint":  t.svc.BlueprintJSON(bp, col),
		"schema":     schema,
	}), nil
}

func cmpDir(d content.Dir) content.Dir {
	if d == "" {
		return content.Asc
	}

	return d
}

// --- list_entries ---

type condition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type order struct {
	Field string `json:"field"`
	Dir   string `json:"dir"`
}

func (t *tools) listEntries(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Collection string      `json:"collection"`
		Status     string      `json:"status"`
		Search     string      `json:"search"`
		FullText   bool        `json:"full_text"`
		Where      []condition `json:"where"`
		OrderBy    []order     `json:"order_by"`
		Limit      *int        `json:"limit"`
		Offset     int         `json:"offset"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("collection", args.Collection, `"blog"`); err != nil {
		return nil, err
	}
	q, err := t.svc.DefaultQuery(ctx, args.Collection)
	if err != nil {
		return nil, err
	}
	if args.Status != "" {
		s := content.Status(args.Status)
		if !s.Valid() {
			return nil, invalidArgs("status", "The status %q is invalid: use \"draft\" or \"published\", or leave it out for both.", args.Status)
		}
		q = q.WithStatus(s)
	}
	for i, c := range args.Where {
		where := fmt.Sprintf("where[%d]", i)
		if strings.TrimSpace(c.Field) == "" {
			return nil, invalidArgs(where+".field", "%s needs a field: a built-in attribute (id, slug, status, date, created_at, updated_at) or a data field's handle.", where)
		}
		op := content.Op(c.Op)
		if !op.Valid() {
			e := invalidArgs(where+".op", "%s has the operator %q, which is unknown: use one of %s.", where, c.Op, strings.Join(ops, ", "))
			e.Details["valid_ops"] = ops
			return nil, e
		}
		if c.Value == nil {
			return nil, invalidArgs(where+".value", "%s needs a value, which must not be null; to find entries without %q, use op ne with any value.", where, c.Field)
		}
		q = q.Where(c.Field, op, c.Value)
	}
	if len(args.OrderBy) > 0 {
		q.Orders = nil
		for i, o := range args.OrderBy {
			if strings.TrimSpace(o.Field) == "" {
				return nil, invalidArgs(fmt.Sprintf("order_by[%d].field", i), "order_by[%d] needs a field, such as \"date\".", i)
			}
			dir := content.Dir(o.Dir)
			if dir != "" && dir != content.Asc && dir != content.Desc {
				return nil, invalidArgs(fmt.Sprintf("order_by[%d].dir", i), "order_by[%d] has the direction %q: use \"asc\" or \"desc\".", i, o.Dir)
			}
			q = q.OrderBy(o.Field, dir)
		}
	}
	limit := defaultLimit
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > maxLimit {
		return nil, invalidArgs("limit", "The limit %d is out of range: use 1 to %d, and offset to page through more.", limit, maxLimit)
	}
	if args.Offset < 0 {
		return nil, invalidArgs("offset", "The offset %d must not be negative.", args.Offset)
	}
	q = q.WithLimit(limit).WithOffset(args.Offset)

	entries, total, err := t.svc.SearchEntries(ctx, q.WithFullText(args.FullText), args.Search)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, len(entries))
	for i, e := range entries {
		list[i] = t.svc.EntrySummaryJSON(ctx, e)
	}
	more := args.Offset+len(entries) < total
	summary := fmt.Sprintf("Showing %d of %s in %q", len(entries), plural(total, "matching entry", "matching entries"), args.Collection)
	if args.Offset > 0 {
		summary += fmt.Sprintf(", from offset %d", args.Offset)
	}
	summary += "."
	if more {
		summary += fmt.Sprintf(" Pass offset %d for more.", args.Offset+len(entries))
	}

	return success(summary, map[string]any{
		"collection": args.Collection,
		"entries":    list,
		"total":      total,
		"limit":      limit,
		"offset":     args.Offset,
		"has_more":   more,
		"pagination": pageInfo(total, limit, args.Offset),
	}), nil
}

// --- get_entry ---

func (t *tools) getEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		ID         string `json:"id"`
		Collection string `json:"collection"`
		Slug       string `json:"slug"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	var e *content.Entry
	var err error
	switch {
	case args.ID != "" && (args.Collection != "" || args.Slug != ""):
		return nil, invalidArgs("id", "Pass either id, or collection and slug, not both.")
	case args.ID != "":
		e, err = t.svc.Entry(ctx, args.ID)
	case args.Collection != "" && args.Slug != "":
		if _, err := t.svc.Collection(ctx, args.Collection); err != nil {
			return nil, err
		}
		e, err = t.svc.EntryBySlug(ctx, args.Collection, args.Slug)
	case args.Collection != "":
		return nil, invalidArgs("slug", "Pass slug with collection, such as {\"collection\": %q, \"slug\": \"hello-world\"}.", args.Collection)
	default:
		return nil, invalidArgs("id", "Pass id, or collection and slug; list_entries finds entries.")
	}
	if err != nil {
		return nil, err
	}
	out, err := t.entryJSON(ctx, e)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Entry %s (%s/%s, %s).", e.ID, e.Collection, e.Slug, out["status"]), map[string]any{"entry": out}), nil
}

func (t *tools) entryJSON(ctx context.Context, e *content.Entry) (map[string]any, error) {
	bp, err := t.svc.Blueprint(ctx, e.Collection)
	if err != nil {
		return nil, err
	}

	return t.svc.EntryJSON(ctx, e, bp), nil
}

// --- create_entry ---

func (t *tools) createEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Collection string         `json:"collection"`
		Slug       string         `json:"slug"`
		Status     *string        `json:"status"`
		Date       *string        `json:"date"`
		Data       map[string]any `json:"data"`
		Message    string         `json:"message"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("collection", args.Collection, `"blog"`); err != nil {
		return nil, err
	}
	if _, err := t.svc.Collection(ctx, args.Collection); err != nil {
		return nil, err
	}
	if args.Data == nil {
		args.Data = map[string]any{}
	}
	e := &content.Entry{Collection: args.Collection, Slug: args.Slug, Status: content.StatusDraft, Data: args.Data}
	if args.Status != nil {
		e.Status = content.Status(*args.Status)
	}
	// Problems with the arguments themselves are collected, not returned
	// at once, so one error lists everything that is wrong with the entry.
	var problems []content.FieldError
	if args.Date != nil && *args.Date != "" {
		d, problem := parseDate(*args.Date)
		if problem != nil {
			problems = append(problems, *problem)
		}
		e.Date = d
	}
	title, _ := args.Data["title"].(string)
	derived := e.Slug == ""
	if derived {
		e.Slug = Slugify(title)
	}
	if len(problems) > 0 || e.Slug == "" {
		return nil, t.invalidEntry(ctx, e, problems, derived, title)
	}
	saved, err := t.svc.SaveEntry(t.withMessage(ctx, args.Message), e)
	if err != nil {
		return nil, err
	}
	out, err := t.entryJSON(ctx, saved)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Created %s entry %s (%s/%s).", out["status"], saved.ID, saved.Collection, saved.Slug), map[string]any{"entry": out}), nil
}

// invalidEntry returns the error for an entry the tool will not save: the
// problems found reading the arguments, with every problem the service
// finds in the entry, as one validation_failed error.
//
// derived is set when create_entry was given no slug and tried to derive
// one from title. If that gave none and nothing else is wrong, the error
// is invalid_arguments on slug. Otherwise the validation error leaves the
// missing slug out and says how a slug is given or derived, since fixing
// the title may well give the entry one.
func (t *tools) invalidEntry(ctx context.Context, e *content.Entry, problems []content.FieldError, derived bool, title string) error {
	err := t.svc.ValidateEntry(ctx, e, problems...)
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		if err == nil {
			// The service found nothing wrong, though the tool did.
			err = &content.ValidationError{Collection: e.Collection, Entry: cmp.Or(e.ID, e.Slug), Errors: problems}
		}
		return err
	}
	if !derived || e.Slug != "" {
		return verr
	}
	var rest []content.FieldError
	for _, fe := range verr.Errors {
		if fe.Field != content.AttrSlug {
			rest = append(rest, fe)
		}
	}
	if len(rest) == 0 {
		if strings.TrimSpace(title) == "" {
			return invalidArgs("slug", "Pass slug, such as \"my-first-post\": it is derived from data.title only when data has a title.")
		}
		return invalidArgs("slug", "Cannot derive a slug from the title %q, which has no letters or digits to use: pass slug, such as \"my-first-post\".", title)
	}
	verr.Errors = rest
	te := t.fail(ctx, verr)
	te.Message += " No slug was given, and none could be derived from data.title: pass slug, such as \"my-first-post\", or a title with letters or digits, from which the slug is derived."

	return te
}

// parseDate reads an entry's date: RFC 3339, or YYYY-MM-DD for midnight
// UTC. A date it cannot read is a problem on "date".
func parseDate(s string) (time.Time, *content.FieldError) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}

	return time.Time{}, &content.FieldError{
		Field:   content.AttrDate,
		Rule:    "date",
		Message: fmt.Sprintf("date %q is not a date: use RFC 3339, such as \"2024-05-01T14:30:00Z\", or YYYY-MM-DD for midnight UTC", s),
	}
}

// --- update_entry ---

func (t *tools) updateEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		IfVersion string          `json:"if_version"`
		ID        string          `json:"id"`
		Slug      *string         `json:"slug"`
		Status    *string         `json:"status"`
		Date      json.RawMessage `json:"date"`
		Data      map[string]any  `json:"data"`
		Message   string          `json:"message"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("if_version", args.IfVersion, "the version from get_entry or get_global"); err != nil {
		return nil, err
	}
	ctx = storage.WithExpectedVersion(ctx, args.IfVersion)
	if err := requireArg("id", args.ID, `"01HZY3N7Q8V9W0X1Y2Z3A4B5C6"`); err != nil {
		return nil, err
	}
	if args.Slug == nil && args.Status == nil && args.Date == nil && args.Data == nil {
		return nil, invalidArgs("data", "Nothing to change: pass at least one of slug, status, date, or data.")
	}
	e, err := t.svc.Entry(ctx, args.ID)
	if err != nil {
		return nil, err
	}
	if args.Slug != nil {
		e.Slug = *args.Slug
	}
	if args.Status != nil {
		e.Status = content.Status(*args.Status)
	}
	var problems []content.FieldError
	if args.Date != nil {
		var date *string
		if err := json.Unmarshal(args.Date, &date); err != nil {
			return nil, invalidArgs("date", "The argument \"date\" must be a string, such as \"2024-05-01T14:30:00Z\", or null to remove the date.")
		}
		e.Date = time.Time{}
		if date != nil && *date != "" {
			d, problem := parseDate(*date)
			if problem != nil {
				problems = append(problems, *problem)
			}
			e.Date = d
		}
	}
	if e.Data == nil {
		e.Data = map[string]any{}
	}
	for k, v := range args.Data {
		if v == nil {
			delete(e.Data, k)
			continue
		}
		e.Data[k] = v
	}
	if len(problems) > 0 {
		return nil, t.invalidEntry(ctx, e, problems, false, "")
	}
	saved, err := t.svc.SaveEntry(t.withMessage(ctx, args.Message), e)
	if err != nil {
		return nil, err
	}
	out, err := t.entryJSON(ctx, saved)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Updated entry %s (%s/%s, %s).", saved.ID, saved.Collection, saved.Slug, out["status"]), map[string]any{"entry": out}), nil
}

// --- delete_entry ---

func (t *tools) deleteEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		ID        string  `json:"id"`
		IfVersion *string `json:"if_version"`
		Message   string  `json:"message"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("id", args.ID, `"01HZY3N7Q8V9W0X1Y2Z3A4B5C6"`); err != nil {
		return nil, err
	}
	ctx, err := withIfVersion(ctx, args.IfVersion, "get_entry")
	if err != nil {
		return nil, err
	}
	e, err := t.svc.Entry(ctx, args.ID)
	if err != nil {
		return nil, err
	}
	if err := t.svc.DeleteEntry(t.withMessage(ctx, args.Message), e.ID); err != nil {
		return nil, err
	}
	summary := t.svc.EntrySummaryJSON(ctx, e)

	return success(fmt.Sprintf("Deleted entry %s (%s/%s).", e.ID, e.Collection, e.Slug), map[string]any{
		"deleted": map[string]any{"id": e.ID, "collection": e.Collection, "slug": e.Slug, "title": summary["title"]},
	}), nil
}

// --- content_problems ---

func (t *tools) contentProblems(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	if a, ok := t.svc.(Authorizer); ok {
		if err := a.AllowProblems(ctx); err != nil {
			return nil, err
		}
	}
	problems := t.svc.Problems(ctx)
	if problems == nil {
		problems = []Problem{}
	}
	summary := "No problems found."
	if len(problems) > 0 {
		summary = fmt.Sprintf("Found %s.", plural(len(problems), "problem", "problems"))
	}

	return success(summary, map[string]any{"problems": problems, "count": len(problems)}), nil
}
