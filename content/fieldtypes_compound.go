package content

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Compound field types: group, grid, and replicator. Their values hold the
// values of other fields, which a blueprint defines under the field's
// "fields" (group, grid) or "sets" (replicator).

// The names of the built-in compound field types.
const (
	// GroupFieldType is a group: an object holding one value for each of
	// its fields, such as an address.
	GroupFieldType = "group"
	// GridFieldType is a grid: a list of rows, each an object holding a
	// value for each of the grid's fields, such as a cast list.
	GridFieldType = "grid"
	// ReplicatorFieldType is a replicator: a list of sets, each an object
	// tagged with its set's handle under "type", such as a page's blocks.
	ReplicatorFieldType = "replicator"
)

// Limits on compound values, checked by [Blueprint.Check] and by
// normalisation.
const (
	// MaxNestingDepth is how deep compound fields nest: a compound field
	// at the top of a blueprint is at depth 1, a compound field among its
	// fields at depth 2, and so on. A blueprint that nests deeper is
	// refused.
	MaxNestingDepth = 4
	// MaxListItems is the most rows or sets a grid or replicator value may
	// hold, whatever its config says. A longer list is refused before any
	// of its items is looked at.
	MaxListItems = 500
)

// The reserved keys of a replicator set.
const (
	// SetTypeKey holds a replicator set's handle in each set's value.
	SetTypeKey = "type"
	// SetEnabledKey is false in a set's value when the set is hidden from
	// the site. It is absent when the set is enabled.
	SetEnabledKey = "enabled"
)

// CompoundShape is the layout of a compound field's value.
type CompoundShape int

// The shapes of compound values. Every compound value is one of these, so
// both storage drivers can store any compound type, including one an
// application registers.
const (
	// ShapeGroup is an object (map[string]any) holding a value for each of
	// the field's [Field.Fields], keyed by handle.
	ShapeGroup CompoundShape = iota + 1
	// ShapeGrid is a list ([]any) of rows, each an object holding a value
	// for each of the field's [Field.Fields].
	ShapeGrid
	// ShapeReplicator is a list ([]any) of sets, each an object whose
	// "type" names one of the field's [Field.Sets] and which holds a value
	// for each of that set's fields, and "enabled": false when the set is
	// hidden.
	ShapeReplicator
)

// String returns the shape's name: "group", "grid", or "replicator".
func (s CompoundShape) String() string {
	switch s {
	case ShapeGroup:
		return "group"
	case ShapeGrid:
		return "grid"
	case ShapeReplicator:
		return "replicator"
	}

	return "shape(" + strconv.Itoa(int(s)) + ")"
}

// CompoundType is implemented by a [FieldType] whose value holds the values
// of other fields: the child fields a blueprint lists under the field's
// "fields" (ShapeGroup and ShapeGrid) or "sets" (ShapeReplicator).
//
// [Blueprint.Check], [Blueprint.Validate], [Blueprint.JSONSchema], the
// walkers ([WalkFields], [WalkValues]), and the diff use only this
// interface, so an application can register its own compound type: pick a
// shape, and build NormalizeWith and SchemaWith on [NormalizeCompound] and
// [CompoundSchema], adding the type's own rules.
type CompoundType interface {
	FieldType
	// Shape is the layout of the type's values. It does not depend on
	// the field.
	Shape() CompoundShape
	// NormalizeWith checks a non-nil value and returns it in canonical
	// form (see [NormalizeCompound]), normalising each child value with
	// its own type from types. On failure it returns a *ValidationError
	// whose errors' Field is the path of the failing value relative to
	// the field's value ("" for the value itself, "city", "2.caption"),
	// or a *FieldError, whose Field is read the same way.
	NormalizeWith(types *FieldTypes, f Field, value any) (any, error)
	// SchemaWith returns a JSON Schema fragment for the field's value,
	// describing each child with its own type from types.
	SchemaWith(types *FieldTypes, f Field) map[string]any
}

// Compound returns the compound type registered under name, if the type
// with that name is one.
func (r *FieldTypes) Compound(name string) (CompoundType, bool) {
	ft, ok := r.Get(name)
	if !ok {
		return nil, false
	}
	ct, ok := ft.(CompoundType)

	return ct, ok
}

// Normalize normalises one field's non-nil value with the field's type
// from r: a compound type's value with [CompoundType.NormalizeWith] and
// r, any other with [FieldType.Normalize]. It returns an error when the
// type is not registered, and otherwise the type's error: a *FieldError,
// or for a compound type a *ValidationError with relative paths (see
// [CompoundType]). Storage drivers use it to put values read back into
// canonical form at every depth.
func (r *FieldTypes) Normalize(f Field, value any) (any, error) {
	ft, ok := r.Get(f.Type)
	if !ok {
		return nil, Invalid("field_type", "the blueprint uses field type %q, which is not registered; fix the blueprint", f.Type)
	}
	if ct, ok := ft.(CompoundType); ok {
		return ct.NormalizeWith(r, f, value)
	}

	return ft.Normalize(f, value)
}

// compoundType is a built-in compound type. types is the registry that
// holds it, so Normalize and Schema, which the FieldType interface calls
// without one, see the same child types as NormalizeWith and SchemaWith.
type compoundType struct {
	name  string
	shape CompoundShape
	types *FieldTypes
}

func (t compoundType) Name() string            { return t.name }
func (t compoundType) Shape() CompoundShape    { return t.shape }
func (t compoundType) Describe(f Field) string { return DescribeCompound(t.shape, f) }

func (t compoundType) Normalize(f Field, v any) (any, error) {
	if t.types == nil {
		return nil, Invalid("field_type", "field type %q cannot normalise its fields without a registry", t.name)
	}

	return t.NormalizeWith(t.types, f, v)
}

func (t compoundType) NormalizeWith(types *FieldTypes, f Field, v any) (any, error) {
	return NormalizeCompound(types, t.shape, f, v)
}

func (t compoundType) Schema(f Field) map[string]any { return t.SchemaWith(t.types, f) }

func (t compoundType) SchemaWith(types *FieldTypes, f Field) map[string]any {
	return CompoundSchema(types, t.shape, f)
}

func (t compoundType) CheckConfig(f Field) error { return CheckCompoundConfig(t.shape, f) }

// CheckCompoundConfig checks the config options the shape takes: for a
// grid, "min_rows" (a whole number, 0 or more) and "max_rows" (a positive
// whole number); for a replicator, "max_sets" (a positive whole number).
// None may exceed [MaxListItems], and min_rows may not exceed max_rows.
// A group takes none. Unknown keys are left alone, as for every type.
func CheckCompoundConfig(shape CompoundShape, f Field) error {
	limit := func(key string, positive bool) error {
		v, ok := f.Config[key]
		if !ok || v == nil {
			return nil
		}
		i, ok := toInt64(v)
		if _, isBool := v.(bool); isBool {
			ok = false
		}
		switch {
		case !ok || i < 0 || (positive && i == 0):
			if positive {
				return fmt.Errorf("config %q must be a positive whole number, such as 20; got %s", key, got(v))
			}
			return fmt.Errorf("config %q must be a whole number, 0 or more; got %s", key, got(v))
		case i > MaxListItems:
			return fmt.Errorf("config %q is %d, above the limit of %d items in a list; use %d or less", key, i, MaxListItems, MaxListItems)
		}
		return nil
	}
	switch shape {
	case ShapeGrid:
		if err := limit("min_rows", false); err != nil {
			return err
		}
		if err := limit("max_rows", true); err != nil {
			return err
		}
		min, hasMin := configInt(f, "min_rows")
		max, hasMax := configInt(f, "max_rows")
		if hasMin && hasMax && min > max {
			return fmt.Errorf(`config "min_rows" (%d) must not be greater than "max_rows" (%d)`, min, max)
		}
	case ShapeReplicator:
		return limit("max_sets", true)
	}

	return nil
}

// listLimits returns the most items a compound list may hold (its config's
// max_rows or max_sets, never above MaxListItems), the config key it came
// from ("" for the hard cap), and the least rows (min_rows, or 0).
func listLimits(shape CompoundShape, f Field) (max int64, rule string, min int64) {
	max = MaxListItems
	key := "max_sets"
	if shape == ShapeGrid {
		key = "max_rows"
		if m, ok := configInt(f, "min_rows"); ok && m > 0 {
			min = m
		}
	}
	if m, ok := configInt(f, key); ok && m > 0 && m < max {
		max, rule = m, key
	}

	return max, rule, min
}

// childList names a list of child fields for a message, such as
// `"street", "city" (required)`.
func childList(fields []Field) string {
	const most = 8
	var b strings.Builder
	for i, c := range fields {
		if i == most {
			fmt.Fprintf(&b, ", and %d more", len(fields)-most)
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Quote(c.Handle))
		if c.Required {
			b.WriteString(" (required)")
		}
	}

	return b.String()
}

// setHandles returns the handles of a field's sets.
func setHandles(f Field) []string {
	hs := make([]string, len(f.Sets))
	for i, s := range f.Sets {
		hs[i] = s.Handle
	}

	return hs
}

// DescribeCompound says what a valid value of a compound field of the
// given shape looks like, naming its fields or sets and its limits, in
// one sentence fit for an error message.
func DescribeCompound(shape CompoundShape, f Field) string {
	switch shape {
	case ShapeGroup:
		if len(f.Fields) == 0 {
			return "an object (the field defines no fields)"
		}
		return "an object with the fields " + childList(f.Fields)
	case ShapeGrid:
		d := "a list of rows, each an object with the fields " + childList(f.Fields)
		if len(f.Fields) == 0 {
			d = "a list of rows (the field defines no fields)"
		}
		max, rule, min := listLimits(shape, f)
		switch {
		case min > 0 && rule != "":
			d += fmt.Sprintf(", from %d to %d rows", min, max)
		case min > 0:
			d += fmt.Sprintf(", at least %d rows", min)
		default:
			d += fmt.Sprintf(", at most %d rows", max)
		}
		return d
	case ShapeReplicator:
		if len(f.Sets) == 0 {
			return "a list of sets (the field defines no sets)"
		}
		max, _, _ := listLimits(shape, f)
		return fmt.Sprintf(`a list of at most %d sets, each an object whose "type" is one of %s, with that set's fields, and "enabled": false to hide it; a set of another type is refused unless the stored entry already holds it unchanged`, max, quoteList(setHandles(f)))
	}

	return "a compound value"
}

// --- normalisation ---

// NormalizeCompound checks a non-nil value of a compound field of the given
// shape and returns it in canonical form, normalising each child value with
// its type from types (compound children through their own
// [CompoundType.NormalizeWith]).
//
// It accepts what storage drivers and Go callers give: an object as any
// map with string keys; a list as []any, []map[string]any, []string
// (empty only, as an empty list decodes), or any other slice; leaf values
// in any form their type accepts (numbers as int, int64, float64, or
// json.Number; dates as time.Time or a string). The canonical form is:
//
//   - a group: map[string]any of its fields' non-empty normalised values,
//     never nil;
//   - a grid: []any of rows, each a map[string]any of the row's non-empty
//     normalised values; rows left empty are dropped; never nil;
//   - a replicator: []any of sets, each a map[string]any holding "type"
//     (the set's handle), "enabled": false only when the set is disabled,
//     and the set's non-empty normalised values; sets are never dropped.
//
// A value is empty as [IsEmpty] says, and empty values are left out at
// every depth, as the service layer leaves them out at the top. A grid's
// row, or a group inside the value, that is empty as given is dropped
// before its fields' rules apply, so a required child does not refuse a
// row or group that holds nothing; a required group that is empty is
// refused as a whole. A set is never empty, because its "type" is a
// value. A list longer than [MaxListItems] is refused before its items
// are read. A grid's min_rows applies once it has a row that is not
// empty: an empty grid is no value, refused only when the field is
// required.
//
// On failure it returns a *ValidationError listing every failing value in
// definition order (rows in order, and in each row its fields in order,
// then keys the row should not have), each Field a path relative to the
// value: "" for the value itself, "2.caption" for a row's field.
func NormalizeCompound(types *FieldTypes, shape CompoundShape, f Field, v any) (any, error) {
	n := normalizer{types: types}
	out := n.compound(shape, f, v, "", types.scopePath())
	if len(n.errs) > 0 {
		return nil, &ValidationError{Errors: n.errs}
	}

	return out, nil
}

// NormalizeStored puts a stored value of field f, read back by a storage
// driver, into canonical form as far as it can, with the field's type from
// r. When [FieldTypes.Normalize] accepts the value, it returns what
// Normalize returns and a nil error. Otherwise it normalises a compound
// value leaf by leaf, so every value the blueprint still accepts comes
// back in its type's form, and keeps as decoded only what fails: a leaf
// its type refuses, a row that is not an object, a set whose type the
// field no longer defines, and a key the fields do not define. Rules on
// a whole object or list (required, min_rows, max_rows, max_sets) are
// reported but remove nothing. It returns that value with an error
// listing every problem, with paths as Normalize gives them (see
// [CompoundType]). A leaf field's value its type refuses, and any value
// of a type r does not have, is returned as given, with the error.
//
// Both storage drivers use it, so a value that no longer fits its
// blueprint (a set removed, a field's type changed) reads back as the
// same Go types from either.
func (r *FieldTypes) NormalizeStored(f Field, v any) (any, error) {
	// Whatever is stored is held: a set whose type the field no longer
	// defines is kept as decoded, and is no error (see [UnknownSets]).
	r = r.keepingAll().scoped(f.Handle)
	nv, err := r.Normalize(f, v)
	if err == nil {
		return nv, nil
	}
	ct, ok := r.Compound(f.Type)
	if !ok {
		return v, err
	}
	n := normalizer{types: r, stored: true}
	out := n.compound(ct.Shape(), f, v, "", f.Handle)
	if len(n.errs) == 0 {
		// The type's own rules refused the value: keep the error.
		return out, err
	}

	return out, &ValidationError{Errors: n.errs}
}

// normalizer normalises compound values. With stored set it is lenient,
// for values read back from storage (see [FieldTypes.NormalizeStored]):
// it records every problem as usual, but keeps what fails as decoded
// instead of leaving it out.
type normalizer struct {
	types  *FieldTypes
	errs   []FieldError
	stored bool
}

func (n *normalizer) fail(path, rule, message string, params map[string]any) {
	n.errs = append(n.errs, FieldError{Field: path, Rule: rule, Message: message, Params: params})
}

// compound normalises the value v of the compound field f. path is the
// value's path and def the field's definition path.
func (n *normalizer) compound(shape CompoundShape, f Field, v any, path, def string) any {
	if shape == ShapeGroup {
		obj, ok := asObject(v)
		if !ok {
			n.fail(path, "type", "must be "+DescribeCompound(shape, f)+"; got "+got(v), nil)
			return n.kept(v)
		}
		return n.object(f.Fields, obj, path, def, "this group", false)
	}
	size := listLen(v)
	if size < 0 {
		n.fail(path, "type", "must be "+DescribeCompound(shape, f)+"; got "+got(v), nil)
		return n.kept(v)
	}
	noun := "rows"
	if shape == ShapeReplicator {
		noun = "sets"
	}
	if size > MaxListItems {
		n.fail(path, "max_items", fmt.Sprintf("must have at most %d %s; got %d: remove some", MaxListItems, noun, size), map[string]any{"max": int64(MaxListItems)})
		return n.kept(v)
	}
	max, rule, min := listLimits(shape, f)
	items := asList(v)
	if shape == ShapeGrid {
		// Rows left empty are dropped, so they do not count against max_rows,
		// as they do not count towards min_rows.
		for _, item := range items {
			if obj, ok := asObject(item); ok && IsEmpty(obj) {
				size--
			}
		}
	}
	if rule != "" && int64(size) > max {
		n.fail(path, rule, fmt.Sprintf("must have at most %d %s; got %d: remove some", max, noun, size), map[string]any{"max": max})
	}
	out := make([]any, 0, len(items))
	for i, item := range items {
		ip := JoinPath(path, strconv.Itoa(i))
		obj, ok := asObject(item)
		if !ok {
			if shape == ShapeGrid {
				n.fail(ip, "type", "must be a row: an object with the fields "+childList(f.Fields)+"; got "+got(item), nil)
			} else {
				n.fail(ip, "type", fmt.Sprintf(`must be a set: an object whose "type" is one of %s; got %s`, quoteList(setHandles(f)), got(item)), nil)
			}
			if n.stored && item != nil {
				out = append(out, item)
			}
			continue
		}
		if shape == ShapeGrid {
			if IsEmpty(obj) {
				// An empty row is no row: drop it before its fields'
				// rules apply, so a required field cannot refuse it.
				continue
			}
			if row := n.object(f.Fields, obj, ip, def, "this row", false); len(row) > 0 {
				out = append(out, row)
			}
			continue
		}
		if set, ok := n.set(f, obj, ip, def); ok {
			out = append(out, set)
		} else if n.stored {
			out = append(out, item)
		}
	}
	if shape == ShapeGrid && min > 0 && len(out) > 0 && int64(len(out)) < min {
		n.fail(path, "min_rows", fmt.Sprintf("must have at least %d rows that are not empty; got %d", min, len(out)), map[string]any{"min": min})
	}
	if _, strs := v.([]string); strs && n.stored {
		// A list of strings, as decoded: it holds no row or set, so it
		// is kept as it is.
		return v
	}

	return out
}

// set normalises one replicator set of the field at definition path
// fieldDef. It returns false when the set's "type" or "enabled" is wrong.
// A set whose type names no set of the field is returned as it is when
// the normaliser keeps it (see [UnknownSets]).
func (n *normalizer) set(f Field, obj map[string]any, path, fieldDef string) (map[string]any, bool) {
	ok := true
	var def *FieldSet
	tp := JoinPath(path, SetTypeKey)
	switch t := obj[SetTypeKey].(type) {
	case nil:
		n.fail(tp, "required", fmt.Sprintf("is required: name the set, one of %s", quoteList(setHandles(f))), map[string]any{"sets": setHandles(f)})
		ok = false
	case string:
		for i := range f.Sets {
			if f.Sets[i].Handle == t {
				def = &f.Sets[i]
				break
			}
		}
		if def == nil {
			kept, keep, dup := n.types.keepSet(fieldDef, obj)
			if keep {
				return kept, true
			}
			if dup != "" {
				n.fail(tp, "set_copy", dup, map[string]any{"sets": setHandles(f)})
				return nil, false
			}
			n.fail(tp, "set_type", fmt.Sprintf("names no set of this field: use one of %s; got %q (a set of a type the blueprint no longer has is kept only when the stored entry already holds it unchanged)", quoteList(setHandles(f)), t), map[string]any{"sets": setHandles(f)})
			ok = false
		}
	default:
		n.fail(tp, "type", fmt.Sprintf("must be a set handle, one of %s; got %s", quoteList(setHandles(f)), got(t)), map[string]any{"sets": setHandles(f)})
		ok = false
	}
	enabled := true
	switch e := obj[SetEnabledKey].(type) {
	case nil:
	case bool:
		enabled = e
	default:
		n.fail(JoinPath(path, SetEnabledKey), "type", "must be true or false (false hides the set from the site); got "+got(e), nil)
		ok = false
	}
	if !ok {
		return nil, false
	}
	out := n.object(def.Fields, obj, path, JoinPath(fieldDef, def.Handle), fmt.Sprintf("set %q", def.Handle), true)
	out[SetTypeKey] = def.Handle
	if !enabled {
		out[SetEnabledKey] = false
	}

	return out, true
}

// object normalises the values of one object's fields, and reports keys
// the fields do not define. def is the definition path of the object (the
// fields' parent) and inSet allows a set's reserved keys.
func (n *normalizer) object(fields []Field, obj map[string]any, path, def, where string, inSet bool) map[string]any {
	out := make(map[string]any, len(fields)+1)
	for _, c := range fields {
		cp := JoinPath(path, c.Handle)
		v := obj[c.Handle]
		ft, known := n.types.Get(c.Type)
		if !known {
			n.fail(cp, "field_type", fmt.Sprintf("the blueprint uses field type %q, which is not registered; fix the blueprint", c.Type), nil)
			if n.stored && v != nil {
				out[c.Handle] = v
			}
			continue
		}
		if v == nil {
			if c.Required {
				n.fail(cp, "required", "is required: provide "+ft.Describe(c), nil)
			}
			continue
		}
		var nv any
		var err error
		ct, compound := ft.(CompoundType)
		if compound && ct.Shape() == ShapeGroup {
			// An empty group is no value: left out before its fields'
			// rules apply, or refused as a whole when it is required.
			if obj, ok := asObject(v); ok && IsEmpty(obj) {
				if c.Required {
					n.fail(cp, "required", "is required and must not be empty: provide "+ft.Describe(c), nil)
				}
				continue
			}
		}
		if compound {
			nv, err = ct.NormalizeWith(n.types.scoped(JoinPath(def, c.Handle)), c, v)
		} else {
			nv, err = ft.Normalize(c, v)
		}
		if err != nil && n.stored {
			if compound {
				// Leaf by leaf, keeping only what fails as decoded.
				nv, err = n.compound(ct.Shape(), c, v, cp, JoinPath(def, c.Handle)), nil
			} else {
				n.nested(cp, err, false)
				out[c.Handle] = v
				continue
			}
		}
		if err != nil {
			n.nested(cp, err, compound)
			continue
		}
		if lacksValue(nv) && (c.Required || IsEmpty(nv)) {
			if c.Required {
				n.fail(cp, "required", "is required and must not be empty: provide "+ft.Describe(c), nil)
			}
			continue
		}
		out[c.Handle] = nv
	}
	if len(obj) > len(out) {
		for _, k := range n.unknown(fields, obj, path, where, inSet) {
			if n.stored {
				out[k] = obj[k]
			}
		}
	}

	return out
}

// kept returns v when the normalizer keeps what fails, and nil otherwise.
func (n *normalizer) kept(v any) any {
	if n.stored {
		return v
	}

	return nil
}

// unknown reports the keys of obj that fields do not define, sorted, and
// returns them.
func (n *normalizer) unknown(fields []Field, obj map[string]any, path, where string, inSet bool) []string {
	var extra []string
	for k := range obj {
		if inSet && (k == SetTypeKey || k == SetEnabledKey) {
			continue
		}
		defined := false
		for _, c := range fields {
			if c.Handle == k {
				defined = true
				break
			}
		}
		if !defined {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	hs := make([]string, len(fields))
	for i, c := range fields {
		hs[i] = c.Handle
	}
	for _, k := range extra {
		n.fail(JoinPath(path, k), "unknown", fmt.Sprintf("is not a field of %s; remove it or use one of: %s", where, strings.Join(hs, ", ")), nil)
	}

	return extra
}

// nested records a child's error under its path. A compound child's errors
// carry paths relative to the child; a leaf's error is the leaf's.
func (n *normalizer) nested(path string, err error, compound bool) {
	switch e := err.(type) {
	case *ValidationError:
		for _, fe := range e.Errors {
			fe.Field = JoinPath(path, fe.Field)
			n.errs = append(n.errs, fe)
		}
	case *FieldError:
		fe := *e
		fe.Field = path
		if compound {
			fe.Field = JoinPath(path, e.Field)
		}
		n.errs = append(n.errs, fe)
	default:
		n.fail(path, "invalid", err.Error(), nil)
	}
}

// asObject returns v as map[string]any: as is when it is one, else
// converted from any map with string keys.
func asObject(v any) (map[string]any, bool) {
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		if rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.Interface {
			// map[any]any, as some YAML decoders produce.
			out := make(map[string]any, rv.Len())
			it := rv.MapRange()
			for it.Next() {
				k, ok := it.Key().Interface().(string)
				if !ok {
					return nil, false
				}
				out[k] = it.Value().Interface()
			}
			return out, true
		}
		return nil, false
	}
	out := make(map[string]any, rv.Len())
	it := rv.MapRange()
	for it.Next() {
		out[it.Key().String()] = it.Value().Interface()
	}

	return out, true
}

// listLen returns the length of a list value, or -1 when v is not a list.
// It reads no items, so a long list is measured cheaply.
func listLen(v any) int {
	switch x := v.(type) {
	case []any:
		return len(x)
	case []map[string]any:
		return len(x)
	case []string:
		return len(x)
	case nil, string:
		return -1
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return -1
	}

	return rv.Len()
}

// asList returns a list value's items as []any; nil when v is not a list.
// A []any is returned as is.
func asList(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []map[string]any:
		out := make([]any, len(x))
		for i, m := range x {
			out[i] = m
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case nil, string:
		return nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}

	return out
}

// --- schema ---

// CompoundSchema returns a JSON Schema fragment for a compound field of
// the given shape: a group is an object of its fields; a grid an array of
// such objects; a replicator an array whose items are oneOf the set
// schemas, each an object whose "type" is a const of the set's handle,
// with an optional boolean "enabled". Every object lists its required
// fields and allows no other properties; each property has the child's
// title and description as a top-level field's has. A list's maxItems is
// its max_rows or max_sets, and never more than [MaxListItems].
func CompoundSchema(types *FieldTypes, shape CompoundShape, f Field) map[string]any {
	if shape == ShapeGroup {
		return objectSchema(types, f.Fields, nil)
	}
	max, _, min := listLimits(shape, f)
	s := map[string]any{"type": "array", "maxItems": max}
	if min > 0 {
		s["minItems"] = min
	}
	if shape == ShapeGrid {
		s["items"] = objectSchema(types, f.Fields, nil)
		return s
	}
	sets := make([]any, len(f.Sets))
	for i, set := range f.Sets {
		ss := objectSchema(types, set.Fields, &set)
		if set.Display != "" {
			ss["title"] = set.Display
		}
		if d := strings.TrimSpace(set.Instructions); d != "" {
			ss["description"] = d
		}
		sets[i] = ss
	}
	s["items"] = map[string]any{"oneOf": sets}

	return s
}

// objectSchema describes an object holding values for fields; set, when
// not nil, adds a set's "type" and "enabled".
func objectSchema(types *FieldTypes, fields []Field, set *FieldSet) map[string]any {
	props := make(map[string]any, len(fields)+2)
	required := []any{}
	if set != nil {
		props[SetTypeKey] = map[string]any{"const": set.Handle, "description": "The set's handle."}
		props[SetEnabledKey] = map[string]any{"type": "boolean", "description": "false hides the set from the site; leave it out to show it."}
		required = append(required, SetTypeKey)
	}
	for _, c := range fields {
		props[c.Handle] = fieldSchema(types, c)
		if c.Required {
			required = append(required, c.Handle)
		}
	}

	return map[string]any{
		"type":                 "object",
		"properties":           props,
		"required":             required,
		"additionalProperties": false,
	}
}

// fieldSchema is the JSON Schema property for one field, at any depth:
// the type's schema, with the field's display name as its title and, as
// its description, its instructions followed by a sentence saying what a
// valid value looks like.
func fieldSchema(types *FieldTypes, f Field) map[string]any {
	var p map[string]any
	var rule string
	if ft, ok := types.Get(f.Type); ok {
		if ct, ok := ft.(CompoundType); ok {
			p = ct.SchemaWith(types, f)
		} else {
			p = ft.Schema(f)
		}
		rule = "Must be " + ft.Describe(f) + "."
	} else {
		p = map[string]any{}
		rule = fmt.Sprintf("Field type %q is not registered.", f.Type)
	}
	if f.Required {
		// Validation refuses an empty value for a required field.
		switch p["type"] {
		case "string":
			if _, ok := p["minLength"]; !ok {
				p["minLength"] = 1
			}
		case "array":
			if _, ok := p["minItems"]; !ok {
				p["minItems"] = 1
			}
		}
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

	return p
}
