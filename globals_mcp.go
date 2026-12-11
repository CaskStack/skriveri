package skriveri

import "context"

// The globals part of mcp.GlobalService, which the MCP server's
// list_globals, get_global, and update_global tools call.

// GlobalsJSON lists the global sets the actor in ctx may view.
func (s mcpService) GlobalsJSON(ctx context.Context) ([]map[string]any, error) {
	sets, err := s.Globals(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, len(sets))
	for i, set := range sets {
		g, err := s.Global(ctx, set.Handle)
		if err != nil {
			return nil, err
		}
		list[i] = globalJSON(g)
	}

	return list, nil
}

// GlobalJSON returns a global set with its values.
func (s mcpService) GlobalJSON(ctx context.Context, handle string) (map[string]any, error) {
	g, err := s.Global(ctx, handle)
	if err != nil {
		return nil, err
	}

	return s.globalAPIJSON(ctx, g), nil
}

// GlobalBlueprintJSON returns a global set's blueprint.
func (s mcpService) GlobalBlueprintJSON(ctx context.Context, handle string) (map[string]any, error) {
	g, err := s.Global(ctx, handle)
	if err != nil {
		return nil, err
	}

	return blueprintJSON(s.FieldTypes(), g.Blueprint, nil), nil
}

// UpdateGlobalJSON changes some of a global set's values.
func (s mcpService) UpdateGlobalJSON(ctx context.Context, handle string, changes map[string]any) (map[string]any, error) {
	g, err := s.UpdateGlobal(ctx, handle, changes)
	if err != nil {
		return nil, err
	}

	return s.globalAPIJSON(ctx, g), nil
}
