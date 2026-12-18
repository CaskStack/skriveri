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

	// CodeForbidden: the server may not make the call; permission names
	// what it needs.
	CodeForbidden = content.CodeForbidden

	// CodeFailed: anything else, such as a store that cannot open.
	CodeFailed = "failed"
)

// Error returns the error's message.
func (e *Error) Error() string { return e.Message }

func (e *Error) result() *sdk.CallToolResult {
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
		if segments := content.SplitPath(fe.Field); len(segments) > 1 {
			list[i]["path"] = segments
		}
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
		if ferr.Form != "" {
			details["form"] = ferr.Form
		}
		if ferr.Site != "" {
			details["site"] = ferr.Site
		}
		return &toolError{
			Code:    CodeForbidden,
			Message: fmt.Sprintf("This server may not do that: you need the %q permission. Don't retry; tell the person you are working for, who can change what this server may do.", ferr.Permission),
			Details: details,
		}
	}
	if ae := assetFailure(err); ae != nil {
		return ae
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
	if fe := t.formFailure(ctx, err); fe != nil {
		return fe
	}
	switch {
	case errors.Is(err, storage.ErrWorkingCopyConflict):
		return &toolError{Code: "working_copy_conflict", Message: "Read get_working_copy and get_entry again and reconcile the changes before retrying."}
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
	case errors.As(err, &taken) && taken.File != "":
		// No entry has the slug: a file the store could not read holds it,
		// and saving would replace that file.
		return &toolError{
			Code:    CodeSlugTaken,
			Message: fmt.Sprintf("The slug %q in collection %q is held by the file %s, which could not be read as an entry, so saving would replace it. Fix or remove that file (content_problems says why it could not be read), or choose another slug.", taken.Slug, taken.Collection, taken.File),
			Details: map[string]any{"collection": taken.Collection, "slug": taken.Slug, "file": taken.File},
		}
	case errors.As(err, &taken):
		return &toolError{
			Code:    CodeSlugTaken,
			Message: fmt.Sprintf("The slug %q is already used in collection %q by entry %s. Choose another slug, or update that entry instead.", taken.Slug, taken.Collection, taken.ID),
			Details: map[string]any{"collection": taken.Collection, "slug": taken.Slug, "id": taken.ID},
		}
	case errors.As(err, &notFound) && notFound.Kind == "collection":
		return t.unknownCollection(ctx, notFound.Key)
	case errors.As(err, &notFound) && notFound.Kind == content.KindNavigation:
		return &toolError{Code: CodeNavigationNotFound, Message: err.Error() + ". Use list_navigations to find a menu.", Details: map[string]any{"handle": notFound.Key}}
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
	case errors.As(err, &cerr) && (cerr.Kind == content.KindNavigation || cerr.Kind == content.KindPageTree) && len(cerr.Problems) > 0:
		return &toolError{
			Code:    CodeInvalidConfig,
			Message: cerr.Error(),
			Details: map[string]any{"kind": cerr.Kind, "handle": cerr.Handle, "problems": cerr.Problems},
		}
	case errors.As(err, &cerr):
		return &toolError{
			Code:    CodeInvalidConfig,
			Message: cerr.Error() + ". A person must fix the definition file; call content_problems for details.",
			Details: map[string]any{"kind": cerr.Kind, "handle": cerr.Handle, "problems": cerr.Problems},
		}
	}
	if ce := codedFailure(err); ce != nil {
		return ce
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
