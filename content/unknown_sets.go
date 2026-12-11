package content

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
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
// Each stored set is kept once per save: a save may hold as many sets
// equal to it as the stored entry holds, in the same field, and a copy
// beyond that is a new set, refused with the rule "set_copy". The field is
// the replicator's definition path, so a kept set may move anywhere the
// same replicator is: to another position, or into another row of the
// grid, or another set, that holds that replicator (blocks.image.credits
// .notes in every image's every credit is one field), but never into
// another replicator.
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
	// uses counts the held sets this validation has kept, so each is kept
	// as often as the stored entry holds it; shared by every scoped copy.
	uses *heldUses
	// all keeps every set whose type is a non-empty string, which is what
	// reading stored values does: whatever is stored is held.
	all bool
	// path is the definition path of the compound field being normalised.
	path string
}

// heldUses counts, during one validation or one prune, how many sets equal
// to each held set it has kept, and, for the messages of the copies it
// refuses, how many the data holds.
type heldUses struct {
	mu   sync.Mutex
	used map[*heldSet]int
	// data and fields are what is validated, which found counts in.
	data   map[string]any
	fields []Field
	types  *FieldTypes
	found  map[*heldSet]int
}

func newHeldUses(types *FieldTypes, fields []Field, data map[string]any) *heldUses {
	return &heldUses{used: map[*heldSet]int{}, types: types, fields: fields, data: data}
}

// take keeps one more set equal to g, and reports whether g is held that
// often.
func (u *heldUses) take(g *heldSet) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.used[g] >= g.n {
		return false
	}
	u.used[g]++

	return true
}

// count returns how many sets equal to g, at g's definition path, the
// data being validated holds.
func (u *heldUses) count(h *HeldSets, g *heldSet) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.found == nil {
		u.found = map[*heldSet]int{}
		for _, set := range UnknownSets(u.types, u.fields, u.data) {
			if m := h.match(set.DefinitionPath, set.Value); m != nil {
				u.found[m]++
			}
		}
	}

	return u.found[g]
}

// keeping returns a view of r that keeps the sets held describes, each as
// often as it is held, while validating data against fields.
func (r *FieldTypes) keeping(held *HeldSets, fields []Field, data map[string]any) *FieldTypes {
	if held == nil || r == nil {
		return r
	}

	return &FieldTypes{parent: r.root(), keep: &keepScope{held: held, uses: newHeldUses(r.root(), fields, data)}}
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
// there is one. The set returned is a copy of the stored one. When obj
// equals a held set that this validation has already kept as often as it
// is held, dup says so, for the error.
func (r *FieldTypes) keepSet(def string, obj map[string]any) (kept map[string]any, ok bool, dup string) {
	if r == nil || r.keep == nil {
		return nil, false, ""
	}
	t, isString := obj[SetTypeKey].(string)
	if !isString || t == "" {
		return nil, false, ""
	}
	if r.keep.all {
		return CloneData(obj), true, ""
	}
	if r.keep.held == nil {
		return nil, false, ""
	}
	g := r.keep.held.match(def, obj)
	if g == nil {
		return nil, false, ""
	}
	if r.keep.uses != nil && !r.keep.uses.take(g) {
		found := r.keep.uses.count(r.keep.held, g)
		return nil, false, fmt.Sprintf("is a copy of a set whose type %q the blueprint no longer has: the stored entry holds %s of type %q equal to this one here (in %q); this save has %d. "+
			"Such a set is kept, or moved within its field, as often as the stored entry holds it, never copied: remove the extra copies", t, plural(g.n, "set", "sets"), t, def, found)
	}

	return CloneData(g.value), true, ""
}

// plural writes n and the noun in the form n needs.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}

	return strconv.Itoa(n) + " " + many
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
// or term holds, by the definition path of the replicator that holds them,
// with how many of each it holds. [Blueprint.ValidateKeeping] keeps a set
// of an unknown type that it matches, as often as it is held. The zero
// value and nil hold nothing.
type HeldSets struct {
	byField map[string][]*heldSet
}

// heldSet is one set held, and how many equal sets are held at its
// definition path.
type heldSet struct {
	value map[string]any
	n     int
}

// HeldSetsOf returns the sets of an unknown type that data holds (see
// [UnknownSets]); with several data maps (a global set's own values and
// those they inherit), those of all of them, each as often as the one data
// map that holds it most often holds it, since a save's value of a field
// replaces one of them. It returns nil when there are none.
func HeldSetsOf(types *FieldTypes, fields []Field, data ...map[string]any) *HeldSets {
	var h *HeldSets
	for _, d := range data {
		own := &HeldSets{byField: map[string][]*heldSet{}}
		for _, u := range UnknownSets(types, fields, d) {
			own.add(u.DefinitionPath, u.Value, 1)
		}
		for def, sets := range own.byField {
			if h == nil {
				h = &HeldSets{byField: map[string][]*heldSet{}}
			}
			for _, g := range sets {
				if same := h.match(def, g.value); same != nil {
					same.n = max(same.n, g.n)
					continue
				}
				h.byField[def] = append(h.byField[def], &heldSet{value: g.value, n: g.n})
			}
		}
	}

	return h
}

// add counts n more sets equal to set at definition path def.
func (h *HeldSets) add(def string, set map[string]any, n int) {
	if g := h.match(def, set); g != nil {
		g.n += n
		return
	}
	h.byField[def] = append(h.byField[def], &heldSet{value: set, n: n})
}

// Match returns the stored set that set equals, among the sets of the
// replicator at definition path def, and whether there is one. Equality
// is that of [SameData]: every key and value, with times and numbers
// compared in the plain form a revision stores, so a set read from JSON
// equals the one read from the store, and a number equals the same number
// written another way (1.50 and 1.5). A string that reads as a date or a
// time (2024-05-01, or RFC 3339) equals another naming the same instant,
// and a time.Time, so a revision taken while the set's type was still in
// the blueprint, which holds its dates in plain form, matches the set as
// the store keeps it now (see [KeptNumber]). Sets of another type never
// match. Match says whether a set is held at all; how often a save may
// hold it is [HeldSets.Count].
func (h *HeldSets) Match(def string, set map[string]any) (map[string]any, bool) {
	g := h.match(def, set)
	if g == nil {
		return nil, false
	}

	return g.value, true
}

// Count returns how many sets equal to set (as [HeldSets.Match] compares
// them) are held at definition path def: how many a save may hold there.
func (h *HeldSets) Count(def string, set map[string]any) int {
	if g := h.match(def, set); g != nil {
		return g.n
	}

	return 0
}

// match returns the held set that set equals at def, or nil.
func (h *HeldSets) match(def string, set map[string]any) *heldSet {
	if h == nil {
		return nil
	}
	var plain map[string]any
	for _, held := range h.byField[def] {
		if held.value[SetTypeKey] != set[SetTypeKey] {
			continue
		}
		if plain == nil {
			plain = datesAsTimes(PlainData(numbersAsNumbers(set).(map[string]any))).(map[string]any)
		}
		if SameData(datesAsTimes(PlainData(held.value)).(map[string]any), plain) {
			return held
		}
	}

	return nil
}

// datesAsTimes returns v, in plain form, with every string that reads as
// a date or a time written as a time in plain form (RFC 3339 in UTC, to
// the second), at any depth.
func datesAsTimes(v any) any {
	switch x := v.(type) {
	case string:
		if t, ok := readsAsTime(x); ok {
			return t.Format(time.RFC3339)
		}
	case []string:
		out := make([]string, len(x))
		for i, s := range x {
			out[i] = datesAsTimes(s).(string)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = datesAsTimes(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = datesAsTimes(item)
		}
		return out
	}

	return v
}

// readsAsTime parses s as a date (2024-05-01) or a time (RFC 3339, or
// without a zone, in UTC), in UTC to the second.
func readsAsTime(s string) (time.Time, bool) {
	if len(s) < len("2006-01-02") || s[4] != '-' {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Truncate(time.Second), true
		}
	}

	return time.Time{}, false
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
	return h.match(def, set) != nil
}

// Len returns how many sets h holds, counting equal sets at one definition
// path as often as they are held.
func (h *HeldSets) Len() int {
	if h == nil {
		return 0
	}
	n := 0
	for _, sets := range h.byField {
		for _, g := range sets {
			n += g.n
		}
	}

	return n
}

// Values inside a set kept as stored.
//
// A set whose type its field no longer has cannot be read through the
// blueprint, so both storage drivers read its values as they are written,
// without guessing their kinds, and keep them so: a string is a string,
// even when it looks like a date (2024-05-01 stays that text, not a
// time.Time); true and false are bools; null is nil; a map is a
// map[string]any with its keys as written; a list is a []string when every
// item is a string (and when it is empty), and otherwise a []any; and a
// number is what [KeptNumber] makes of its text. These values survive JSON
// (the control panel sends a kept set back as it got it) and compare with
// what JSON makes of them as [HeldSets.Match] says.

// KeptNumber returns the Go value of a number written as text inside a set
// kept as stored (see [UnknownSets]), and whether text is a number JSON
// can hold. It is an int64 when text is how Go writes that int64 (90,
// -4); a float64 when text is how encoding/json writes that float64 (1.5,
// 0.25, 1e+21); and otherwise a json.Number holding text exactly as
// written (1.50, 1.0, 1e3, -0, 12345678901234567890), so writing it back
// writes the same text. Both storage drivers read a kept set's numbers
// with it, so they return the same Go values for the same text.
func KeptNumber(text string) (any, bool) {
	if text == "" || strings.TrimSpace(text) != text || !(text[0] == '-' || text[0] >= '0' && text[0] <= '9') || !json.Valid([]byte(text)) {
		return nil, false
	}
	if i, err := strconv.ParseInt(text, 10, 64); err == nil && strconv.FormatInt(i, 10) == text {
		return i, true
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil && !math.IsInf(f, 0) && strings.ContainsAny(text, ".eE") {
		if b, err := json.Marshal(f); err == nil && string(b) == text {
			return f, true
		}
	}

	return json.Number(text), true
}

// KeepStoredSets replaces, in v, the value of field f as a storage driver
// decoded it before normalising it, each set whose type no set of its
// replicator has (see [UnknownSets]) with what stored returns for it, when
// it returns true: the set read as it is written, in the form described
// above. The UnknownSet's Path starts with f's handle. It changes v in
// place, and returns it. types may be nil.
func KeepStoredSets(types *FieldTypes, f Field, v any, stored func(u UnknownSet) (map[string]any, bool)) any {
	for _, u := range UnknownSets(types, []Field{f}, map[string]any{f.Handle: v}) {
		set, ok := stored(u)
		if !ok {
			continue
		}
		replaceAt(v, SplitPath(u.Path)[1:], set)
	}

	return v
}

// replaceAt puts value at the path segs below v, which holds maps and
// lists as decoded; it does nothing where the path does not lead.
func replaceAt(v any, segs []string, value any) {
	for i, s := range segs {
		last := i == len(segs)-1
		switch x := v.(type) {
		case map[string]any:
			if last {
				if _, ok := x[s]; ok {
					x[s] = value
				}
				return
			}
			v = x[s]
		case []any:
			idx, ok := PathIndex(s)
			if !ok || idx >= len(x) {
				return
			}
			if last {
				x[idx] = value
				return
			}
			v = x[idx]
		default:
			return
		}
	}
}
