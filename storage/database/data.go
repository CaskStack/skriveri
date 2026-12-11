package database

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
)

// encodeData writes an entry's data as the JSON stored in the data column.
// Times are written in UTC, truncated to the second, as RFC 3339 strings,
// as the flat-file driver writes them; nil data is an empty object. Map
// keys come out sorted, so equal data always encodes to equal bytes.
func encodeData(data map[string]any) (string, error) {
	if data == nil {
		return "{}", nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(prepare(data)); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// prepare returns a copy of v with every time.Time in UTC truncated to the
// second, at every depth, so the encoding does not depend on a time's
// location. Lists of objects ([]map[string]any, as a Go caller may give a
// grid or replicator value) and other maps and lists that can hold times
// are walked too.
func prepare(v any) any {
	switch x := v.(type) {
	case nil, string, bool, int64, float64, json.Number, []string:
		return v
	case time.Time:
		return x.UTC().Truncate(time.Second)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = prepare(item)
		}
		return out
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = prepare(item)
		}
		return out
	case []map[string]any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = prepare(item)
		}
		return out
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		if (rv.Kind() == reflect.Slice && rv.IsNil()) || !mayHoldTime(rv.Type().Elem()) {
			return v
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = prepare(rv.Index(i).Interface())
		}
		return out
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String || rv.IsNil() || !mayHoldTime(rv.Type().Elem()) {
			return v
		}
		out := make(map[string]any, rv.Len())
		it := rv.MapRange()
		for it.Next() {
			out[it.Key().String()] = prepare(it.Value().Interface())
		}
		return out
	}
	return v
}

// mayHoldTime reports whether a value of type t can be or hold a
// time.Time that prepare must convert.
func mayHoldTime(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Interface, reflect.Map, reflect.Slice, reflect.Array:
		return true
	case reflect.Struct:
		return t == reflect.TypeFor[time.Time]()
	}
	return false
}

// decodeData reads the data column generically: see genericValue.
func decodeData(raw string) (map[string]any, error) {
	m, err := decodeJSON(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = genericValue(v)
	}
	return out, nil
}

// decodeJSON reads a JSON object as encoding/json does, with every number
// a json.Number holding its text.
func decodeJSON(raw string) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("unexpected data after the JSON object")
	}
	return m, nil
}

// sameStored reports whether the stored JSON of a data column holds the
// data that encodes as data. Both are decoded and encoded again, so a
// number's text, which a set kept as stored keeps (see keptValue) but
// PostgreSQL's jsonb and MySQL's JSON rewrite (1e3 as 1000, 1.50 as 1.5),
// does not count: only its value does.
func sameStored(stored, data string) bool {
	a, err := decodeData(stored)
	if err != nil {
		return false
	}
	b, err := decodeData(data)
	if err != nil {
		return false
	}
	ea, err := encodeData(a)
	if err != nil {
		return false
	}
	eb, err := encodeData(b)
	return err == nil && ea == eb
}

// keptValue converts a value inside a replicator set whose type its field
// no longer has, decoded with json.Number, to the form content.KeepStoredSets
// describes, as the flat-file driver reads the same set from YAML: a number
// is what content.KeptNumber makes of its text, a list of strings (and an
// empty list) a []string, and strings, even those that look like dates,
// stay strings.
func keptValue(v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, ok := content.KeptNumber(x.String()); ok {
			return n
		}
		return genericValue(x)
	case []any:
		out := make([]any, len(x))
		strs := make([]string, 0, len(x))
		for i, item := range x {
			out[i] = keptValue(item)
			if s, ok := item.(string); ok {
				strs = append(strs, s)
			}
		}
		if len(strs) == len(x) {
			return strs
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = keptValue(item)
		}
		return out
	}
	return v
}

// genericValue converts decoded JSON to Skriveri's normalised Go types
// where the JSON says which one is meant: a number written without a
// fraction or exponent that fits int64 becomes int64, any other number
// float64; a list whose items are all strings (including an empty list)
// becomes []string, any other list []any; objects become map[string]any.
// Strings stay strings, even when they look like dates.
func genericValue(v any) any {
	switch x := v.(type) {
	case json.Number:
		s := x.String()
		if !strings.ContainsAny(s, ".eE") {
			if i, err := x.Int64(); err == nil {
				return i
			}
		}
		f, err := x.Float64()
		if err != nil || math.IsInf(f, 0) {
			return s
		}
		return f
	case []any:
		strs := make([]string, 0, len(x))
		out := make([]any, len(x))
		allStrings := true
		for i, item := range x {
			out[i] = genericValue(item)
			if s, ok := item.(string); ok {
				strs = append(strs, s)
			} else {
				allStrings = false
			}
		}
		if allStrings {
			return strs
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = genericValue(item)
		}
		return out
	}
	return v
}

// normalise passes the values of the blueprint's fields through their
// field types, so they come back with the types the field type gives them
// (a date field's string becomes a time.Time). A value its field type
// refuses, for example after the blueprint changed, is kept as decoded, as
// the flat-file driver keeps it; in a compound value only the values that
// fail are (see content.FieldTypes.NormalizeStored). A replicator set
// whose type its field no longer has is read again from raw, the stored
// JSON data was decoded from, with its values as they are written (see
// keptValue), as the flat-file driver reads one.
func normalise(data map[string]any, raw string, bp *content.Blueprint, types *content.FieldTypes) {
	if bp == nil {
		return
	}
	var stored map[string]any
	for _, f := range bp.Fields {
		v, ok := data[f.Handle]
		if !ok || v == nil {
			continue
		}
		if _, ok := types.Get(f.Type); !ok {
			continue
		}
		if _, ok := types.Compound(f.Type); ok {
			v = content.KeepStoredSets(types, f, v, func(u content.UnknownSet) (map[string]any, bool) {
				if stored == nil {
					var err error
					if stored, err = decodeJSON(raw); err != nil {
						return nil, false
					}
				}
				set, ok := content.ValueAt(stored, u.Path)
				if !ok {
					return nil, false
				}
				m, ok := keptValue(set).(map[string]any)
				return m, ok
			})
		}
		// Through the registry, so a compound value's children are
		// normalised at every depth, an application's compound type's
		// included.
		data[f.Handle], _ = types.NormalizeStored(f, v)
	}
}
