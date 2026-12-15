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

// The globals tools' names.
const (
	ToolListGlobals  = "list_globals"
	ToolGetGlobal    = "get_global"
	ToolUpdateGlobal = "update_global"
)

// CodeGlobalNotFound: no global set has the handle; globals lists the
// handles that exist.
const CodeGlobalNotFound = "global_not_found"

// GlobalService is the part of the service layer the globals tools use.
// When the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, the server has the tools list_globals,
// get_global, and update_global. A global set is a set of site-wide values,
// such as the site's name or its footer, validated with a blueprint as an
// entry's data is.
type GlobalService interface {
	// GlobalsJSON lists the global sets: [{handle, title, blueprint,
	// updated_at}], sorted by handle.
	GlobalsJSON(ctx context.Context) ([]map[string]any, error)
	// GlobalJSON returns a global set with its values: {handle, title,
	// blueprint, updated_at, data}, or an error matching
	// storage.ErrNotFound.
	GlobalJSON(ctx context.Context, handle string) (map[string]any, error)
	// GlobalBlueprintJSON returns a global set's blueprint, in the shape
	// of [Service.BlueprintJSON].
	GlobalBlueprintJSON(ctx context.Context, handle string) (map[string]any, error)
	// GlobalSchema returns the JSON Schema of a global set's values.
	GlobalSchema(ctx context.Context, handle string) (map[string]any, error)
	// UpdateGlobalJSON changes the values that changes names, keeping the
	// rest, with nil clearing a value, and returns the set as GlobalJSON
	// does. Invalid values are a *content.ValidationError naming the set.
	UpdateGlobalJSON(ctx context.Context, handle string, changes map[string]any) (map[string]any, error)
}

// registerGlobals adds the globals tools when the service has them,
// leaving out update_global when readOnly is set.
func (t *tools) registerGlobals(add func(*sdk.Tool, handler), readOnly bool) {
	if _, ok := t.svc.(GlobalService); !ok {
		return
	}
	no := false
	readOnlyHints := &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no}
	add(&sdk.Tool{
		Name:        ToolListGlobals,
		Title:       "List global sets",
		Description: "List the global sets: site-wide values edited in one place, such as the site's name, its footer, or its social links. Each has a handle, title, blueprint, and updated_at (null before its values are first saved). Call get_global to read a set's values and learn what they may be.",
		InputSchema: objectSchema(nil),
		Annotations: readOnlyHints,
	}, t.listGlobals)
	add(&sdk.Tool{
		Name:        ToolGetGlobal,
		Title:       "Get a global set",
		Description: "Get a global set's values (data, by field handle; empty before they are first saved), its blueprint's fields (a group, grid, or replicator field also has fields, or sets for a replicator), and the JSON Schema its values must satisfy. Date fields in data are YYYY-MM-DD, or RFC 3339 when the field has config time: true.",
		InputSchema: objectSchema(map[string]any{
			"handle": prop("string", "The global set's handle, such as \"site\"; list_globals lists them."),
		}, "handle"),
		Annotations: readOnlyHints,
	}, t.getGlobal)
	if readOnly {
		return
	}
	add(&sdk.Tool{
		Name:        ToolUpdateGlobal,
		Title:       "Update a global set",
		Description: "Change some of a global set's values: only the fields you pass in data change, and a field set to null is cleared. A group, grid, or replicator field is replaced whole: to change one row, send the field's full value. The values are validated with the set's blueprint, as get_global's schema describes; if any is invalid, nothing changes and validation_failed lists every problem, and names a nested field by its path, such as blocks.2.caption. These values are used across the whole site, so change only what you are asked to.",
		InputSchema: objectSchema(map[string]any{
			"if_version": versionProp(),
			"handle":     prop("string", "The global set's handle, such as \"site\"."),
			"data": map[string]any{
				"type":        "object",
				"description": "The values to change, by field handle, such as {\"site_name\": \"My site\"}; null clears a field.",
			},
			"message": messageProp("global set"),
		}, "handle", "data", "if_version"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true, OpenWorldHint: &no},
	}, t.updateGlobal)
}

func (t *tools) listGlobals(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	list, err := t.svc.(GlobalService).GlobalsJSON(ctx)
	if err != nil {
		return nil, err
	}
	summary := plural(len(list), "global set", "global sets") + "."
	if len(list) == 0 {
		summary = "There are no global sets; a person creates them with the skriveri:make:global command."
	}

	return success(summary, map[string]any{"globals": list}), nil
}

func (t *tools) getGlobal(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Handle string `json:"handle"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("handle", args.Handle, `"site"`); err != nil {
		return nil, err
	}
	svc := t.svc.(GlobalService)
	g, err := svc.GlobalJSON(ctx, args.Handle)
	if err != nil {
		return nil, err
	}
	bp, err := svc.GlobalBlueprintJSON(ctx, args.Handle)
	if err != nil {
		return nil, err
	}
	schema, err := svc.GlobalSchema(ctx, args.Handle)
	if err != nil {
		return nil, err
	}
	data, _ := g["data"].(map[string]any)

	return success(fmt.Sprintf("Global set %s (%s): %s set.", args.Handle, g["title"], plural(len(data), "value", "values")),
		map[string]any{"global": g, "blueprint": bp, "schema": schema}), nil
}

func (t *tools) updateGlobal(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		IfVersion string         `json:"if_version"`
		Handle    string         `json:"handle"`
		Data      map[string]any `json:"data"`
		Message   string         `json:"message"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("if_version", args.IfVersion, "the version from get_entry or get_global"); err != nil {
		return nil, err
	}
	ctx = storage.WithExpectedVersion(ctx, args.IfVersion)
	if err := requireArg("handle", args.Handle, `"site"`); err != nil {
		return nil, err
	}
	if len(args.Data) == 0 {
		return nil, invalidArgs("data", "Nothing to change: pass data with at least one field, such as {\"site_name\": \"My site\"}; null clears a field.")
	}
	g, err := t.svc.(GlobalService).UpdateGlobalJSON(t.withMessage(ctx, args.Message), args.Handle, args.Data)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Updated global set %s (%s).", args.Handle, plural(len(args.Data), "field", "fields")), map[string]any{"global": g}), nil
}

// globalFailure turns an error about a global set into a tool error, or
// returns nil when err is not one.
func (t *tools) globalFailure(ctx context.Context, err error) *toolError {
	var verr *content.ValidationError
	var notFound *storage.NotFoundError
	switch {
	case errors.As(err, &verr) && verr.Global != "":
		list, lines := fieldErrors(verr.Errors)
		return &toolError{
			Code: CodeValidationFailed,
			Message: fmt.Sprintf("The values of global set %q are invalid: %s. Fix each field listed in errors and call the tool again; nothing was changed. get_global shows the blueprint and the JSON Schema of the values.",
				verr.Global, plural(len(verr.Errors), "problem", "problems")),
			Details: map[string]any{"errors": list, "global": verr.Global, "blueprint": orNull(verr.Blueprint)},
			Lines:   lines,
		}
	case errors.As(err, &notFound) && notFound.Kind == content.KindGlobalSet:
		handles := []string{}
		if gs, ok := t.svc.(GlobalService); ok {
			if list, err := gs.GlobalsJSON(ctx); err == nil {
				for _, g := range list {
					if h, ok := g["handle"].(string); ok {
						handles = append(handles, h)
					}
				}
			}
		}
		msg := fmt.Sprintf("There is no global set %q.", notFound.Key)
		if len(handles) == 0 {
			msg += " There are no global sets yet; a person creates them with the skriveri:make:global command."
		} else {
			msg += fmt.Sprintf(" Use one of: %s.", strings.Join(handles, ", "))
		}
		return &toolError{Code: CodeGlobalNotFound, Message: msg, Details: map[string]any{"global": notFound.Key, "globals": handles}}
	}

	return nil
}
