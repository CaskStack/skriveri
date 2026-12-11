package content_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func TestKeptNumber(t *testing.T) {
	for text, want := range map[string]any{
		"90": int64(90), "-4": int64(-4), "1.5": 1.5, "0.25": 0.25, "1e+21": 1e21,
		"1.50": json.Number("1.50"), "1.0": json.Number("1.0"), "1e3": json.Number("1e3"), "-0": json.Number("-0"),
		"12345678901234567890": json.Number("12345678901234567890"),
	} {
		if got, ok := content.KeptNumber(text); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("KeptNumber(%q) = %T %#v, %v; want %T %#v", text, got, got, ok, want, want)
		}
	}
	for _, text := range []string{"", "+1", ".5", "0x1F", "1_000", "007", " 1", "1.", "x", ".inf"} {
		if got, ok := content.KeptNumber(text); ok {
			t.Errorf("KeptNumber(%q) = %#v, want no number JSON can hold", text, got)
		}
	}
}

func TestPlainValueOfAJSONNumber(t *testing.T) {
	for in, want := range map[json.Number]any{"1.50": 1.5, "2.0": int64(2), "90": int64(90), "12345678901234567890": 1.2345678901234567e19} {
		if got := content.PlainValue(in); got != want {
			t.Errorf("PlainValue(%q) = %T %#v, want %T %#v", in, got, got, want, want)
		}
	}
}

// A set the store keeps matches the same set after JSON, and an older
// copy of it whose dates are in another form: numbers compare by value,
// and date-like text by the instant it names.
func TestHeldSetsMatchNumbersAndDatesByValue(t *testing.T) {
	stored := map[string]any{"type": "video", "on": "2026-03-01", "price": json.Number("1.50"), "nested": map[string]any{"at": "2026-03-01T12:00:00+02:00"}, "dates": []string{"2026-03-01"}}
	bp := keptBlueprint()
	held := content.HeldSetsOf(nil, bp.Fields, map[string]any{"blocks": []any{stored}})
	for name, set := range map[string]map[string]any{
		"through JSON":  {"type": "video", "on": "2026-03-01", "price": json.Number("1.5"), "nested": map[string]any{"at": "2026-03-01T12:00:00+02:00"}, "dates": []any{"2026-03-01"}},
		"a float":       {"type": "video", "on": "2026-03-01", "price": 1.5, "nested": map[string]any{"at": "2026-03-01T12:00:00+02:00"}, "dates": []string{"2026-03-01"}},
		"in plain form": {"type": "video", "on": "2026-03-01T00:00:00Z", "price": 1.5, "nested": map[string]any{"at": "2026-03-01T10:00:00Z"}, "dates": []string{"2026-03-01T00:00:00Z"}},
		"as times":      {"type": "video", "on": time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "price": 1.5, "nested": map[string]any{"at": time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}, "dates": []string{"2026-03-01"}},
	} {
		got, ok := held.Match("blocks", set)
		if !ok || !reflect.DeepEqual(got, stored) {
			t.Errorf("%s: Match = %#v, %v; want the stored set", name, got, ok)
		}
	}
	for name, set := range map[string]map[string]any{
		"another price": {"type": "video", "on": "2026-03-01", "price": 1.25, "nested": map[string]any{"at": "2026-03-01T12:00:00+02:00"}, "dates": []string{"2026-03-01"}},
		"another day":   {"type": "video", "on": "2026-03-02", "price": 1.5, "nested": map[string]any{"at": "2026-03-01T12:00:00+02:00"}, "dates": []string{"2026-03-01"}},
		"the text 1.5":  {"type": "video", "on": "2026-03-01", "price": "1.5", "nested": map[string]any{"at": "2026-03-01T12:00:00+02:00"}, "dates": []string{"2026-03-01"}},
	} {
		if _, ok := held.Match("blocks", set); ok {
			t.Errorf("%s: matched", name)
		}
	}
}

func TestKeepStoredSets(t *testing.T) {
	bp := keptBlueprint()
	f, _ := bp.Field("blocks")
	decoded := []any{
		map[string]any{"type": "text", "body": "x"},
		map[string]any{"type": "video", "on": time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)},
	}
	written := map[string]any{"type": "video", "on": "2026-03-01"}
	var paths []string
	got := content.KeepStoredSets(nil, f, decoded, func(u content.UnknownSet) (map[string]any, bool) {
		paths = append(paths, u.Path+" "+u.DefinitionPath)
		return written, true
	})
	want := []any{map[string]any{"type": "text", "body": "x"}, written}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(paths, []string{"blocks.1 blocks"}) {
		t.Errorf("KeepStoredSets = %#v (paths %v)", got, paths)
	}
}
