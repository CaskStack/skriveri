package content_test

import (
	"encoding/json"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestConditionsNil(t *testing.T) {
	var c *content.Conditions
	if !c.Met(nil) || !c.Met(map[string]any{"a": 1}) {
		t.Errorf("nil conditions are met")
	}
	if !(&content.Conditions{}).Met(nil) || !(&content.Conditions{Match: "any"}).Met(nil) {
		t.Errorf("conditions without rules are met")
	}
	if (*content.Conditions)(nil).Clone() != nil {
		t.Errorf("nil clone")
	}
}

func TestConditionsAllAny(t *testing.T) {
	yes := content.ConditionRule{Field: "a", Is: "equals", Value: "x"}
	no := content.ConditionRule{Field: "a", Is: "equals", Value: "y"}
	data := map[string]any{"a": "x"}
	for name, tc := range map[string]struct {
		c    content.Conditions
		want bool
	}{
		"default is all, all met":  {content.Conditions{Rules: []content.ConditionRule{yes, yes}}, true},
		"default is all, one fail": {content.Conditions{Rules: []content.ConditionRule{yes, no}}, false},
		"all":                      {content.Conditions{Match: "all", Rules: []content.ConditionRule{yes, no}}, false},
		"any, one met":             {content.Conditions{Match: "any", Rules: []content.ConditionRule{no, yes}}, true},
		"any, none met":            {content.Conditions{Match: "any", Rules: []content.ConditionRule{no, no}}, false},
		"unknown operator":         {content.Conditions{Rules: []content.ConditionRule{{Field: "a", Is: "like", Value: "x"}}}, false},
	} {
		if got := tc.c.Met(data); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	c := content.Conditions{Match: "any", Rules: []content.ConditionRule{yes}}
	cl := c.Clone()
	cl.Rules[0].Value = "changed"
	if c.Rules[0].Value != "x" {
		t.Errorf("clone shares rules")
	}
}

func TestConditionOperators(t *testing.T) {
	ops := content.ConditionOperators()
	if len(ops) != 9 || ops[0] != "equals" || ops[8] != "one_of" {
		t.Errorf("operators: %v", ops)
	}
	ops[0] = "changed"
	if content.ConditionOperators()[0] != "equals" {
		t.Errorf("ConditionOperators shares its slice")
	}
}

func TestConditionRules(t *testing.T) {
	type tc struct {
		is    string
		value any // the field's value; missing when absent is true
		rule  any
		want  bool
	}
	absent := struct{}{}
	for _, c := range []tc{
		// equals over strings: exact.
		{"equals", "sales", "sales", true},
		{"equals", "sales", "Sales", false},
		{"equals", "sales", " sales", false},
		{"equals", "", "", true},
		// ... numbers: as numbers, whatever the Go type, and numeric text.
		{"equals", 5, 5, true},
		{"equals", int64(5), 5.0, true},
		{"equals", float32(2.5), 2.5, true},
		{"equals", uint8(5), "5", true},
		{"equals", "5", 5, true},
		{"equals", " 5.0 ", 5, true},
		{"equals", "5", "5.0", false}, // two strings are compared as text
		{"equals", json.Number("5"), 5, true},
		{"equals", "five", 5, false},
		{"equals", 5, 6, false},
		{"equals", "", 0, false},
		// ... booleans.
		{"equals", true, true, true},
		{"equals", false, false, true},
		{"equals", true, false, false},
		{"equals", true, "true", true},
		{"equals", "false", false, true},
		{"equals", true, 1, false},
		{"equals", false, 0, false},
		{"equals", false, "", false},
		{"equals", true, "yes", false},
		// ... missing values are the empty string.
		{"equals", absent, "", true},
		{"equals", nil, "", true},
		{"equals", absent, "x", false},
		{"equals", absent, 0, false},
		// ... lists.
		{"equals", []string{"a"}, "a", true},
		{"equals", []string{"a", "b"}, "a", false},
		{"equals", []string{}, "a", false},
		{"equals", "a", []any{"a"}, true},
		{"equals", "a", []any{"a", "b"}, false},
		{"equals", []string{"a", "b"}, []any{"b", "a"}, true},
		{"equals", []string{"a", "b", "b"}, []any{"b", "a"}, true},
		{"equals", []string{"a", "b"}, []any{"a"}, false},
		{"equals", []any{1, 2}, []any{"2", "1"}, true},
		{"equals", []string{}, []any{}, true},
		{"equals", []string{"a"}, []string{"a"}, true},

		{"not", "a", "a", false},
		{"not", "a", "b", true},
		{"not", absent, "a", true},
		{"not", []string{"a", "b"}, "a", true},
		{"not", true, "true", false},

		// contains over strings: a substring, case-sensitive.
		{"contains", "hello world", "lo wo", true},
		{"contains", "hello world", "LO", false},
		{"contains", "hello", "", true},
		{"contains", absent, "", true},
		{"contains", absent, "a", false},
		{"contains", 12345, 34, true},
		{"contains", 12.5, "2.5", true},
		{"contains", true, "ru", true},
		// ... lists: an item equals the value.
		{"contains", []string{"a", "b"}, "b", true},
		{"contains", []string{"a", "b"}, "c", false},
		{"contains", []string{"ab"}, "a", false},
		{"contains", []any{1, 2}, "2", true},
		{"contains", []string{}, "a", false},
		// ... a list of values to find: all of them.
		{"contains", []string{"a", "b", "c"}, []any{"a", "c"}, true},
		{"contains", []string{"a", "b"}, []any{"a", "c"}, false},
		{"contains", "abc", []any{"a", "c"}, true},
		{"contains", "abc", []any{"a", "d"}, false},
		{"not_contains", "abc", "d", true},
		{"not_contains", "abc", "b", false},
		{"not_contains", []string{"a"}, "a", false},
		{"not_contains", []string{"a"}, "b", true},
		{"not_contains", []string{"a", "b"}, []any{"a", "c"}, true},
		{"not_contains", absent, "x", true},

		// empty: nothing, "", or an empty list; false and 0 are values.
		{"empty", absent, nil, true},
		{"empty", nil, nil, true},
		{"empty", "", nil, true},
		{"empty", []string{}, nil, true},
		{"empty", []any{}, nil, true},
		{"empty", " ", nil, false},
		{"empty", false, nil, false},
		{"empty", 0, nil, false},
		{"empty", []string{"a"}, nil, false},
		{"empty", "x", "ignored", false},
		{"not_empty", "x", nil, true},
		{"not_empty", false, nil, true},
		{"not_empty", 0, nil, true},
		{"not_empty", "", nil, false},
		{"not_empty", absent, nil, false},
		{"not_empty", []string{}, nil, false},
		{"not_empty", []string{"a"}, nil, true},

		// greater_than, less_than: numbers, numeric text, other text.
		{"greater_than", 10, 5, true},
		{"greater_than", 5, 5, false},
		{"greater_than", 4, 5, false},
		{"greater_than", "10", 9, true}, // numbers, not text: "10" < "9" as text
		{"greater_than", "10", "9", true},
		{"greater_than", 2.5, "2.25", true},
		{"less_than", 4, 5, true},
		{"less_than", 5, 5, false},
		{"less_than", "4", "5", true},
		{"less_than", -1, 0, true},
		{"greater_than", "2027-02-01", "2027-01-31", true},
		{"greater_than", "2027-01-31", "2027-01-31", false},
		{"less_than", "09:30", "10:00", true},
		{"less_than", "2027-01-01", "2027-01-31", true},
		{"greater_than", "b", "a", true},
		{"greater_than", "abc", 5, false}, // text against a number
		{"less_than", 5, "abc", false},
		{"greater_than", absent, -5, false}, // nothing is never greater or less
		{"less_than", absent, 5, false},
		{"less_than", "", "2027-01-31", false},
		{"greater_than", true, 0, false},
		{"less_than", false, 5, false},
		{"greater_than", 5, true, false},
		{"greater_than", []string{"9"}, 5, false},
		{"greater_than", 9, []any{5}, false},

		// one_of: the value equals an item; a list value, any of its items.
		{"one_of", "a", []any{"a", "b"}, true},
		{"one_of", "c", []any{"a", "b"}, false},
		{"one_of", "A", []any{"a", "b"}, false},
		{"one_of", 2, []any{"1", "2"}, true},
		{"one_of", "2", []any{1, 2}, true},
		{"one_of", true, []any{"true"}, true},
		{"one_of", absent, []any{"a", ""}, true},
		{"one_of", absent, []any{"a"}, false},
		{"one_of", "a", []string{"a", "b"}, true},
		{"one_of", "a", "a", true}, // a single value counts as a list of one
		{"one_of", "a", []any{}, false},
		{"one_of", []string{"x", "b"}, []any{"a", "b"}, true},
		{"one_of", []string{"x", "y"}, []any{"a", "b"}, false},
		{"one_of", []string{}, []any{"a"}, false},
	} {
		data := map[string]any{}
		if c.value != absent {
			data["f"] = c.value
		}
		cond := &content.Conditions{Rules: []content.ConditionRule{{Field: "f", Is: c.is, Value: c.rule}}}
		if got := cond.Met(data); got != c.want {
			t.Errorf("%s: field %#v (absent=%v), rule value %#v: got %v, want %v", c.is, c.value, c.value == absent, c.rule, got, c.want)
		}
	}
}

func TestConditionNaN(t *testing.T) {
	// Text that looks like a number to ParseFloat but is not one.
	for _, s := range []string{"NaN", "Inf", "+Inf", "1e999", "0x10", "1_0", "0x1p4", "infinity", ""} {
		cond := &content.Conditions{Rules: []content.ConditionRule{{Field: "f", Is: "equals", Value: 0}}}
		if cond.Met(map[string]any{"f": s}) {
			t.Errorf("%q equals 0", s)
		}
		cond = &content.Conditions{Rules: []content.ConditionRule{{Field: "f", Is: "greater_than", Value: 0}}}
		if cond.Met(map[string]any{"f": s}) {
			t.Errorf("%q is greater than 0", s)
		}
	}
}
