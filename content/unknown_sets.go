package content

import (
	"encoding/json"
	"math"
	"strconv"
)

// Replicator sets whose type has left the blueprint.
//
// A developer who removes or renames a set of a replicator leaves sets of
// the old type in stored entries. Refusing every later save of such an
// entry until an editor deletes the set would make a blueprint mistake
// cost content, so a save keeps a set of an unknown type when the stored
// entry already holds it unchanged. Anything else with an unknown type, a
// new set, or one that differs from every such set in the stored entry,
// is still refused with the "set_type" rule: that is what catches a typo
// an editor or an agent introduces.
//
// A kept set is never rendered on the public site and never counts as an
// error. The control panel shows it read-only (see [UnknownSets]).

// keepScope tells the normaliser which sets of an unknown type to keep.
// It rides on a view of the [FieldTypes] registry, so it reaches a
// compound type's NormalizeWith without changing that interface and
// without global state.
type keepScope struct {
	// held is what the stored entry holds; nil keeps nothing.
	held *HeldSets
	// all keeps every set whose type is a non-empty string, which is what
	// reading stored values does: whatever is stored is held.
	all bool
	// path is the definition path of the compound field being normalised.
	path string
}

// keeping returns a view of r that keeps the sets held describes.
func (r *FieldTypes) keeping(held *HeldSets) *FieldTypes {
	if held == nil || r == nil {
		return r
	}

	return &FieldTypes{parent: r.root(), keep: &keepScope{held: held}}
}

// keepingAll returns a view of r that keeps every set of an unknown type.
func (r *FieldTypes) keepingAll() *FieldTypes {
	return &FieldTypes{parent: r.root(), keep: &keepScope{all: true}}
}

// root returns the registry itself, whether r is one or a view of one.
func (r *FieldTypes) root() *FieldTypes {
	if r.parent != nil {
		return r.parent
	}

	return r
}

// scoped returns r for the compound field at the definition path, or r
// itself when it keeps nothing.
func (r *FieldTypes) scoped(path string) *FieldTypes {
	if r == nil || r.keep == nil {
		return r
	}
	k := *r.keep
	k.path = path

	return &FieldTypes{parent: r.parent, keep: &k}
}

// scopePath is the definition path of the field a view was scoped to.
func (r *FieldTypes) scopePath() string {
	if r == nil || r.keep == nil {
		return ""
	}

	return r.keep.path
}

// keepSet returns the set to keep in place of obj, a set of the replicator
// at definition path def whose type no set of the field has, and whether
// there is one. The set returned is a copy of the stored one.
func (r *FieldTypes) keepSet(def string, obj map[string]any) (map[string]any, bool) {
	if r == nil || r.keep == nil {
		return nil, false
	}
	if t, ok := obj[SetTypeKey].(string); !ok || t == "" {
		return nil, false
	}
	if r.keep.all {
		return CloneData(obj), true
	}
	if r.keep.held == nil {
		return nil, false
	}
	held, ok := r.keep.held.Match(def, obj)
	if !ok {
		return nil, false
	}

	return CloneData(held), true
}

// UnknownSet is a replicator set whose "type" names no set of its field.
type UnknownSet struct {
	// Path is the set's value path, such as "blocks.2".
	Path string
	// DefinitionPath is its field's definition path, such as "blocks".
	DefinitionPath string
	// Type is the set's type, a non-empty string.
	Type string
	// Value is the set as stored, with its "type" and every other key.
	Value map[string]any
}

// UnknownSets returns the sets in data, at every depth, whose "type" is a
// non-empty string that names no set of the replicator they are in (the
// blueprint dropped or renamed it), in the order [WalkValues] visits
// them. A set with a missing, empty, or non-string type is not one: it is
// broken, and a save refuses it. types may be nil. It does not modify
// data.
func UnknownSets(types *FieldTypes, fields []Field, data map[string]any) []UnknownSet {
	var out []UnknownSet
	WalkValues(types, fields, data, func(n ValueNode) (any, bool) {
		if !n.Compound {
			return nil, false
		}
		if shape, _ := shapeOf(types, n.Field, n.Value); shape != ShapeReplicator {
			return nil, false
		}
		if listLen(n.Value) <= 0 || listLen(n.Value) > MaxListItems {
			return nil, false
		}
		for i, item := range asList(n.Value) {
			obj, ok := asObject(item)
			if !ok {
				continue
			}
			t, ok := obj[SetTypeKey].(string)
			if !ok || t == "" {
				continue
			}
			if _, known := setIn(n.Field.Sets, t); known {
				continue
			}
			out = append(out, UnknownSet{
				Path:           JoinPath(n.Path, strconv.Itoa(i)),
				DefinitionPath: n.DefinitionPath,
				Type:           t,
				Value:          obj,
			})
		}
		return nil, false
	})

	return out
}

// HeldSets is the sets of an unknown type that a stored entry, global set,
// or term holds, by the definition path of the replicator that holds them.
// [Blueprint.ValidateKeeping] keeps a set of an unknown type that it
// matches. The zero value and nil hold nothing.
type HeldSets struct {
	byField map[string][]map[string]any
}

// HeldSetsOf returns the sets of an unknown type that data holds (see
// [UnknownSets]); with several data maps, those of all of them. It
// returns nil when there are none.
func HeldSetsOf(types *FieldTypes, fields []Field, data ...map[string]any) *HeldSets {
	var h *HeldSets
	for _, d := range data {
		for _, u := range UnknownSets(types, fields, d) {
			if h == nil {
				h = &HeldSets{byField: map[string][]map[string]any{}}
			}
			h.byField[u.DefinitionPath] = append(h.byField[u.DefinitionPath], u.Value)
		}
	}

	return h
}

// Match returns the stored set that set equals, among the sets of the
// replicator at definition path def, and whether there is one. Equality
// is that of [SameData]: every key and value, with times and numbers
// compared in the plain form a revision stores, so a set read from JSON
// equals the one read from the store. Sets of another type never match.
func (h *HeldSets) Match(def string, set map[string]any) (map[string]any, bool) {
	if h == nil {
		return nil, false
	}
	var plain map[string]any
	for _, held := range h.byField[def] {
		if held[SetTypeKey] != set[SetTypeKey] {
			continue
		}
		if plain == nil {
			plain = numbersAsNumbers(set).(map[string]any)
		}
		if SameData(held, plain) {
			return held, true
		}
	}

	return nil, false
}

// numbersAsNumbers returns v with every json.Number in it, at any depth,
// as the int64 or float64 it holds, as a request body decoded with
// UseNumber has them, so they compare with the numbers a store returns.
// It copies the maps and lists it changes.
func numbersAsNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil && !math.IsInf(f, 0) {
			return f
		}
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = numbersAsNumbers(item)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = numbersAsNumbers(item)
		}
		return out
	}

	return v
}

// Holds reports whether [HeldSets.Match] finds a set.
func (h *HeldSets) Holds(def string, set map[string]any) bool {
	_, ok := h.Match(def, set)

	return ok
}

// Len returns how many sets h holds.
func (h *HeldSets) Len() int {
	if h == nil {
		return 0
	}
	n := 0
	for _, sets := range h.byField {
		n += len(sets)
	}

	return n
}
