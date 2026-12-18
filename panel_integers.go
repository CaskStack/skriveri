package skriveri

import (
	"encoding/json"
	"strconv"
)

// maxExactFloat is 2^53, the largest magnitude below which every integer
// is a float64 exactly.
const maxExactFloat = 1 << 53

// keepStoredIntegers puts back the stored integers a browser rounded. The
// panel reads values as JavaScript numbers and sends them all back on a
// save, so an integer above 2^53 that nobody edited returns as the nearest
// float64. Where sent and stored have the same shape, and a sent number is
// not the stored integer but is exactly what float64(stored) prints as,
// the stored integer stays. Maps match by key and lists by position; an
// integer someone really changed, or one moved in a list, is not touched.
// It changes sent in place.
func keepStoredIntegers(sent, stored map[string]any) {
	for k, v := range sent {
		if kept, ok := keepStoredValue(v, stored[k]); ok {
			sent[k] = kept
		}
	}
}

func keepStoredValue(sent, stored any) (any, bool) {
	switch s := sent.(type) {
	case map[string]any:
		if st, ok := stored.(map[string]any); ok {
			keepStoredIntegers(s, st)
		}
	case []any:
		if st, ok := stored.([]any); ok {
			for i := 0; i < len(s) && i < len(st); i++ {
				if kept, ok := keepStoredValue(s[i], st[i]); ok {
					s[i] = kept
				}
			}
		}
	case json.Number:
		n, ok := storedInt(stored)
		if !ok || (n < maxExactFloat && n > -maxExactFloat) || s.String() == strconv.FormatInt(n, 10) {
			return nil, false
		}
		if f, err := s.Float64(); err == nil && f == float64(n) {
			return n, true
		}
	}

	return nil, false
}

// storedInt reads a stored value as an integer.
func storedInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	}

	return 0, false
}
