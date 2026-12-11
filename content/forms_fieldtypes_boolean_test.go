package content_test

import (
	"testing"
)

func TestFormYesNoType(t *testing.T) {
	ft := formType(t, "yes_no")
	f := fieldOf("yes_no", nil)
	if ft.Name() != "yes_no" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	runNormalize(t, ft, f, []normCase{
		{in: true, want: true},
		{in: false, want: false},
		{in: "yes", rule: "type"},
		{in: "true", rule: "type"},
		{in: 1, rule: "type"},
		{in: nil, rule: "type"},
	})
	for _, tc := range []struct {
		raw  []string
		want any
	}{
		{nil, nil},
		{[]string{}, nil},
		{[]string{""}, nil},
		{[]string{"  "}, nil},
		{[]string{"yes"}, true},
		{[]string{"Yes"}, true},
		{[]string{"TRUE"}, true},
		{[]string{"1"}, true},
		{[]string{" true "}, true},
		{[]string{"no"}, false},
		{[]string{"No"}, false},
		{[]string{"false"}, false},
		{[]string{"0"}, false},
		{[]string{"yes", "no"}, true}, // the first value
		{[]string{"maybe"}, "maybe"},  // left for Normalize to refuse
		{[]string{"on"}, "on"},
	} {
		if got := ft.Coerce(f, tc.raw); got != tc.want {
			t.Errorf("Coerce(%q) = %#v, want %#v", tc.raw, got, tc.want)
		}
	}
	if ft.Display(f, true) != "Yes" || ft.Display(f, false) != "No" || ft.Display(f, nil) != "" {
		t.Errorf("Display")
	}
	if s := ft.Schema(f); s["type"] != "boolean" {
		t.Errorf("Schema: %v", s)
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":    {nil, ""},
		"unknown": {map[string]any{"labels": "x"}, "not used by"},
	})
	if !checkFake(t, ft, f) {
		t.Errorf("Fake returned nothing")
	}
	seen := map[any]bool{}
	for seed := uint64(0); seed < 50; seed++ {
		seen[ft.Fake(f, rng(seed))] = true
	}
	if !seen[true] || !seen[false] {
		t.Errorf("Fake yields only %v", seen)
	}
}

func TestFormToggleType(t *testing.T) {
	ft := formType(t, "toggle")
	f := fieldOf("toggle", nil)
	req := f
	req.Required = true
	runNormalize(t, ft, f, []normCase{
		{in: true, want: true},
		{in: false, want: false},
		{in: "on", rule: "type"},
		{in: 1, rule: "type"},
		{in: nil, rule: "type"},
	})
	// A required toggle must be on.
	runNormalize(t, ft, req, []normCase{
		{in: true, want: true},
		{in: false, rule: "required"},
		{in: "on", rule: "type"},
	})
	for _, tc := range []struct {
		raw  []string
		want any
	}{
		{nil, false}, // a checkbox that was not ticked is not posted
		{[]string{}, false},
		{[]string{""}, false},
		{[]string{"on"}, true},
		{[]string{"ON"}, true},
		{[]string{"1"}, true},
		{[]string{"true"}, true},
		{[]string{"yes"}, true},
		{[]string{"0", "on"}, true}, // a hidden "0" before the checkbox
		{[]string{"0"}, false},
		{[]string{"no"}, false},
		{[]string{"false"}, false},
		{[]string{"off"}, false},
		{[]string{"anything"}, false},
	} {
		if got := ft.Coerce(f, tc.raw); got != tc.want {
			t.Errorf("Coerce(%q) = %#v, want %#v", tc.raw, got, tc.want)
		}
	}
	if ft.Display(f, true) != "Yes" || ft.Display(f, false) != "No" || ft.Display(f, nil) != "" {
		t.Errorf("Display")
	}
	if s := ft.Schema(f); s["type"] != "boolean" || s["const"] != nil {
		t.Errorf("Schema: %v", s)
	}
	if s := ft.Schema(req); s["const"] != true {
		t.Errorf("Schema required: %v", s)
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":    {nil, ""},
		"unknown": {map[string]any{"default": true}, "not used by"},
	})
	if !checkFake(t, ft, f) || !checkFake(t, ft, req) {
		t.Errorf("Fake returned nothing")
	}
	for seed := uint64(0); seed < 50; seed++ {
		if ft.Fake(req, rng(seed)) != true {
			t.Fatalf("Fake of a required toggle is off")
		}
	}
}
