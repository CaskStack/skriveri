package content

import (
	"strconv"
	"strings"
)

// Paths name a value or a field definition inside an entry's data.
//
// A value path names one value: its segments are field handles, joined by
// dots, with a list item's position (from 0) as the segment after a grid
// or replicator field: "title", "address.city", "cast.0.actor",
// "blocks.2.caption".
//
// A definition path names one field definition in a blueprint: its
// segments are field handles, with a replicator's set handle as the
// segment after the replicator field, and nothing for a grid's rows:
// "address.city", "cast.actor", "blocks.image.caption". Every value at a
// value path has one definition path; [DefinitionPath] maps one to the
// other.
//
// The first segment of both is the top-level field's handle, so code that
// only knows top-level fields can use [PathHandle]. Handles never contain
// a dot. Child field and set handles are never all digits ([Blueprint.Check]
// refuses them), so a segment of digits is always a list position, and a
// path can be read without its blueprint. A top-level handle may still be
// all digits, as it always could; it is always the first segment.

// PathSeparator separates the segments of a path.
const PathSeparator = "."

// JoinPath joins path segments with dots, leaving out empty ones, so
// JoinPath("", "title") is "title".
func JoinPath(segments ...string) string {
	n := 0
	for _, s := range segments {
		if s != "" {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		for _, s := range segments {
			if s != "" {
				return s
			}
		}
	}
	var b strings.Builder
	for _, s := range segments {
		if s == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(PathSeparator)
		}
		b.WriteString(s)
	}

	return b.String()
}

// SplitPath returns a path's segments; nil for the empty path.
func SplitPath(path string) []string {
	if path == "" {
		return nil
	}

	return strings.Split(path, PathSeparator)
}

// PathHandle returns a path's first segment: the handle of the top-level
// field the path is in.
func PathHandle(path string) string {
	if i := strings.Index(path, PathSeparator); i >= 0 {
		return path[:i]
	}

	return path
}

// PathParent returns a path without its last segment: "blocks.2" for
// "blocks.2.caption", "" for "title".
func PathParent(path string) string {
	if i := strings.LastIndex(path, PathSeparator); i >= 0 {
		return path[:i]
	}

	return ""
}

// PathBase returns a path's last segment: "caption" for
// "blocks.2.caption".
func PathBase(path string) string {
	if i := strings.LastIndex(path, PathSeparator); i >= 0 {
		return path[i+1:]
	}

	return path
}

// PathIndex reports whether a segment is a list position, and which: a
// segment of decimal digits without a leading zero (other than "0").
func PathIndex(segment string) (int, bool) {
	if segment == "" || len(segment) > 9 || (len(segment) > 1 && segment[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(segment); i++ {
		if segment[i] < '0' || segment[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(segment)

	return n, err == nil
}

// allDigits reports whether a handle is made of digits only.
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}

// DefinitionPath returns the definition path of the value at a value path
// in data, given the fields data is for: it drops a grid row's position,
// and puts a replicator set's handle (read from the set's "type" in data)
// in place of its position. types tells a grid from a group; without it
// (nil, or the type not registered) the value's kind does. It returns false when the path does not lead
// to a field the definitions have, or a replicator's position is past the
// list's end or holds no known set. A path to a row or set itself
// ("cast.0", "blocks.2") gives the field's path ("cast") or the set's
// ("blocks.image").
func DefinitionPath(types *FieldTypes, fields []Field, data map[string]any, valuePath string) (string, bool) {
	segs := SplitPath(valuePath)
	if len(segs) == 0 {
		return "", false
	}
	var def []string
	var value any = data
	for i := 0; i < len(segs); i++ {
		f, ok := fieldIn(fields, segs[i])
		if !ok {
			return "", false
		}
		def = append(def, f.Handle)
		obj, _ := asObject(value)
		value = obj[f.Handle]
		if i == len(segs)-1 {
			break
		}
		shape, ok := shapeOf(types, f, value)
		if !ok {
			return "", false
		}
		if shape == ShapeGroup {
			fields = f.Fields
			continue
		}
		i++
		idx, ok := PathIndex(segs[i])
		if !ok {
			return "", false
		}
		items := asList(value)
		if shape == ShapeGrid {
			fields = f.Fields
			if idx < len(items) {
				value = items[idx]
			} else {
				value = nil
			}
			continue
		}
		if idx >= len(items) {
			return "", false
		}
		value = items[idx]
		row, _ := asObject(value)
		t, _ := row[SetTypeKey].(string)
		set, ok := setIn(f.Sets, t)
		if !ok {
			return "", false
		}
		def = append(def, set.Handle)
		fields = set.Fields
	}

	return JoinPath(def...), true
}

// shapeOf returns the shape of a field's value: its compound type's when
// types has the type, else the shape its definition and value imply (sets:
// a replicator; fields: a grid when the value is a list, else a group). It
// is false for a field that nests nothing.
func shapeOf(types *FieldTypes, f Field, value any) (CompoundShape, bool) {
	if types != nil {
		if ct, ok := types.Compound(f.Type); ok {
			return ct.Shape(), true
		}
		if _, ok := types.Get(f.Type); ok {
			return 0, false
		}
	}
	switch {
	case len(f.Sets) > 0:
		return ShapeReplicator, true
	case len(f.Fields) > 0 && listLen(value) >= 0:
		return ShapeGrid, true
	case len(f.Fields) > 0:
		return ShapeGroup, true
	}

	return 0, false
}

func fieldIn(fields []Field, handle string) (Field, bool) {
	for _, f := range fields {
		if f.Handle == handle {
			return f, true
		}
	}

	return Field{}, false
}

func setIn(sets []FieldSet, handle string) (FieldSet, bool) {
	for _, s := range sets {
		if s.Handle == handle {
			return s, true
		}
	}

	return FieldSet{}, false
}
