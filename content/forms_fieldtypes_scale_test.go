package content_test

import (
	"encoding/json"
	"testing"
)

func TestFormScaleType(t *testing.T) {
	ft := formType(t, "scale")
	f := fieldOf("scale", nil)
	if ft.Name() != "scale" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	runNormalize(t, ft, f, []normCase{
		{in: 1, want: int64(1)},
		{in: 5, want: int64(5)},
		{in: int64(3), want: int64(3)},
		{in: float64(4), want: int64(4)},
		{in: json.Number("2"), want: int64(2)},
		{in: "3", want: int64(3)},
		{in: " 3 ", want: int64(3)},
		{in: 0, rule: "min"},
		{in: 6, rule: "max"},
		{in: "7", rule: "max"},
		{in: 2.5, rule: "type"},
		{in: "three", rule: "type"},
		{in: "", rule: "type"},
		{in: true, rule: "type"},
		{in: nil, rule: "type"},
	})
	wide := fieldOf("scale", map[string]any{"min": 0, "max": 10, "min_label": "Never", "max_label": "Always"})
	runNormalize(t, ft, wide, []normCase{
		{in: 0, want: int64(0)}, // zero is a value
		{in: 10, want: int64(10)},
		{in: -1, rule: "min"},
		{in: 11, rule: "max"},
	})
	if got := ft.Describe(f); got != "a whole number from 1 to 5" {
		t.Errorf("Describe: %s", got)
	}
	if s := ft.Schema(wide); s["minimum"] != int64(0) || s["maximum"] != int64(10) || s["type"] != "integer" {
		t.Errorf("Schema: %v", s)
	}
	if ft.Display(f, int64(4)) != "4 of 5" || ft.Display(wide, int64(7)) != "7 (0 to 10)" || ft.Display(f, nil) != "" {
		t.Errorf("Display: %q, %q", ft.Display(f, int64(4)), ft.Display(wide, int64(7)))
	}
	if ft.Coerce(f, []string{"4"}) != "4" || ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{""}) != nil || ft.Coerce(f, []string{" 4 "}) != "4" {
		t.Errorf("Coerce")
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":         {nil, ""},
		"zero to ten":  {map[string]any{"min": 0, "max": 10}, ""},
		"negatives":    {map[string]any{"min": -5, "max": 5}, ""},
		"eleven":       {map[string]any{"min": 1, "max": 11}, ""},
		"twelve":       {map[string]any{"min": 1, "max": 12}, "at most 11 points"},
		"equal":        {map[string]any{"min": 3, "max": 3}, `"min" (3) must be less than "max" (3)`},
		"inverted":     {map[string]any{"min": 5, "max": 1}, `"min" (5) must be less than "max" (1)`},
		"only min big": {map[string]any{"min": 5}, `"min" (5) must be less than "max" (5)`},
		"text":         {map[string]any{"max": "ten"}, `config "max" must be a whole number`},
		"fraction":     {map[string]any{"max": 4.5}, `config "max" must be a whole number`},
		"huge":         {map[string]any{"max": 100000000}, `config "max" must be a whole number`},
		"labels":       {map[string]any{"min_label": "Low", "max_label": "High"}, ""},
		"bad label":    {map[string]any{"min_label": 5}, `"min_label" must be text`},
		"long label":   {map[string]any{"max_label": "a\nb"}, "one line"},
		"unknown":      {map[string]any{"step": 1}, "not used by"},
	})
	if !checkFake(t, ft, f) || !checkFake(t, ft, wide) {
		t.Errorf("Fake returned nothing")
	}
	seen := map[any]bool{}
	for seed := uint64(0); seed < 200; seed++ {
		seen[ft.Fake(f, rng(seed))] = true
	}
	if len(seen) != 5 {
		t.Errorf("Fake reaches %d of 5 points", len(seen))
	}
}

func TestFormRatingType(t *testing.T) {
	ft := formType(t, "rating")
	f := fieldOf("rating", nil)
	runNormalize(t, ft, f, []normCase{
		{in: 1, want: int64(1)},
		{in: 5, want: int64(5)},
		{in: "4", want: int64(4)},
		{in: 0, rule: "min"},
		{in: 6, rule: "max"},
		{in: 3.5, rule: "type"},
		{in: "x", rule: "type"},
		{in: nil, rule: "type"},
	})
	ten := fieldOf("rating", map[string]any{"max": 10})
	runNormalize(t, ft, ten, []normCase{{in: 10, want: int64(10)}, {in: 11, rule: "max"}})
	if got := ft.Describe(ten); got != "a whole number of stars from 1 to 10" {
		t.Errorf("Describe: %s", got)
	}
	if ft.Display(f, int64(4)) != "4 of 5" || ft.Display(ten, int64(9)) != "9 of 10" || ft.Display(f, nil) != "" {
		t.Errorf("Display")
	}
	if ft.Coerce(f, []string{"4"}) != "4" || ft.Coerce(f, nil) != nil {
		t.Errorf("Coerce")
	}
	if s := ft.Schema(ten); s["minimum"] != 1 || s["maximum"] != int64(10) {
		t.Errorf("Schema: %v", s)
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":      {nil, ""},
		"three":     {map[string]any{"max": 3}, ""},
		"ten":       {map[string]any{"max": 10}, ""},
		"two":       {map[string]any{"max": 2}, `"max" must be a whole number from 3 to 10`},
		"eleven":    {map[string]any{"max": 11}, `"max" must be a whole number from 3 to 10`},
		"text":      {map[string]any{"max": "five"}, `"max" must be a whole number from 3 to 10`},
		"unknown":   {map[string]any{"min": 1}, "not used by"},
		"half star": {map[string]any{"max": 4.5}, `"max" must be a whole number`},
	})
	if !checkFake(t, ft, f) || !checkFake(t, ft, ten) {
		t.Errorf("Fake returned nothing")
	}
	seen := map[any]bool{}
	for seed := uint64(0); seed < 200; seed++ {
		seen[ft.Fake(f, rng(seed))] = true
	}
	if len(seen) != 5 || seen[int64(0)] || seen[int64(6)] {
		t.Errorf("Fake reaches %v", seen)
	}
}
