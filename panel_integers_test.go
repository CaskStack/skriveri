package skriveri

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestKeepStoredIntegers(t *testing.T) {
	big := int64(9007199254740993)
	stored := map[string]any{"n": big, "g": map[string]any{"n": big}, "rows": []any{map[string]any{"n": big}}, "small": int64(7)}
	sent := map[string]any{
		"n":     json.Number("9007199254740992"),
		"g":     map[string]any{"n": json.Number("9007199254740992")},
		"rows":  []any{map[string]any{"n": json.Number("9007199254740992")}},
		"small": json.Number("8"),
		"new":   json.Number("9007199254740992"),
	}
	keepStoredIntegers(sent, stored)
	want := map[string]any{
		"n":     big,
		"g":     map[string]any{"n": big},
		"rows":  []any{map[string]any{"n": big}},
		"small": json.Number("8"),
		"new":   json.Number("9007199254740992"),
	}
	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("got %#v, want %#v", sent, want)
	}

	// An exact edit, or a different number, is kept as sent.
	sent = map[string]any{"n": json.Number("9007199254740995")}
	keepStoredIntegers(sent, stored)
	if sent["n"] != json.Number("9007199254740995") {
		t.Fatalf("got %#v", sent["n"])
	}
	keepStoredIntegers(nil, stored)
}
