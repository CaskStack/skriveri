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
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("unexpected data after the JSON object")
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = genericValue(v)
	}
	return out, nil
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
// fail are (see content.FieldTypes.NormalizeStored).
func normalise(data map[string]any, bp *content.Blueprint, types *content.FieldTypes) {
	if bp == nil {
		return
	}
	for _, f := range bp.Fields {
		v, ok := data[f.Handle]
		if !ok || v == nil {
			continue
		}
		if _, ok := types.Get(f.Type); !ok {
			continue
		}
		// Through the registry, so a compound value's children are
		// normalised at every depth, an application's compound type's
		// included.
		data[f.Handle], _ = types.NormalizeStored(f, v)
	}
}
