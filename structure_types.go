package skriveri

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// AbilityBlueprints covers the configuration shared by all sites.
const AbilityBlueprints = "blueprints"

// StructureAbility gates both reading and editing the structural configuration.
func StructureAbility() Ability { return Ability{Action: "manage", Kind: AbilityBlueprints} }

// StructureCatalog is the editable source, before fieldset imports are expanded.
type StructureCatalog struct {
	Version     string                `json:"version"`
	FieldTypes  []string              `json:"field_types"`
	Definitions []StructureDefinition `json:"definitions"`
}

// StructureChange replaces a definition at a known catalog version.
// Create must be true for a new handle and false for an existing one.
type StructureChange struct {
	Version    string              `json:"version"`
	Create     bool                `json:"create,omitempty"`
	Definition StructureDefinition `json:"definition"`
}

// StructureDefinition describes one blueprint, fieldset, collection or global set.
// Imports and fields belong to blueprint sources. Collections and globals
// point to a blueprint by handle and carry their own revision settings.
type StructureDefinition struct {
	Kind          string           `json:"kind"`
	Handle        string           `json:"handle"`
	Title         string           `json:"title"`
	Imports       []string         `json:"imports,omitempty"`
	Fields        []StructureField `json:"fields,omitempty"`
	Blueprint     string           `json:"blueprint,omitempty"`
	Route         string           `json:"route,omitempty"`
	Tree          bool             `json:"tree,omitempty"`
	Dated         bool             `json:"dated,omitempty"`
	Revisions     bool             `json:"revisions,omitempty"`
	RevisionsKeep *int             `json:"revisions_keep,omitempty"`
	Sites         []string         `json:"sites,omitempty"`
	Sort          []StructureOrder `json:"sort,omitempty"`
}

// StructureOrder sets the default ordering for a collection.
type StructureOrder struct {
	Field string      `json:"field"`
	Dir   content.Dir `json:"dir,omitempty"`
}

// StructureField is an editable field, including its type-specific configuration.
type StructureField struct {
	Handle       string           `json:"handle"`
	Type         string           `json:"type"`
	Display      string           `json:"display,omitempty"`
	Instructions string           `json:"instructions,omitempty"`
	Required     bool             `json:"required,omitempty"`
	Config       map[string]any   `json:"config,omitempty"`
	Fields       []StructureField `json:"fields,omitempty"`
	Sets         []StructureSet   `json:"sets,omitempty"`
}

// StructureSet describes a replicator block, distinct from a reusable fieldset.
type StructureSet struct {
	Handle       string           `json:"handle"`
	Display      string           `json:"display,omitempty"`
	Instructions string           `json:"instructions,omitempty"`
	Fields       []StructureField `json:"fields"`
}

// StructureError identifies an invalid change or a stale editor.
type StructureError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *StructureError) Error() string { return e.Message }

func invalidStructure(format string, args ...any) error {
	return &StructureError{"structure_invalid", fmt.Sprintf("skriveri: "+format, args...)}
}

// UnmarshalJSON refuses misspelled keys instead of silently dropping settings.
func (ch *StructureChange) UnmarshalJSON(data []byte) error {
	type change StructureChange
	var v change
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	*ch = StructureChange(v)
	return nil
}

// UnmarshalJSON applies strict field decoding to standalone definitions too.
func (d *StructureDefinition) UnmarshalJSON(data []byte) error {
	type definition StructureDefinition
	var v definition
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	normalizeFieldConfig(v.Fields)
	*d = StructureDefinition(v)
	return nil
}

// Use the same number representation as form definitions. In particular,
// large integer bounds must not pass through float64 on their way to YAML.
func normalizeFieldConfig(fields []StructureField) {
	for _, f := range fields {
		plainNumbers(f.Config)
		normalizeFieldConfig(f.Fields)
		for _, s := range f.Sets {
			normalizeFieldConfig(s.Fields)
		}
	}
}

func editorFields(fields []content.Field) []StructureField {
	out := make([]StructureField, 0, len(fields))
	for _, f := range fields {
		v := StructureField{Handle: f.Handle, Type: f.Type, Display: f.Display, Instructions: f.Instructions, Required: f.Required, Config: f.Config, Fields: editorFields(f.Fields)}
		for _, s := range f.Sets {
			v.Sets = append(v.Sets, StructureSet{s.Handle, s.Display, s.Instructions, editorFields(s.Fields)})
		}
		out = append(out, v)
	}
	return out
}

func sourceFields(fields []StructureField) []content.Field {
	var out []content.Field
	for _, f := range fields {
		v := content.Field{Handle: f.Handle, Type: f.Type, Display: f.Display, Instructions: f.Instructions, Required: f.Required, Config: f.Config, Fields: sourceFields(f.Fields)}
		for _, s := range f.Sets {
			v.Sets = append(v.Sets, content.FieldSet{Handle: s.Handle, Display: s.Display, Instructions: s.Instructions, Fields: sourceFields(s.Fields)})
		}
		out = append(out, v)
	}
	return out
}
