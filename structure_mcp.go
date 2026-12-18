package skriveri

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/caskstack/skriveri/mcp"
)

var _ mcp.StructureService = mcpService{}

// StructureJSON returns the same source catalog as the panel and console.
func (s mcpService) StructureJSON(ctx context.Context) (map[string]any, error) {
	return structureResult(s.Structure(ctx))
}

// SaveStructureJSON decodes a source definition with the panel's strict decoder.
func (s mcpService) SaveStructureJSON(ctx context.Context, version string, create bool, definition json.RawMessage) (map[string]any, error) {
	change := StructureChange{Version: version, Create: create}
	if err := json.Unmarshal(definition, &change.Definition); err != nil {
		return nil, mcp.InvalidArgs("definition", "Invalid definition: "+err.Error())
	}
	catalog, err := s.SaveStructure(ctx, change)
	var problem *StructureError
	if errors.As(err, &problem) {
		return nil, &mcp.Error{Code: problem.Code, Message: problem.Message, Details: map[string]any{"kind": change.Definition.Kind, "handle": change.Definition.Handle}}
	}

	return structureResult(catalog, err)
}

func structureResult(catalog *StructureCatalog, err error) (map[string]any, error) {
	if err != nil {
		var problem *StructureError
		if errors.As(err, &problem) {
			return nil, &mcp.Error{Code: problem.Code, Message: problem.Message}
		}
		return nil, err
	}
	return map[string]any{"version": catalog.Version, "field_types": catalog.FieldTypes, "definitions": catalog.Definitions}, nil
}
