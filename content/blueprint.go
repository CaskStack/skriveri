package content

import (
	"fmt"
	"reflect"
	"slices"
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
	// Fields lists the child fields of a group or grid (a compound type
	// of shape [ShapeGroup] or [ShapeGrid]), in display order. A
	// blueprint file writes them under the field's "fields" key; they are
	// read and written with the blueprint (see [Blueprint.EncodeYAML]),
	// so a form field's own "fields" stays its own.
	Fields []Field `yaml:"-"`
	// Sets lists the kinds of set a replicator (a compound type of shape
	// [ShapeReplicator]) offers, in menu order. A blueprint file writes
	// them under the field's "sets" key.
	Sets []FieldSet `yaml:"-"`
}

// FieldSet is one kind of set a replicator field offers, such as a page's
// "image" block. A set's value is an object tagged with the set's handle
// under "type" (see [ShapeReplicator]).
type FieldSet struct {
	// Handle names the set in a value's "type" and in definition paths.
	// "type" and "enabled" are reserved in a set, so cannot be field
	// handles in it.
	Handle string
	// Display is the set's label in the control panel's menu.
	Display string
	// Instructions explain the set to editors and agents.
	Instructions string
	// Fields lists the set's fields in display order.
	Fields []Field
}

// Nests reports whether the field defines child fields or sets: whether
// it is a compound field as written, whatever its type.
func (f Field) Nests() bool { return len(f.Fields) > 0 || len(f.Sets) > 0 }

// cloneField returns a deep copy of a field definition.
func cloneField(f Field) Field {
	f.Config = CloneData(f.Config)
	if f.Fields != nil {
		f.Fields = cloneFields(f.Fields)
	}
	if f.Sets != nil {
		sets := make([]FieldSet, len(f.Sets))
		for i, s := range f.Sets {
			if s.Fields != nil {
				s.Fields = cloneFields(s.Fields)
			}
			sets[i] = s
		}
		f.Sets = sets
	}

	return f
}

func cloneFields(fields []Field) []Field {
	out := make([]Field, len(fields))
	for i, f := range fields {
		out[i] = cloneField(f)
	}

	return out
}

// Blueprint defines the fields an entry has.
type Blueprint struct {
	// Handle identifies the blueprint. It is the file name, not a YAML key.
	Handle string `yaml:"-"`
	// Title is the blueprint's human-readable name.
	Title string `yaml:"title,omitempty"`
	// Imports names reusable fieldsets in order, before local fields. A
	// resolved blueprint has no imports. See [ResolveBlueprint].
	Imports []string `yaml:"imports,omitempty"`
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
	c.Imports = slices.Clone(b.Imports)
	if b.Fields != nil {
		c.Fields = cloneFields(b.Fields)
	}
	return &c
}

// FieldAt returns the field definition at a definition path (see
// [DefinitionPath]), such as "address.city", "cast.actor", or
// "blocks.image.caption". A path of one segment is a top-level field, as
// [Blueprint.Field] finds it.
func (b *Blueprint) FieldAt(path string) (Field, bool) {
	segs := SplitPath(path)
	fields := b.Fields
	for i := 0; i < len(segs); i++ {
		f, ok := fieldIn(fields, segs[i])
		if !ok {
			return Field{}, false
		}
		if i == len(segs)-1 {
			return f, true
		}
		if len(f.Sets) > 0 {
			i++
			set, ok := setIn(f.Sets, segs[i])
			if !ok || i == len(segs)-1 {
				return Field{}, false
			}
			fields = set.Fields
			continue
		}
		fields = f.Fields
	}

	return Field{}, false
}

// SetAt returns the replicator set at a definition path, such as
// "blocks.image".
func (b *Blueprint) SetAt(path string) (FieldSet, bool) {
	f, ok := b.FieldAt(PathParent(path))
	if !ok || PathParent(path) == "" {
		return FieldSet{}, false
	}

	return setIn(f.Sets, PathBase(path))
}

// Check validates the blueprint's definition: its handle, and each field's
// handle (valid, unique, not reserved) and type, at every depth. When types
// is not nil it also checks that each type is registered and that each
// field's config is valid for its type. It returns a *ConfigError listing
// every problem, each naming the field by its definition path.
//
// For compound fields it refuses: "fields" on a type that takes none, and
// "sets" on anything but a replicator; a group or grid without fields; a
// replicator without sets, or a set without fields; invalid or duplicate
// child or set handles, and child or set handles of digits only (they
// would read as list positions in a path); "type" and "enabled" as a
// field handle in a set; a field with both "fields" and "sets"; and
// compound fields nested deeper than [MaxNestingDepth]. Without types, a
// field that has "fields" or "sets" is taken to be compound.
//
// A markdown field named "content" inside a compound field is allowed:
// only a top-level "content" field is a flat file's body.
func (b *Blueprint) Check(types *FieldTypes) error {
	cerr := &ConfigError{Kind: "blueprint", Handle: b.Handle}
	if !ValidHandle(b.Handle) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("handle %q is invalid: %s", b.Handle, HandleRule))
	}
	c := checker{types: types, add: func(format string, args ...any) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf(format, args...))
	}}
	seen := make(map[string]bool)
	for _, handle := range b.Imports {
		if !ValidHandle(handle) {
			c.add("import %q is invalid: %s", handle, HandleRule)
		} else if seen[handle] {
			c.add("fieldset %q is imported more than once; import it only once", handle)
		}
		seen[handle] = true
	}
	c.fields(b.Fields, "", "", 1, false)
	if len(cerr.Problems) > 0 {
		return cerr
	}
	return nil
}

// checker checks field definitions at every depth for Blueprint.Check.
type checker struct {
	types *FieldTypes
	add   func(format string, args ...any)
}

// fields checks one list of fields: the blueprint's (parent ""), a
// compound field's, or a set's. depth is the depth a compound field in the
// list would have.
func (c checker) fields(fields []Field, parent, owner string, depth int, inSet bool) {
	top := parent == ""
	seen := map[string]bool{}
	for i, f := range fields {
		name := fmt.Sprintf("field %d", i)
		if !top {
			name = fmt.Sprintf("%s, field %d", owner, i)
		}
		if f.Handle != "" {
			name = fmt.Sprintf("field %q", JoinPath(parent, f.Handle))
		}
		switch {
		case !ValidHandle(f.Handle):
			c.add("%s: handle %q is invalid: %s", name, f.Handle, HandleRule)
		case top && IsReserved(f.Handle):
			c.add("%s: %q is a built-in entry attribute and cannot be a field handle", name, f.Handle)
		case !top && allDigits(f.Handle):
			c.add("%s: handle %q is all digits, which reads as a list position in a path; add a letter, such as %q", name, f.Handle, "item_"+f.Handle)
		case inSet && (f.Handle == SetTypeKey || f.Handle == SetEnabledKey):
			c.add(`%s: %q is reserved in a set (a set's value keeps its set's handle under "type" and "enabled": false when hidden); rename the field`, name, f.Handle)
		case seen[f.Handle]:
			c.add("%s: handle is used more than once", name)
		}
		seen[f.Handle] = true
		if f.Type == "" {
			c.add("%s: type is required", name)
			continue
		}
		c.field(f, JoinPath(parent, f.Handle), name, depth)
	}
}

// field checks one field's type, config, and children.
func (c checker) field(f Field, path, name string, depth int) {
	if len(f.Fields) > 0 && len(f.Sets) > 0 {
		c.add(`%s: has both "fields" and "sets"; a group or grid has fields, a replicator has sets`, name)
	}
	nests := f.Nests()
	if c.types != nil {
		ft, ok := c.types.Get(f.Type)
		if !ok {
			c.add("%s: unknown type %q; use one of %s", name, f.Type, strings.Join(c.types.Names(), ", "))
			return
		}
		if cc, ok := ft.(ConfigChecker); ok {
			if err := cc.CheckConfig(f); err != nil {
				c.add("%s: %v", name, err)
			}
		}
		ct, compound := ft.(CompoundType)
		switch {
		case !compound:
			if len(f.Fields) > 0 {
				c.add(`%s: type %q does not take "fields"; only a field that nests fields, such as a group or grid, has them`, name, f.Type)
			}
			if len(f.Sets) > 0 {
				c.add(`%s: type %q does not take "sets"; only a replicator has them`, name, f.Type)
			}
			return
		case ct.Shape() == ShapeReplicator:
			if len(f.Fields) > 0 {
				c.add(`%s: a %s does not take "fields"; list its fields under each of its "sets"`, name, f.Type)
			}
			if len(f.Sets) == 0 {
				c.add(`%s: a %s needs at least one set under "sets", such as {handle: text, fields: [{handle: body, type: markdown}]}`, name, f.Type)
			}
		default:
			if len(f.Sets) > 0 {
				c.add(`%s: a %s does not take "sets"; only a replicator has them`, name, f.Type)
			}
			if len(f.Fields) == 0 {
				c.add(`%s: a %s needs at least one field under "fields", such as {handle: city, type: text}`, name, f.Type)
			}
		}
		nests = true
	}
	if !nests {
		return
	}
	if depth > MaxNestingDepth {
		c.add("%s: compound fields nest at most %d deep, and this one is at depth %d; flatten the blueprint", name, MaxNestingDepth, depth)
		return
	}
	if len(f.Fields) > 0 {
		c.fields(f.Fields, path, name, depth+1, false)
	}
	seen := map[string]bool{}
	for i, set := range f.Sets {
		sname := fmt.Sprintf("%s, set %d", name, i)
		if set.Handle != "" {
			sname = fmt.Sprintf("%s, set %q", name, set.Handle)
		}
		switch {
		case !ValidHandle(set.Handle):
			c.add("%s: handle %q is invalid: %s", sname, set.Handle, HandleRule)
		case allDigits(set.Handle):
			c.add("%s: handle %q is all digits, which reads as a list position in a path; add a letter, such as %q", sname, set.Handle, "set_"+set.Handle)
		case seen[set.Handle]:
			c.add("%s: handle is used more than once", sname)
		}
		seen[set.Handle] = true
		if len(set.Fields) == 0 {
			c.add(`%s: a set needs at least one field under "fields", such as {handle: caption, type: text}`, sname)
			continue
		}
		c.fields(set.Fields, JoinPath(path, set.Handle), sname, depth+1, true)
	}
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

// lacksValue reports whether a required field's normalised value counts as
// missing: [IsEmpty], or a string of only white space, which says nothing.
func lacksValue(v any) bool {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return true
	}
	return IsEmpty(v)
}

// IsEmpty reports whether a field value means "no value": nil, the empty
// string, an empty list (a slice or array of any element type), or an
// empty map. A map is also empty when every value in it is empty, and a
// list when every item in it is a map or list that is empty, so a group
// whose fields are all empty, and a grid whose rows are, count as no value
// (a list holding "" is not empty: "" is an item). false and 0 are values.
// A required field rejects an empty value, and the service layer drops
// empty values before it saves an entry, so null, "", [], and {} all mean
// the same.
func IsEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []string:
		return len(x) == 0
	case []any:
		for _, item := range x {
			if !emptyContainer(item) {
				return false
			}
		}
		return true
	case map[string]any:
		for _, item := range x {
			if !IsEmpty(item) {
				return false
			}
		}
		return true
	case []map[string]any:
		for _, item := range x {
			if !IsEmpty(item) {
				return false
			}
		}
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() == 0
	}
	return false
}

// emptyContainer reports whether v is a map or list that is empty.
func emptyContainer(v any) bool {
	switch v.(type) {
	case nil, string:
		return false
	}
	if listLen(v) >= 0 {
		return IsEmpty(v)
	}
	if _, ok := v.(map[string]any); ok {
		return IsEmpty(v)
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Map && rv.Len() == 0
}

// Validate checks data against the blueprint and returns the normalised
// values (see [FieldType]). Nil values count as absent and are dropped.
//
// Compound fields (see [CompoundType]) are normalised at every depth, to
// the canonical form [NormalizeCompound] describes.
//
// On failure it returns a *ValidationError listing every failing value in
// blueprint order, followed by any keys the blueprint does not define.
// Each error's Field is the failing value's path (see [JoinPath]): a
// top-level handle such as "title", or a nested value's path such as
// "address.city" or "blocks.2.caption". Inside a compound field, every
// failing value is listed: rows in order, and in each row its fields in
// definition order, then keys the row should not have.
func (b *Blueprint) Validate(types *FieldTypes, data map[string]any) (map[string]any, error) {
	return b.ValidateKeeping(types, data, nil)
}

// ValidateKeeping validates data as [Blueprint.Validate] does, except that
// a replicator set whose "type" names no set of its field is kept exactly
// as it is, in its position, when held holds it: when the stored entry,
// global set, or term the data replaces has a set of that type with the
// same keys and values in the same field (see [HeldSetsOf]). So a set
// whose type the blueprint dropped does not block saving what is stored,
// while a new or changed set of an unknown type is refused as before,
// with the rule "set_type". Each held set is kept as often as held holds
// it, anywhere at its definition path: a copy beyond that is refused with
// the rule "set_copy", whose message says how many are held and how many
// data has. With nil held it is Validate.
func (b *Blueprint) ValidateKeeping(types *FieldTypes, data map[string]any, held *HeldSets) (map[string]any, error) {
	types = types.keeping(held, b.Fields, data)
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
		if ct, ok := ft.(CompoundType); ok {
			nv, err := ct.NormalizeWith(types.scoped(f.Handle), f, v)
			if err != nil {
				n := normalizer{}
				n.nested(f.Handle, err, true)
				verr.Errors = append(verr.Errors, n.errs...)
				continue
			}
			if f.Required && lacksValue(nv) {
				verr.add(f.Handle, "required", "is required and must not be empty: provide "+ft.Describe(f))
				continue
			}
			if fe := nulCharacter(f.Handle, nv); fe != nil {
				verr.Errors = append(verr.Errors, *fe)
				continue
			}
			out[f.Handle] = nv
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
		if f.Required && lacksValue(nv) {
			verr.add(f.Handle, "required", "is required and must not be empty: provide "+ft.Describe(f))
			continue
		}
		if fe := nulCharacter(f.Handle, nv); fe != nil {
			verr.Errors = append(verr.Errors, *fe)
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
// looks like. Unknown properties are not allowed. Compound fields nest
// (see [CompoundSchema]): a group is an object, a grid an array of
// objects, and a replicator an array of oneOf set objects, each with
// "type" as a const; every nested property has a title and description
// as a top-level one does.
func (b *Blueprint) JSONSchema(types *FieldTypes) map[string]any {
	props := make(map[string]any, len(b.Fields))
	required := []any{}
	for _, f := range b.Fields {
		props[f.Handle] = fieldSchema(types, f)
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
