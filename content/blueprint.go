package content

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Field is one field in a blueprint.
type Field struct {
	// Handle is the key under which the value is stored in [Entry.Data].
	Handle string `yaml:"handle"`
	// Type is the field type's name, such as "text" or "select".
	Type string `yaml:"type"`
	// Display is the label shown in the control panel.
	Display string `yaml:"display,omitempty"`
	// Instructions explain the field to editors and agents. They begin
	// the field's description in the JSON Schema, before the sentence
	// saying what a valid value looks like.
	Instructions string `yaml:"instructions,omitempty"`
	// Required fields must have a non-empty value.
	Required bool `yaml:"required,omitempty"`
	// Config holds type-specific options, such as a select field's
	// "options" or an integer field's "min" and "max".
	Config map[string]any `yaml:"config,omitempty"`
}

// Blueprint defines the fields an entry has.
type Blueprint struct {
	// Handle identifies the blueprint. It is the file name, not a YAML key.
	Handle string `yaml:"-"`
	// Title is the blueprint's human-readable name.
	Title string `yaml:"title,omitempty"`
	// Fields lists the blueprint's fields in display order.
	Fields []Field `yaml:"fields,omitempty"`
}

// Field returns the field with the given handle.
func (b *Blueprint) Field(handle string) (Field, bool) {
	for _, f := range b.Fields {
		if f.Handle == handle {
			return f, true
		}
	}
	return Field{}, false
}

// Clone returns a deep copy of b.
func (b *Blueprint) Clone() *Blueprint {
	if b == nil {
		return nil
	}
	c := *b
	if b.Fields != nil {
		c.Fields = make([]Field, len(b.Fields))
		for i, f := range b.Fields {
			f.Config = CloneData(f.Config)
			c.Fields[i] = f
		}
	}
	return &c
}

// Check validates the blueprint's definition: its handle, and each field's
// handle (valid, unique, not reserved) and type. When types is not nil it
// also checks that each type is registered and that each field's config is
// valid for its type. It returns a *ConfigError listing every problem.
func (b *Blueprint) Check(types *FieldTypes) error {
	cerr := &ConfigError{Kind: "blueprint", Handle: b.Handle}
	if !ValidHandle(b.Handle) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("handle %q is invalid: %s", b.Handle, HandleRule))
	}
	seen := map[string]bool{}
	for i, f := range b.Fields {
		name := fmt.Sprintf("field %d", i)
		if f.Handle != "" {
			name = fmt.Sprintf("field %q", f.Handle)
		}
		switch {
		case !ValidHandle(f.Handle):
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("%s: handle %q is invalid: %s", name, f.Handle, HandleRule))
		case IsReserved(f.Handle):
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("%s: %q is a built-in entry attribute and cannot be a field handle", name, f.Handle))
		case seen[f.Handle]:
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("%s: handle is used more than once", name))
		}
		seen[f.Handle] = true
		if f.Type == "" {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("%s: type is required", name))
			continue
		}
		if types == nil {
			continue
		}
		ft, ok := types.Get(f.Type)
		if !ok {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("%s: unknown type %q; use one of %s", name, f.Type, strings.Join(types.Names(), ", ")))
			continue
		}
		if cc, ok := ft.(ConfigChecker); ok {
			if err := cc.CheckConfig(f); err != nil {
				cerr.Problems = append(cerr.Problems, fmt.Sprintf("%s: %v", name, err))
			}
		}
	}
	if len(cerr.Problems) > 0 {
		return cerr
	}
	return nil
}

func (b *Blueprint) fieldHandles() string {
	hs := make([]string, len(b.Fields))
	for i, f := range b.Fields {
		hs[i] = f.Handle
	}
	if len(hs) == 0 {
		return "(none)"
	}
	return strings.Join(hs, ", ")
}

// IsEmpty reports whether a field value means "no value": nil, the empty
// string, or an empty list (a slice or array of any element type). false
// and 0 are values. A required field rejects an empty value, and the
// service layer drops empty values before it saves an entry, so null, "",
// and [] all mean the same.
func IsEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []string:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	rv := reflect.ValueOf(v)
	return (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) && rv.Len() == 0
}

// Validate checks data against the blueprint and returns the normalised
// values (see [FieldType]). Nil values count as absent and are dropped.
//
// On failure it returns a *ValidationError listing every failing field in
// blueprint order, followed by any keys the blueprint does not define.
func (b *Blueprint) Validate(types *FieldTypes, data map[string]any) (map[string]any, error) {
	verr := &ValidationError{Blueprint: b.Handle}
	out := make(map[string]any, len(data))
	for _, f := range b.Fields {
		ft, ok := types.Get(f.Type)
		if !ok {
			verr.add(f.Handle, "field_type", fmt.Sprintf("the blueprint uses field type %q, which is not registered; fix the blueprint", f.Type))
			continue
		}
		v, present := data[f.Handle]
		if !present || v == nil {
			if f.Required {
				verr.add(f.Handle, "required", "is required: provide "+ft.Describe(f))
			}
			continue
		}
		nv, err := ft.Normalize(f, v)
		if err != nil {
			fe, ok := err.(*FieldError)
			if !ok {
				fe = &FieldError{Rule: "invalid", Message: err.Error()}
			}
			verr.Errors = append(verr.Errors, FieldError{Field: f.Handle, Rule: fe.Rule, Message: fe.Message, Params: fe.Params})
			continue
		}
		if f.Required && IsEmpty(nv) {
			verr.add(f.Handle, "required", "is required and must not be empty: provide "+ft.Describe(f))
			continue
		}
		out[f.Handle] = nv
	}
	var unknown []string
	for k := range data {
		if _, ok := b.Field(k); !ok {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	for _, k := range unknown {
		verr.add(k, "unknown", fmt.Sprintf("is not a field of blueprint %q; remove it or use one of: %s", b.Handle, b.fieldHandles()))
	}
	if len(verr.Errors) > 0 {
		return nil, verr
	}
	return out, nil
}

// JSONSchemaDialect is the JSON Schema dialect [Blueprint.JSONSchema] uses.
const JSONSchemaDialect = "https://json-schema.org/draft/2020-12/schema"

// JSONSchema returns a JSON Schema (draft 2020-12) object describing an
// entry's data for this blueprint. Each property carries the field's
// display name as its title and, as its description, the field's
// instructions (if any) followed by a sentence saying what a valid value
// looks like. Unknown properties are not allowed.
func (b *Blueprint) JSONSchema(types *FieldTypes) map[string]any {
	props := make(map[string]any, len(b.Fields))
	required := []any{}
	for _, f := range b.Fields {
		var p map[string]any
		var rule string
		if ft, ok := types.Get(f.Type); ok {
			p = ft.Schema(f)
			rule = "Must be " + ft.Describe(f) + "."
		} else {
			p = map[string]any{}
			rule = fmt.Sprintf("Field type %q is not registered.", f.Type)
		}
		desc := strings.TrimSpace(f.Instructions)
		switch {
		case desc == "":
			desc = rule
		default:
			if !strings.HasSuffix(desc, ".") && !strings.HasSuffix(desc, "!") && !strings.HasSuffix(desc, "?") {
				desc += "."
			}
			desc += " " + rule
		}
		if f.Display != "" {
			p["title"] = f.Display
		}
		if desc != "" {
			p["description"] = desc
		}
		props[f.Handle] = p
		if f.Required {
			required = append(required, f.Handle)
		}
	}
	s := map[string]any{
		"$schema":              JSONSchemaDialect,
		"type":                 "object",
		"properties":           props,
		"required":             required,
		"additionalProperties": false,
	}
	if b.Title != "" {
		s["title"] = b.Title
	}
	return s
}
