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

// Error codes in a failed tool call's structured content.
const (
	// CodeInvalidArguments: the arguments do not match the tool's input
	// schema, such as a missing or unknown argument.
	CodeInvalidArguments = "invalid_arguments"
	// CodeValidationFailed: the entry is invalid; errors lists each field,
	// rule, and message.
	CodeValidationFailed = "validation_failed"
	// CodeCollectionNotFound: no collection has the handle; collections
	// lists the handles that exist.
	CodeCollectionNotFound = "collection_not_found"
	// CodeEntryNotFound: no entry has the ID, or the slug in the
	// collection.
	CodeEntryNotFound = "entry_not_found"
	// CodeSlugTaken: another entry in the collection has the slug.
	CodeSlugTaken = "slug_taken"
	// CodeInvalidQuery: the store rejected the list_entries query.
	CodeInvalidQuery = "invalid_query"
	// CodeInvalidConfig: a collection or blueprint definition is invalid.
	CodeInvalidConfig = "invalid_config"
	// The asset tools fail with the asset codes of the content package:
	// asset_not_found, asset_type_not_allowed, asset_too_large,
	// asset_path_invalid, and assets_unavailable.

	// CodeForbidden: the server's role (SKRIVERI_MCP_ROLE) doesn't allow
	// the call; permission names the permission it needs.
	CodeForbidden = content.CodeForbidden

	// CodeFailed: anything else, such as a store that cannot open.
	CodeFailed = "failed"
)

// toolError is a failed tool call: a code, a message, and details an agent
// can act on. It becomes a result with isError set, whose structured
// content is {code, message, ...details} and whose text says the same.
type toolError struct {
	Code    string
	Message string
	Details map[string]any
	// Lines are extra lines for the text rendering, such as one per
	// failing field.
	Lines []string
}

func (e *toolError) Error() string { return e.Message }

func (e *toolError) result() *sdk.CallToolResult {
	structured := map[string]any{"code": e.Code, "message": e.Message}
	for k, v := range e.Details {
		structured[k] = v
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Error (%s): %s", e.Code, e.Message)
	for _, line := range e.Lines {
		b.WriteString("\n- ")
		b.WriteString(line)
	}
	b.WriteString("\n\n")
	b.WriteString(indentJSON(structured))

	return &sdk.CallToolResult{
		IsError:           true,
		Content:           []sdk.Content{&sdk.TextContent{Text: b.String()}},
		StructuredContent: structured,
	}
}

// invalidArgs returns an invalid_arguments error for one argument.
func invalidArgs(argument, format string, args ...any) *toolError {
	msg := fmt.Sprintf(format, args...)

	return &toolError{
		Code:    CodeInvalidArguments,
		Message: msg,
		Details: map[string]any{"argument": argument},
	}
}

// fieldErrors turns a validation error's problems into JSON objects and
// text lines.
func fieldErrors(errs []content.FieldError) ([]map[string]any, []string) {
	list := make([]map[string]any, len(errs))
	lines := make([]string, len(errs))
	for i, fe := range errs {
		list[i] = map[string]any{"field": fe.Field, "rule": fe.Rule, "message": fe.Message}
		if len(fe.Params) > 0 {
			list[i]["params"] = fe.Params
		}
		lines[i] = fmt.Sprintf("%s (rule %s): %s", fe.Field, fe.Rule, fe.Message)
	}

	return list, lines
}

// fail turns an error from the service layer into a tool error that says
// what to fix.
func (t *tools) fail(ctx context.Context, err error) *toolError {
	var te *toolError
	var verr *content.ValidationError
	var notFound *storage.NotFoundError
	var taken *storage.SlugTakenError
	var qerr *content.QueryError
	var cerr *content.ConfigError
	var ferr *content.ForbiddenError
	if errors.As(err, &ferr) {
		details := map[string]any{"permission": ferr.Permission, "action": ferr.Action, "collection": orNull(ferr.Collection)}
		if ferr.Taxonomy != "" {
			details["taxonomy"] = ferr.Taxonomy
		}
		if ferr.Site != "" {
			details["site"] = ferr.Site
		}
		return &toolError{
			Code:    CodeForbidden,
			Message: fmt.Sprintf("This server's role doesn't allow that: you need the %q permission. Don't retry; tell the person you are working for, who can give the role (SKRIVERI_MCP_ROLE) that permission in roles.yaml.", ferr.Permission),
			Details: details,
		}
	}
	if ae := assetFailure(err); ae != nil {
		return ae
	}
	if se := siteFailure(err); se != nil {
		return se
	}
	if te := t.taxonomyFailure(ctx, err); te != nil {
		return te
	}
	if te := termValidation(err); te != nil {
		return te
	}
	if ge := t.globalFailure(ctx, err); ge != nil {
		return ge
	}
	switch {
	case errors.As(err, &te):
		return te
	case errors.As(err, &verr):
		list, lines := fieldErrors(verr.Errors)
		// The details always have the same keys; one that is not known,
		// such as the entry of a create without a slug, is null.
		details := map[string]any{
			"errors":     list,
			"collection": orNull(verr.Collection),
			"entry":      orNull(verr.Entry),
			"blueprint":  orNull(verr.Blueprint),
		}
		subject := "The entry"
		if verr.Collection != "" {
			subject = fmt.Sprintf("The entry in collection %q", verr.Collection)
		}
		n := len(verr.Errors)
		plural := "s"
		if n == 1 {
			plural = ""
		}

		return &toolError{
			Code:    CodeValidationFailed,
			Message: fmt.Sprintf("%s is invalid: %d problem%s. Fix each field listed in errors and call the tool again; get_collection shows the blueprint and the JSON Schema of the data.", subject, n, plural),
			Details: details,
			Lines:   lines,
		}
	case errors.As(err, &taken):
		return &toolError{
			Code:    CodeSlugTaken,
			Message: fmt.Sprintf("The slug %q is already used in collection %q by entry %s. Choose another slug, or update that entry instead.", taken.Slug, taken.Collection, taken.ID),
			Details: map[string]any{"collection": taken.Collection, "slug": taken.Slug, "id": taken.ID},
		}
	case errors.As(err, &notFound) && notFound.Kind == "collection":
		return t.unknownCollection(ctx, notFound.Key)
	case errors.As(err, &notFound) && notFound.Kind == "entry":
		return &toolError{
			Code:    CodeEntryNotFound,
			Message: fmt.Sprintf("There is no entry %q. Find entries with list_entries.", notFound.Key),
			Details: map[string]any{"key": notFound.Key},
		}
	case errors.As(err, &notFound):
		return &toolError{
			Code:    CodeFailed,
			Message: err.Error() + ". Call content_problems for details.",
			Details: map[string]any{"kind": notFound.Kind, "key": notFound.Key},
		}
	case errors.As(err, &qerr):
		return &toolError{
			Code:    CodeInvalidQuery,
			Message: qerr.Error(),
			Details: map[string]any{"collection": qerr.Collection},
		}
	case errors.As(err, &cerr):
		return &toolError{
			Code:    CodeInvalidConfig,
			Message: cerr.Error() + ". A person must fix the definition file; call content_problems for details.",
			Details: map[string]any{"kind": cerr.Kind, "handle": cerr.Handle, "problems": cerr.Problems},
		}
	}

	return &toolError{Code: CodeFailed, Message: err.Error()}
}

// orNull returns s, or nil when it is empty, so that it is null in JSON.
func orNull(s string) any {
	if s == "" {
		return nil
	}

	return s
}

// unknownCollection returns a collection_not_found error that lists the
// collections that exist.
func (t *tools) unknownCollection(ctx context.Context, handle string) *toolError {
	handles := []string{}
	if cols, err := t.svc.Collections(ctx); err == nil {
		for _, col := range cols {
			handles = append(handles, col.Handle)
		}
	}
	msg := fmt.Sprintf("There is no collection %q.", handle)
	if len(handles) == 0 {
		msg += " There are no collections yet; a person creates them with the skriveri:make:collection command."
	} else {
		msg += fmt.Sprintf(" Use one of: %s.", strings.Join(handles, ", "))
	}

	return &toolError{
		Code:    CodeCollectionNotFound,
		Message: msg,
		Details: map[string]any{"collection": handle, "collections": handles},
	}
}

// indentJSON encodes v as indented JSON, without escaping HTML.
func indentJSON(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("%v", v)
	}

	return strings.TrimRight(b.String(), "\n")
}
