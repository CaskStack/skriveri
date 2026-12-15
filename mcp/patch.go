package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/storage"
)

// The patch tools' names.
const (
	ToolPatchEntry  = "patch_entry"
	ToolPatchGlobal = "patch_global"
)

// PatchService is the part of the service layer the patch tools use. When
// the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, the server has the tools patch_entry
// and patch_global, which change single values inside an entry's or a
// global set's data, such as one block's caption, without sending the
// whole field.
type PatchService interface {
	// PatchEntryJSON applies the operations (a JSON list of {op, path,
	// value, index, from, to, test}) to the entry's data, in order and in
	// memory, saves the result once as an update would, and returns the
	// entry as get_entry shows it. ifUpdatedAt, when not empty, is the
	// updated_at the caller read. An operation that cannot be applied is
	// an error with the code invalid_patch (or stale_update), naming the
	// operation and the path; an invalid result is a
	// *content.ValidationError. Nothing is saved on any error.
	PatchEntryJSON(ctx context.Context, id, ifUpdatedAt string, operations json.RawMessage) (map[string]any, error)
	// PatchGlobalJSON is PatchEntryJSON for a global set, returned as
	// get_global's global.
	PatchGlobalJSON(ctx context.Context, handle, ifUpdatedAt string, operations json.RawMessage) (map[string]any, error)
}

// operationsSchema is the schema of the operations argument.
func operationsSchema() map[string]any {
	return map[string]any{
		"type":        "array",
		"minItems":    1,
		"maxItems":    500,
		"description": "The operations, applied in order to the data in memory; the result is validated and saved once, and if any operation or the validation fails nothing is saved. A path is a value path: field handles joined by dots, with a list item's position (from 0) after a grid or replicator field, such as \"blocks.2.caption\" or \"cast.0.role\".",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"op", "path"},
			"properties": map[string]any{
				"op":    enumProp("set puts value at path (a leaf, a whole row or block, or a whole field); remove takes away the value at path (a key, or a list item, which shifts the later items up); insert puts value into the list at path, at index or at the end; move moves the item at from to to in the list at path; test only checks that the value at path equals value.", "set", "remove", "insert", "move", "test"),
				"path":  prop("string", "The value to set, remove, or test, or the list to insert into or move within, such as \"blocks.2.caption\" or \"blocks\"."),
				"value": map[string]any{"description": "For set and insert, the new value (not null: remove takes a value away); a block needs its \"type\". For test, what the value at path must equal; null means it must have none."},
				"index": map[string]any{"type": "integer", "minimum": 0, "description": "For insert, the position the item gets, from 0; the end of the list when left out."},
				"from":  map[string]any{"type": "integer", "minimum": 0, "description": "For move, the item's position now."},
				"to":    map[string]any{"type": "integer", "minimum": 0, "description": "For move, the item's position afterwards."},
				"test": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"value"},
					"description":          "A precondition, checked just before this operation: the patch fails unless the value at path (this operation's own path when left out) equals value, such as {\"path\": \"blocks.2.type\", \"value\": \"image\"} to be sure position 2 is still the image block you read.",
					"properties": map[string]any{
						"path":  prop("string", "The value path to check; the operation's own when left out."),
						"value": map[string]any{"description": "What it must equal; null means it must have no value."},
					},
				},
			},
		},
	}
}

// ifUpdatedAtProp is the if_updated_at argument.
func ifUpdatedAtProp(what string) map[string]any {
	return prop("string", "The updated_at you read with get_"+what+" (RFC 3339). The patch is refused with stale_update, and nothing changes, if the "+what+" was saved since. It has the resolution of updated_at, a second: put test preconditions on the values you depend on as well.")
}

// registerPatch adds the patch tools when the service has them, unless
// readOnly is set, as they change content.
func (t *tools) registerPatch(add func(*sdk.Tool, handler), readOnly bool) {
	if _, ok := t.svc.(PatchService); !ok || readOnly {
		return
	}
	no, yes := false, true
	add(&sdk.Tool{
		Name:        ToolPatchEntry,
		Title:       "Patch an entry's values",
		Description: "Change single values inside an entry's data, such as one block's caption in a long page, without reading and sending back the whole field (update_entry replaces a group, grid, or replicator whole). Pass operations: set, remove, insert, move, and test, each on a value path such as \"blocks.2.caption\"; they are applied in order, then the entry is validated as update_entry validates it and saved once (one revision), and if anything fails nothing is saved. Positions shift as items are inserted, removed, and moved, so guard an edit with a test precondition, or pass if_updated_at, when someone else may be editing. Attributes (slug, status, date) are not data: use update_entry. Example: {\"if_version\": \"<version>\", \"id\": \"01HZY3N7Q8V9W0X1Y2Z3A4B5C6\", \"operations\": [{\"op\": \"set\", \"path\": \"blocks.2.caption\", \"value\": \"New caption\", \"test\": {\"path\": \"blocks.2.type\", \"value\": \"image\"}}, {\"op\": \"insert\", \"path\": \"blocks\", \"index\": 3, \"value\": {\"type\": \"text\", \"body\": \"Thanks for reading.\"}}], \"message\": \"Fixed the caption and added a closing line\"}. A failed operation names its position in operations (from 0), its path, and what is valid, such as the list's length or the sets that exist.",
		InputSchema: objectSchema(map[string]any{
			"if_version":    versionProp(),
			"id":            prop("string", "The entry's ID, a 26-character ULID."),
			"operations":    operationsSchema(),
			"if_updated_at": ifUpdatedAtProp("entry"),
			"message":       messageProp("entry"),
		}, "id", "operations", "if_version"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, t.patchEntry)
	add(&sdk.Tool{
		Name:        ToolPatchGlobal,
		Title:       "Patch a global set's values",
		Description: "Change single values inside a global set's values, such as one link's label in a footer's grid, without sending the whole field. It takes the operations patch_entry takes, on the set's own fields: set, remove, insert, move, and test, applied in order, validated with the set's blueprint, and saved once; if anything fails nothing is saved. These values are used across the whole site, so change only what you are asked to. Example: {\"if_version\": \"<version>\", \"handle\": \"site\", \"operations\": [{\"op\": \"set\", \"path\": \"links.1.label\", \"value\": \"Contact us\"}]}.",
		InputSchema: objectSchema(map[string]any{
			"if_version":    versionProp(),
			"handle":        prop("string", "The global set's handle, such as \"site\"."),
			"operations":    operationsSchema(),
			"if_updated_at": ifUpdatedAtProp("global"),
			"message":       messageProp("global set"),
		}, "handle", "operations", "if_version"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, t.patchGlobal)
}

func (t *tools) patchEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		IfVersion   string          `json:"if_version"`
		ID          string          `json:"id"`
		Operations  json.RawMessage `json:"operations"`
		IfUpdatedAt string          `json:"if_updated_at"`
		Message     string          `json:"message"`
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
	if len(args.Operations) == 0 {
		return nil, invalidArgs("operations", "Pass operations, a list such as [{\"op\": \"set\", \"path\": \"blocks.2.caption\", \"value\": \"New caption\"}].")
	}
	out, err := t.svc.(PatchService).PatchEntryJSON(t.withMessage(ctx, args.Message), args.ID, args.IfUpdatedAt, args.Operations)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Patched entry %v (%v/%v, %v).", out["id"], out["collection"], out["slug"], out["status"]), map[string]any{"entry": out}), nil
}

func (t *tools) patchGlobal(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		IfVersion   string          `json:"if_version"`
		Handle      string          `json:"handle"`
		Operations  json.RawMessage `json:"operations"`
		IfUpdatedAt string          `json:"if_updated_at"`
		Message     string          `json:"message"`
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
	if len(args.Operations) == 0 {
		return nil, invalidArgs("operations", "Pass operations, a list such as [{\"op\": \"set\", \"path\": \"links.1.label\", \"value\": \"Contact us\"}].")
	}
	out, err := t.svc.(PatchService).PatchGlobalJSON(t.withMessage(ctx, args.Message), args.Handle, args.IfUpdatedAt, args.Operations)
	if err != nil {
		return nil, err
	}

	return success(fmt.Sprintf("Patched global set %s.", args.Handle), map[string]any{"global": out}), nil
}
