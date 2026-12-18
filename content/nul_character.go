package content

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// nulCharacter returns a "nul_character" error for the first string in v,
// at any depth, that holds U+0000, with Field set to its path below path;
// or nil when there is none. A map key counts as a string. PostgreSQL
// stores neither text nor jsonb with U+0000 in it, so the rule keeps a
// value that one driver would store and another refuse out of every one.
func nulCharacter(path string, v any) *FieldError {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if strings.ContainsRune(x, 0) {
			return &FieldError{Field: path, Rule: "nul_character", Message: "must not contain the character U+0000 (NUL): remove it"}
		}
		return nil
	case []any:
		for i, item := range x {
			if fe := nulCharacter(JoinPath(path, strconv.Itoa(i)), item); fe != nil {
				return fe
			}
		}
		return nil
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			item := x[k]
			if strings.ContainsRune(k, 0) {
				return &FieldError{Field: path, Rule: "nul_character", Message: "must not have a key that contains the character U+0000 (NUL): remove it"}
			}
			if fe := nulCharacter(JoinPath(path, k), item); fe != nil {
				return fe
			}
		}
		return nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return nulCharacter(path, rv.String())
	case reflect.Slice, reflect.Array:
		for i := range rv.Len() {
			if fe := nulCharacter(JoinPath(path, strconv.Itoa(i)), rv.Index(i).Interface()); fe != nil {
				return fe
			}
		}
	case reflect.Map:
		it := rv.MapRange()
		for it.Next() {
			k := it.Key()
			if k.Kind() == reflect.Interface {
				k = k.Elem()
			}
			key := ""
			if k.Kind() == reflect.String {
				key = k.String()
				if strings.ContainsRune(key, 0) {
					return &FieldError{Field: path, Rule: "nul_character", Message: "must not have a key that contains the character U+0000 (NUL): remove it"}
				}
			}
			if fe := nulCharacter(JoinPath(path, key), it.Value().Interface()); fe != nil {
				return fe
			}
		}
	}
	return nil
}
