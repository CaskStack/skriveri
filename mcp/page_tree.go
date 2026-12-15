package mcp

import (
	"context"
	"encoding/json"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
)

// Page tree tool names.
const (
	ToolGetPageTree  = "get_page_tree"
	ToolSavePageTree = "save_page_tree"
	ToolMovePage     = "move_page"
)

// PageTreeService lets an agent read and edit a collection's ordered page
// hierarchy on the site selected by the calling context.
type PageTreeService interface {
	PageTree(context.Context, string) (*content.PageTree, error)
	SavePageTree(context.Context, *content.PageTree) error
	MovePage(context.Context, string, string, string, int) error
}

func (t *tools) registerPageTree(add func(*sdk.Tool, handler), readOnly bool) {
	svc, ok := t.svc.(PageTreeService)
	if !ok {
		return
	}
	collection := func() map[string]any {
		return prop("string", "A collection handle with tree enabled. See list_collections.")
	}
	no, yes := false, true
	add(&sdk.Tool{
		Name:        ToolGetPageTree,
		Title:       "Get a page tree",
		Description: "Read the collection's ordered tree of entry IDs on this site. Each item has an entry and optional children.",
		InputSchema: objectSchema(map[string]any{"collection": collection()}, "collection"),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Collection string `json:"collection"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("collection", args.Collection, `"pages"`); err != nil {
			return nil, err
		}
		tree, err := svc.PageTree(ctx, args.Collection)
		if err != nil {
			return nil, err
		}
		return success("Page tree for "+args.Collection+".", map[string]any{"tree": tree}), nil
	})
	if readOnly {
		return
	}
	items := func() map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/page"}}
	}
	input := objectSchema(map[string]any{"collection": collection(), "items": items()}, "collection", "items")
	input["$defs"] = map[string]any{"page": objectSchema(map[string]any{
		"entry":    prop("string", "An entry ID on this site in the selected collection."),
		"children": items(),
	}, "entry")}
	add(&sdk.Tool{
		Name:        ToolSavePageTree,
		Title:       "Save a page tree",
		Description: "Replace the complete page hierarchy. Read get_page_tree first and send every entry ID once. Changing parents can change URLs for entire subtrees.",
		InputSchema: input,
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Collection string                 `json:"collection"`
			Items      []content.PageTreeItem `json:"items"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("collection", args.Collection, `"pages"`); err != nil {
			return nil, err
		}
		if args.Items == nil {
			return nil, invalidArgs("items", "Provide the complete items array from get_page_tree.")
		}
		tree := &content.PageTree{Collection: args.Collection, Items: args.Items}
		if err := svc.SavePageTree(ctx, tree); err != nil {
			return nil, err
		}
		return success("Saved the page tree for "+args.Collection+".", map[string]any{"tree": tree}), nil
	})
	add(&sdk.Tool{
		Name:        ToolMovePage,
		Title:       "Move a page",
		Description: "Move one page with its descendants. Omit parent to place it at the root. Changing a parent can change the URLs of the moved pages.",
		InputSchema: objectSchema(map[string]any{
			"collection": collection(),
			"entry":      prop("string", "Entry ID of the page to move."),
			"parent":     prop("string", "Entry ID of the new parent, or an empty string for the root."),
			"index":      map[string]any{"type": "integer", "minimum": 0, "description": "Zero-based position among siblings after removing the moving page."},
		}, "collection", "entry", "index"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Collection string `json:"collection"`
			Entry      string `json:"entry"`
			Parent     string `json:"parent"`
			Index      *int   `json:"index"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("collection", args.Collection, `"pages"`); err != nil {
			return nil, err
		}
		if err := requireArg("entry", args.Entry, "an entry ID from get_page_tree"); err != nil {
			return nil, err
		}
		if args.Index == nil || *args.Index < 0 {
			return nil, invalidArgs("index", "Provide a nonnegative position starting at 0.")
		}
		if err := svc.MovePage(ctx, args.Collection, args.Entry, args.Parent, *args.Index); err != nil {
			return nil, err
		}
		return success("Moved page "+args.Entry+".", map[string]any{"moved": args.Entry}), nil
	})
}
