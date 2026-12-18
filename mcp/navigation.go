package mcp

import (
	"context"
	"encoding/json"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Navigation tool names.
const (
	ToolListNavigations  = "list_navigations"
	ToolGetNavigation    = "get_navigation"
	ToolSaveNavigation   = "save_navigation"
	ToolDeleteNavigation = "delete_navigation"
)

// CodeNavigationNotFound means the menu does not exist in the selected site.
const CodeNavigationNotFound = "navigation_not_found"

// NavigationService adds ordered navigation menus to a server.
// The service resolves the site and checks access on every call.
type NavigationService interface {
	Navigations(context.Context) ([]*content.Navigation, error)
	Navigation(context.Context, string) (*content.Navigation, error)
	SaveNavigation(context.Context, *content.Navigation) error
	DeleteNavigation(context.Context, string) error
}

func (t *tools) registerNavigation(add func(*sdk.Tool, handler), readOnly bool) {
	svc, ok := t.svc.(NavigationService)
	if !ok {
		return
	}
	no, yes := false, true
	read := &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no}
	handle := func() map[string]any { return prop("string", "The menu handle, such as main.") }
	add(&sdk.Tool{
		Name:        ToolListNavigations,
		Title:       "List navigation menus",
		Description: "List this site's navigation menus with their ordered items.",
		InputSchema: objectSchema(nil),
		Annotations: read,
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		if err := decode(raw, &struct{}{}); err != nil {
			return nil, err
		}
		menus, err := svc.Navigations(ctx)
		if err != nil {
			return nil, err
		}
		return success(plural(len(menus), "navigation menu", "navigation menus")+".", map[string]any{"navigations": menus}), nil
	})
	add(&sdk.Tool{
		Name:        ToolGetNavigation,
		Title:       "Get a navigation menu",
		Description: "Read the full menu before editing it. Keep all items, children and data you want to retain. Returns the menu and its version, which save_navigation takes as if_version.",
		InputSchema: objectSchema(map[string]any{"handle": handle()}, "handle"),
		Annotations: read,
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		h, err := navigationHandle(raw)
		if err != nil {
			return nil, err
		}
		menu, err := svc.Navigation(ctx, h)
		if err != nil {
			return nil, err
		}
		return success(menu.Title, map[string]any{"navigation": menu, "version": storage.NavigationVersion(menu)}), nil
	})
	if readOnly {
		return
	}
	item := objectSchema(map[string]any{
		"label":    prop("string", "Link text, required for a URL."),
		"entry":    prop("string", "An entry ID instead of a URL."),
		"url":      prop("string", "A URL instead of an entry ID."),
		"data":     prop("object", "Optional item fields."),
		"children": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/item"}},
	})
	item["oneOf"] = []map[string]any{
		{"required": []string{"entry"}, "not": map[string]any{"required": []string{"url"}}},
		{"required": []string{"url", "label"}, "not": map[string]any{"required": []string{"entry"}}},
	}
	input := objectSchema(map[string]any{
		"handle":     handle(),
		"title":      prop("string", "The menu title."),
		"items":      map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/item"}},
		"if_version": ifVersionProp("get_navigation (a menu that does not exist yet has none)"),
	}, "handle", "title", "items")
	input["$defs"] = map[string]any{"item": item}
	add(&sdk.Tool{
		Name:        ToolSaveNavigation,
		Title:       "Save a navigation menu",
		Description: "Create or replace the entire menu. Each item links to one entry ID or one URL with a label. Send the full tree in display order, up to 8 levels and 500 items. An empty array clears the menu.",
		InputSchema: input,
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			Handle    string                   `json:"handle"`
			Title     string                   `json:"title"`
			Items     []content.NavigationItem `json:"items"`
			IfVersion *string                  `json:"if_version"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("handle", args.Handle, `"main"`); err != nil {
			return nil, err
		}
		if err := requireArg("title", args.Title, `"Main"`); err != nil {
			return nil, err
		}
		if args.Items == nil {
			return nil, invalidArgs("items", "Pass the full items array, or [] to empty the menu.")
		}
		ctx, err := withIfVersion(ctx, args.IfVersion, "get_navigation")
		if err != nil {
			return nil, err
		}
		menu := &content.Navigation{Handle: args.Handle, Title: args.Title, Items: args.Items}
		if err := svc.SaveNavigation(ctx, menu); err != nil {
			return nil, err
		}
		saved, err := svc.Navigation(storage.WithoutExpectedVersion(ctx), args.Handle)
		if err != nil {
			return nil, err
		}
		return success("Saved navigation "+args.Handle+".", map[string]any{"navigation": menu, "version": storage.NavigationVersion(saved)}), nil
	})
	add(&sdk.Tool{
		Name:        ToolDeleteNavigation,
		Title:       "Delete a navigation menu",
		Description: "Delete an entire menu from this site. Its linked entries remain.",
		InputSchema: objectSchema(map[string]any{"handle": handle()}, "handle"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		h, err := navigationHandle(raw)
		if err != nil {
			return nil, err
		}
		if err := svc.DeleteNavigation(ctx, h); err != nil {
			return nil, err
		}
		return success("Deleted navigation "+h+".", map[string]any{"deleted": h}), nil
	})
}

func navigationHandle(raw json.RawMessage) (string, error) {
	var args struct {
		Handle string `json:"handle"`
	}
	if err := decode(raw, &args); err != nil {
		return "", err
	}
	return args.Handle, requireArg("handle", args.Handle, `"main"`)
}
