package skriveri

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/caskstack/skriveri/content"
)

// orderedJSON is a JSON object whose keys keep a meaningful order. A Go
// map has none: encoding/json/v2, which web.JSON uses, writes a map's keys
// in a different order each time, and encoding/json sorts them
// alphabetically. A revision's old and new values are presented as
// orderedJSONs so a client lists a group's fields, a row's cells, and a
// set's parts as the blueprint does (see [orderedValue]).
type orderedJSON struct {
	keys []string
	vals []any
}

func (o *orderedJSON) add(key string, v any) {
	o.keys = append(o.keys, key)
	o.vals = append(o.vals, v)
}

// MarshalJSON writes the object with its keys in order.
func (o orderedJSON) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(o.vals[i])
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')

	return buf.Bytes(), nil
}

// orderedValue presents the value v of field f with every object in a
// stable, meaningful order: a group's fields in the blueprint's order, a
// grid row's likewise, a set's "type" first, then "enabled", then its
// fields in order; keys the blueprint does not define follow, sorted.
func orderedValue(types *content.FieldTypes, f content.Field, v any) any {
	shape, compound := compoundShape(types, f)
	if !compound {
		return sortedValue(v)
	}
	switch shape {
	case content.ShapeGroup:
		if m, ok := v.(map[string]any); ok {
			return orderedRow(types, f.Fields, false, m)
		}
	case content.ShapeGrid:
		return orderedList(v, func(m map[string]any) any { return orderedRow(types, f.Fields, false, m) })
	case content.ShapeReplicator:
		return orderedList(v, func(m map[string]any) any {
			return orderedItem(types, f, m)
		})
	}

	return sortedValue(v)
}

// orderedItem presents a row of a grid or a set of a replicator whose
// fields are fields, as orderedValue does. For a set, pass the list's
// field so the set's own fields are found; for a row, a field whose
// Sets are empty.
func orderedItem(types *content.FieldTypes, list content.Field, v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return sortedValue(v)
	}
	if len(list.Sets) == 0 {
		return orderedRow(types, list.Fields, false, m)
	}
	t, _ := m[content.SetTypeKey].(string)
	for _, s := range list.Sets {
		if s.Handle == t {
			return orderedRow(types, s.Fields, true, m)
		}
	}

	return orderedRow(types, nil, true, m)
}

// orderedRow presents an object whose fields are given: a set's type and
// enabled first when set is true, the fields in order, then any other keys
// sorted.
func orderedRow(types *content.FieldTypes, fields []content.Field, set bool, m map[string]any) orderedJSON {
	var out orderedJSON
	done := map[string]bool{}
	take := func(key string, v any) {
		out.add(key, v)
		done[key] = true
	}
	if set {
		for _, k := range []string{content.SetTypeKey, content.SetEnabledKey} {
			if v, ok := m[k]; ok {
				take(k, sortedValue(v))
			}
		}
	}
	for _, f := range fields {
		if v, ok := m[f.Handle]; ok && !done[f.Handle] {
			take(f.Handle, orderedValue(types, f, v))
		}
	}
	rest := make([]string, 0, len(m))
	for k := range m {
		if !done[k] {
			rest = append(rest, k)
		}
	}
	slices.Sort(rest)
	for _, k := range rest {
		take(k, sortedValue(m[k]))
	}

	return out
}

func orderedList(v any, row func(map[string]any) any) any {
	switch list := v.(type) {
	case []any:
		out := make([]any, len(list))
		for i, item := range list {
			if m, ok := item.(map[string]any); ok {
				out[i] = row(m)
			} else {
				out[i] = sortedValue(item)
			}
		}
		return out
	case []map[string]any:
		out := make([]any, len(list))
		for i, m := range list {
			out[i] = row(m)
		}
		return out
	}

	return sortedValue(v)
}

// sortedValue presents a value the blueprint says nothing about: every
// object in it with its keys sorted.
func sortedValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return orderedRow(nil, nil, false, x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = sortedValue(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = sortedValue(item)
		}
		return out
	}

	return v
}
