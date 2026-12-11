package content

import (
	"errors"
	"maps"
	"reflect"
	"sort"
	"strconv"
)

// Walking field definitions and stored values at every depth. Everything
// that looks inside compound values (references, options, rendering,
// diffs) uses these walkers rather than its own recursion.

// SkipChildren, returned by a [WalkFields] callback, skips the children of
// the field it was called for and carries on with the next field.
var SkipChildren = errors.New("skriveri: skip this field's children")

// FieldNode is one field definition a [WalkFields] walk visits.
type FieldNode struct {
	// Field is the field's definition.
	Field Field
	// Path is the field's definition path, such as "blocks.image.caption"
	// (see [DefinitionPath]).
	Path string
	// Set is the handle of the replicator set the field is directly in,
	// or "" when it is not in a set.
	Set string
	// Parents are the compound fields the field is inside, outermost
	// first; empty for a top-level field. The walk reuses no slice, so a
	// callback may keep it.
	Parents []Field
}

// WalkFields calls fn for each field definition in fields at every depth,
// in definition order, a compound field before its children (a group's or
// grid's fields, then each of a replicator's sets' fields in turn). It
// follows [Field.Fields] and [Field.Sets] as written, whatever the type.
// If fn returns [SkipChildren], the field's children are skipped; any
// other error stops the walk and is returned.
func WalkFields(fields []Field, fn func(FieldNode) error) error {
	return walkFields(fields, "", "", nil, fn)
}

func walkFields(fields []Field, parent, set string, parents []Field, fn func(FieldNode) error) error {
	for _, f := range fields {
		path := JoinPath(parent, f.Handle)
		err := fn(FieldNode{Field: f, Path: path, Set: set, Parents: parents})
		if errors.Is(err, SkipChildren) {
			continue
		}
		if err != nil {
			return err
		}
		if !f.Nests() {
			continue
		}
		inner := append(parents[:len(parents):len(parents)], f)
		if err := walkFields(f.Fields, path, "", inner, fn); err != nil {
			return err
		}
		for _, s := range f.Sets {
			if err := walkFields(s.Fields, JoinPath(path, s.Handle), s.Handle, inner, fn); err != nil {
				return err
			}
		}
	}

	return nil
}

// NestsType reports whether fields has a field of the named type inside a
// compound field, at any depth. The service layer uses it to choose
// between a query on a top-level field and a scan of the values (see
// [FindValues]).
func NestsType(fields []Field, typeName string) bool {
	found := errors.New("found")
	err := WalkFields(fields, func(n FieldNode) error {
		if len(n.Parents) > 0 && n.Field.Type == typeName {
			return found
		}
		return nil
	})

	return err == found
}

// ValueNode is one stored value a [WalkValues] walk visits.
type ValueNode struct {
	// Field is the definition of the field the value is for.
	Field Field
	// DefinitionPath is the field's definition path, such as
	// "blocks.image.caption".
	DefinitionPath string
	// Path is the value's path, such as "blocks.2.caption".
	Path string
	// Value is the stored value, never nil.
	Value any
	// Compound is true when the field is a compound field: the walk
	// visits it before its children (if its value has the shape its type
	// expects).
	Compound bool
	// Set is the handle of the replicator set the value is directly in,
	// or "" when it is not in a set.
	Set string
	// Disabled is true when the value is inside a replicator set that is
	// hidden from the site ("enabled": false), directly or at any depth
	// below it. The public site leaves such values out; the control
	// panel, problems, and renaming or deleting what they reference do
	// not.
	Disabled bool
	// Parents are the compound fields the value is inside, outermost
	// first. The walk reuses no slice, so a callback may keep it.
	Parents []Field
}

// ValueVisitor is called for each value a [WalkValues] walk visits. It
// returns replace true to put replacement in the value's place, or to
// remove the value when replacement is nil. A compound value that is
// replaced is not walked into.
type ValueVisitor func(n ValueNode) (replacement any, replace bool)

// WalkValues calls fn for every non-nil value in data that fields define,
// at every depth: each field's value in definition order, a compound
// value before its children, a list's items in order. types gives each
// field's shape (see [CompoundType]); without it (nil, or a type it does
// not have), a field with "sets" is walked as a replicator and one with
// "fields" as a grid when its value is a list and as a group otherwise.
//
// It never modifies data. It returns data itself when fn replaced
// nothing, and otherwise a copy holding the replacements, which shares
// every map and list that holds no replacement with data. Values must be
// in a shape [NormalizeCompound] accepts to be walked into: a value of
// the wrong kind is visited but not walked into, and rows that are not
// objects, sets of a type the field does not have, and keys the fields
// do not define are skipped. It never panics on stored data.
func WalkValues(types *FieldTypes, fields []Field, data map[string]any, fn ValueVisitor) map[string]any {
	w := valueWalker{types: types, fn: fn}
	out, _ := w.object(fields, data, "", "", "", false, nil)

	return out
}

type valueWalker struct {
	types *FieldTypes
	fn    ValueVisitor
}

func (w valueWalker) object(fields []Field, obj map[string]any, defPath, path, set string, disabled bool, parents []Field) (map[string]any, bool) {
	out, changed := obj, false
	for _, f := range fields {
		v, ok := obj[f.Handle]
		if !ok || v == nil {
			continue
		}
		dp, p := JoinPath(defPath, f.Handle), JoinPath(path, f.Handle)
		shape, compound := shapeOf(w.types, f, v)
		nv, replace := w.fn(ValueNode{Field: f, DefinitionPath: dp, Path: p, Value: v, Compound: compound, Set: set, Disabled: disabled, Parents: parents})
		if !replace && compound {
			nv, replace = w.compound(shape, f, v, dp, p, disabled, append(parents[:len(parents):len(parents)], f))
		}
		if !replace {
			continue
		}
		if !changed {
			out, changed = maps.Clone(obj), true
		}
		if nv == nil {
			delete(out, f.Handle)
		} else {
			out[f.Handle] = nv
		}
	}

	return out, changed
}

// compound walks a compound value's children and returns the value with
// their replacements, and whether there were any. disabled is true inside
// a disabled set.
func (w valueWalker) compound(shape CompoundShape, f Field, v any, defPath, path string, disabled bool, parents []Field) (any, bool) {
	if shape == ShapeGroup {
		obj, ok := asObject(v)
		if !ok {
			return nil, false
		}
		return w.object(f.Fields, obj, defPath, path, "", disabled, parents)
	}
	row := func(i int, item any) (map[string]any, bool) {
		obj, ok := asObject(item)
		if !ok {
			return nil, false
		}
		p := JoinPath(path, strconv.Itoa(i))
		if shape == ShapeGrid {
			return w.object(f.Fields, obj, defPath, p, "", disabled, parents)
		}
		t, _ := obj[SetTypeKey].(string)
		s, ok := setIn(f.Sets, t)
		if !ok {
			return nil, false
		}
		off := disabled || obj[SetEnabledKey] == false
		return w.object(s.Fields, obj, JoinPath(defPath, s.Handle), p, s.Handle, off, parents)
	}
	switch list := v.(type) {
	case []map[string]any:
		var out []map[string]any
		for i, item := range list {
			if nr, ok := row(i, item); ok {
				if out == nil {
					out = append([]map[string]any(nil), list...)
				}
				out[i] = nr
			}
		}
		return out, out != nil
	case []string:
		return nil, false
	}
	items := asList(v)
	var out []any
	for i, item := range items {
		if nr, ok := row(i, item); ok {
			if out == nil {
				out = append([]any(nil), items...)
			}
			out[i] = nr
		}
	}

	return out, out != nil
}

// FindValues returns every non-nil value in data whose field match
// accepts, at every depth, in the order [WalkValues] visits them: for
// example every terms value of one taxonomy, every assets value, or every
// form value, each with its paths. A compound value is matched as any
// other.
func FindValues(types *FieldTypes, fields []Field, data map[string]any, match func(Field) bool) []ValueNode {
	var out []ValueNode
	WalkValues(types, fields, data, func(n ValueNode) (any, bool) {
		if match(n.Field) {
			out = append(out, n)
		}
		return nil, false
	})

	return out
}

// PruneData returns data without the values fields no longer define, at
// every depth, and the value paths of what it left out: keys of data, of
// a group, of a grid's row, or of a set that the fields do not define
// (such as "summary" or "cast.1.since"), and replicator sets whose "type"
// names a set the field no longer has (such as "blocks.0"). A set's
// "type" and "enabled" are kept, and so is a set with no "type" or one
// that is not a string, and a value of the wrong kind, which validation
// reports. The paths are those of data: for each object, its keys sorted,
// then its children in the order [WalkValues] visits them.
//
// It never modifies data: it returns data itself when nothing is left
// out, and otherwise a copy that shares what it did not change. Restoring
// a revision uses it, so a snapshot taken before a field or set was
// removed from the blueprint can still be restored; an ordinary save
// refuses values the blueprint does not define.
func PruneData(types *FieldTypes, fields []Field, data map[string]any) (map[string]any, []string) {
	return PruneDataKeeping(types, fields, data, nil)
}

// PruneDataKeeping prunes data as [PruneData] does, except that a
// replicator set whose type the field no longer has stays, as it is, when
// held holds it (see [HeldSets]): restoring a revision keeps a set of an
// unknown type that the current version still holds, as often as it holds
// it, and drops the others and the copies beyond that, as a save would
// refuse them. With nil held it is PruneData.
func PruneDataKeeping(types *FieldTypes, fields []Field, data map[string]any, held *HeldSets) (map[string]any, []string) {
	p := pruner{types: types, held: held, uses: newHeldUses(types, fields, data)}
	out, _ := p.object(fields, data, "", "", false)

	return out, p.dropped
}

type pruner struct {
	types   *FieldTypes
	held    *HeldSets
	uses    *heldUses
	dropped []string
}

// object prunes one object: the keys fields do not define (but a set's
// reserved keys when inSet), then, with the walker, its compound values.
// def is the object's definition path.
func (p *pruner) object(fields []Field, obj map[string]any, path, def string, inSet bool) (map[string]any, bool) {
	out, changed := obj, false
	var extra []string
	for k := range obj {
		if inSet && (k == SetTypeKey || k == SetEnabledKey) {
			continue
		}
		if _, ok := fieldIn(fields, k); !ok {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		out, changed = maps.Clone(obj), true
		for _, k := range extra {
			delete(out, k)
			p.dropped = append(p.dropped, JoinPath(path, k))
		}
	}
	pruned := WalkValues(p.types, fields, out, func(n ValueNode) (any, bool) {
		if !n.Compound || len(n.Parents) > 0 {
			return nil, false
		}
		return p.compound(n.Field, n.Value, JoinPath(path, n.Path), JoinPath(def, n.DefinitionPath))
	})

	return pruned, changed || !sameMap(pruned, out)
}

// compound prunes a compound value's items or fields, and reports whether
// it changed.
func (p *pruner) compound(f Field, v any, path, def string) (any, bool) {
	shape, _ := shapeOf(p.types, f, v)
	if shape == ShapeGroup {
		obj, ok := asObject(v)
		if !ok {
			return nil, false
		}
		return p.object(f.Fields, obj, path, def, false)
	}
	if listLen(v) <= 0 {
		return nil, false
	}
	items := asList(v)
	out := make([]any, 0, len(items))
	changed := false
	for i, item := range items {
		obj, ok := asObject(item)
		if !ok {
			out = append(out, item)
			continue
		}
		ip := JoinPath(path, strconv.Itoa(i))
		fields, inSet, itemDef := f.Fields, false, def
		if shape == ShapeReplicator {
			t, isString := obj[SetTypeKey].(string)
			s, known := setIn(f.Sets, t)
			if g := p.held.match(def, obj); isString && !known && t != "" && g != nil && p.uses.take(g) {
				out = append(out, item)
				continue
			}
			if isString && !known {
				p.dropped = append(p.dropped, ip)
				changed = true
				continue
			}
			if !known {
				out = append(out, item)
				continue
			}
			fields, inSet, itemDef = s.Fields, true, JoinPath(def, s.Handle)
		}
		row, rowChanged := p.object(fields, obj, ip, itemDef, inSet)
		if rowChanged {
			changed = true
			out = append(out, row)
		} else {
			out = append(out, item)
		}
	}
	if !changed {
		return nil, false
	}

	return out, true
}

// sameMap reports whether a and b are the same map.
func sameMap(a, b map[string]any) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

// ValueAt returns the value at a value path in data, such as
// "blocks.2.caption", and whether there is one that is not nil. It needs
// no blueprint: a segment indexes a map by key and a list by position.
func ValueAt(data map[string]any, path string) (any, bool) {
	segs := SplitPath(path)
	if len(segs) == 0 {
		return nil, false
	}
	v, ok := data[segs[0]]
	if !ok || v == nil {
		return nil, false
	}

	return valueBelow(v, segs[1:])
}

// valueBelow follows segments down from v.
func valueBelow(v any, segs []string) (any, bool) {
	for _, s := range segs {
		if obj, ok := v.(map[string]any); ok {
			v = obj[s]
		} else if idx, ok := PathIndex(s); ok && listLen(v) > idx {
			switch list := v.(type) {
			case []any:
				v = list[idx]
			case []map[string]any:
				v = list[idx]
			case []string:
				v = list[idx]
			default:
				v = asList(v)[idx]
			}
		} else if obj, ok := asObject(v); ok {
			v = obj[s]
		} else {
			return nil, false
		}
		if v == nil {
			return nil, false
		}
	}

	return v, true
}

// ValueAt returns the value at a value path (see [ValueAt]), and whether
// it is present. Its first segment may also be a built-in attribute, as
// for [Entry.Value].
func (e *Entry) ValueAt(path string) (any, bool) {
	segs := SplitPath(path)
	if len(segs) == 0 {
		return nil, false
	}
	v, ok := e.Value(segs[0])
	if !ok {
		return nil, false
	}

	return valueBelow(v, segs[1:])
}
