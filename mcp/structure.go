package mcp

import (
	"context"
	"encoding/json"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Structure tool names.
const (
	ToolGetStructure  = "get_structure"
	ToolSaveStructure = "save_structure"
)

// StructureService allows configuration tools to work with unexpanded
// definitions. The CMS owns decoding, authorization and version checks.
type StructureService interface {
	StructureJSON(ctx context.Context) (map[string]any, error)
	SaveStructureJSON(ctx context.Context, version string, create bool, definition json.RawMessage) (map[string]any, error)
}

func (t *tools) registerStructure(add func(*sdk.Tool, handler), readOnly bool) {
	svc, ok := t.svc.(StructureService)
	if !ok {
		return
	}
	no, yes := false, true
	add(&sdk.Tool{
		Name:        ToolGetStructure,
		Title:       "Get content structure",
		Description: "Read configuration shared across sites. Returns version, field_types and source definitions for blueprints, reusable fieldsets, collections and global sets. Use get_collection for the expanded fields and entry schema.",
		InputSchema: objectSchema(nil),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		if err := decode(raw, &struct{}{}); err != nil {
			return nil, err
		}
		catalog, err := svc.StructureJSON(ctx)
		if err != nil {
			return nil, err
		}
		return success("Content structure and available field types.", catalog), nil
	})
	if readOnly {
		return
	}
	add(&sdk.Tool{
		Name:        ToolSaveStructure,
		Title:       "Save a content definition",
		Description: "Replace one complete definition from get_structure, or add a new one with create=true. Keep all settings and imports you want to retain. A fieldset affects every blueprint importing it. Returns the refreshed catalog. On structure_conflict read again and reconcile the changes.",
		InputSchema: structureInput(),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Version    string          `json:"version"`
			Create     bool            `json:"create"`
			Definition json.RawMessage `json:"definition"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("version", args.Version, "the version from get_structure"); err != nil {
			return nil, err
		}
		if len(args.Definition) == 0 || args.Definition[0] != '{' {
			return nil, invalidArgs("definition", "Pass one complete JSON object with a kind and handle.")
		}
		catalog, err := svc.SaveStructureJSON(ctx, args.Version, args.Create, args.Definition)
		if err != nil {
			return nil, err
		}
		return success("Saved definition. Use the returned version for the next change.", catalog), nil
	})
}

// The recursive schema describes local fields only. Fieldset references
// stay in imports, even when they expand to compound fields.
func structureInput() map[string]any {
	array := func(items map[string]any) map[string]any {
		return map[string]any{"type": "array", "items": items}
	}
	fields := array(map[string]any{"$ref": "#/$defs/field"})
	set := objectSchema(map[string]any{
		"handle":       prop("string", "Set handle."),
		"display":      prop("string", "Set label."),
		"instructions": prop("string", "Help for editors."),
		"fields":       fields,
	}, "handle", "fields")
	field := objectSchema(map[string]any{
		"handle":       prop("string", "Field handle."),
		"type":         prop("string", "A name from field_types."),
		"display":      prop("string", "Field label."),
		"instructions": prop("string", "Help for editors."),
		"required":     prop("boolean", "Require a value."),
		"config":       prop("object", "Type-specific options."),
		"fields":       fields,
		"sets":         array(set),
	}, "handle", "type")
	definition := objectSchema(map[string]any{
		"kind":      enumProp("Definition kind.", "blueprint", "fieldset", "collection", "global"),
		"handle":    prop("string", "Definition handle."),
		"title":     prop("string", "Title shown to editors."),
		"imports":   array(prop("string", "Fieldset handle. Blueprints import these in order before local fields.")),
		"fields":    fields,
		"blueprint": prop("string", "An existing blueprint for a collection or global set."),
		"sites":     array(prop("string", "Site handle.")),
		"route":     prop("string", "Collection URL pattern."),
		"tree":      prop("boolean", "Use a collection page tree."),
		"dated":     prop("boolean", "Use dated entries."),
		"sort": array(objectSchema(map[string]any{
			"field": prop("string", "Entry attribute or field handle."),
			"dir":   enumProp("Sort direction.", "asc", "desc"),
		}, "field")),
		"revisions":      prop("boolean", "Record revisions."),
		"revisions_keep": map[string]any{"type": "integer", "minimum": 0, "description": "Number of revisions to keep, or zero to keep all."},
	}, "kind", "handle")
	input := objectSchema(map[string]any{
		"version":    prop("string", "Current catalog version from get_structure."),
		"create":     prop("boolean", "Set true only for a new definition. Omit to replace an existing definition."),
		"definition": definition,
	}, "version", "definition")
	input["$defs"] = map[string]any{"field": field}
	return input
}
