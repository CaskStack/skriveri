package content_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestFormNumberWholeType(t *testing.T) {
	ft := formType(t, "number")
	f := fieldOf("number", map[string]any{"min": 0, "max": 100})
	if ft.Name() != "number" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	runNormalize(t, ft, f, []normCase{
		{in: 5, want: int64(5)},
		{in: int64(0), want: int64(0)},
		{in: 100, want: int64(100)},
		{in: float64(42), want: int64(42)},
		{in: json.Number("7"), want: int64(7)},
		{in: " 12 ", want: int64(12)},
		{in: "+8", want: int64(8)},
		{in: "007", want: int64(7)},
		{in: "-0", want: int64(0)},
		{in: 101, rule: "max"},
		{in: -1, rule: "min"},
		{in: "12.5", rule: "type"},
		{in: "12.0", rule: "type"},
		{in: 1.5, rule: "type"},
		{in: "1e3", rule: "type"},
		{in: "1,000", rule: "type"},
		{in: "", rule: "type"},
		{in: "abc", rule: "type"},
		{in: nil, rule: "type"},
		{in: true, rule: "type"},
		{in: "99999999999999999999", rule: "type"},
	})
	_, err := ft.Normalize(f, 101)
	if fe := fieldError(t, err); fe.Params["max"] != int64(100) {
		t.Errorf("params: %v", fe.Params)
	}
	// Without bounds, any int64.
	free := fieldOf("number", nil)
	runNormalize(t, ft, free, []normCase{
		{in: "-9223372036854775808", want: int64(-9223372036854775808)},
		{in: "9223372036854775807", want: int64(9223372036854775807)},
		{in: "9223372036854775808", rule: "type"},
	})
	if got := ft.Describe(f); got != "a whole number, from 0 to 100" {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(free); got != "a whole number" {
		t.Errorf("Describe: %s", got)
	}
	s := ft.Schema(f)
	if s["type"] != "integer" || s["minimum"] != int64(0) || s["maximum"] != int64(100) {
		t.Errorf("Schema: %v", s)
	}
	if ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{"  "}) != nil || ft.Coerce(f, []string{"12", "13"}) != "12" {
		t.Errorf("Coerce")
	}
	if ft.Display(f, int64(12)) != "12" || ft.Display(f, nil) != "" {
		t.Errorf("Display")
	}
	if !checkFake(t, ft, f) || !checkFake(t, ft, free) || !checkFake(t, ft, fieldOf("number", map[string]any{"min": 50})) || !checkFake(t, ft, fieldOf("number", map[string]any{"max": -5})) {
		t.Errorf("Fake returned nothing")
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":            {nil, ""},
		"bounds":          {map[string]any{"min": -5, "max": 5, "decimals": 0}, ""},
		"min over max":    {map[string]any{"min": 5, "max": 1}, `"min" (5) must not be more than "max" (1)`},
		"fractional min":  {map[string]any{"min": 1.5}, "whole number"},
		"text min":        {map[string]any{"min": "low"}, "plain decimal form"},
		"bool max":        {map[string]any{"max": true}, "must be a number"},
		"negative places": {map[string]any{"decimals": -1}, `"decimals" must be a whole number from 0 to 10`},
		"too many places": {map[string]any{"decimals": 11}, `"decimals" must be a whole number from 0 to 10`},
		"text places":     {map[string]any{"decimals": "two"}, `"decimals"`},
		"unknown":         {map[string]any{"step": 5}, "not used by"},
	})
}

func TestFormNumberDecimalType(t *testing.T) {
	ft := formType(t, "number")
	f := fieldOf("number", map[string]any{"decimals": 2, "min": "0.5", "max": 1000})
	runNormalize(t, ft, f, []normCase{
		{in: "12.5", want: "12.50"},
		{in: "12.50", want: "12.50"},
		{in: "12", want: "12.00"},
		{in: 12, want: "12.00"},
		{in: json.Number("3.1"), want: "3.10"},
		{in: " 0.50 ", want: "0.50"},
		{in: "+7.05", want: "7.05"},
		{in: "1000", want: "1000.00"},
		{in: "0.6", want: "0.60"},
		{in: "0.49", rule: "min"},
		{in: "1000.01", rule: "max"},
		{in: "12.345", rule: "decimals"},
		{in: 12.5, rule: "type"},
		{in: float32(1), rule: "type"},
		{in: "1e2", rule: "type"},
		{in: "1,5", rule: "type"},
		{in: ".5", rule: "type"},
		{in: "5.", rule: "type"},
		{in: "", rule: "type"},
		{in: "NaN", rule: "type"},
		{in: nil, rule: "type"},
		{in: "1" + strings.Repeat("0", 30), rule: "type"},
	})
	// No floating-point rounding: values a float64 cannot hold exactly.
	free := fieldOf("number", map[string]any{"decimals": 2})
	runNormalize(t, ft, free, []normCase{
		{in: "0.10", want: "0.10"},
		{in: "0.30", want: "0.30"},
		{in: "9007199254740993.01", want: "9007199254740993.01"},
		{in: "-0.01", want: "-0.01"},
		{in: "-0.00", want: "0.00"},
		{in: "-12.5", want: "-12.50"},
	})
	// Comparisons are exact too: 0.1 + 0.2 style bounds.
	tight := fieldOf("number", map[string]any{"decimals": 3, "min": "0.3", "max": "0.3"})
	runNormalize(t, ft, tight, []normCase{
		{in: "0.300", want: "0.300"},
		{in: "0.299", rule: "min"},
		{in: "0.301", rule: "max"},
	})
	_, err := ft.Normalize(f, "0.49")
	if fe := fieldError(t, err); fe.Params["min"] != "0.50" {
		t.Errorf("params: %v", fe.Params)
	}
	if got := ft.Describe(f); got != `a number with exactly 2 decimal places, written as text such as "12.50", from 0.50 to 1000.00` {
		t.Errorf("Describe: %s", got)
	}
	if s := ft.Schema(f); s["type"] != "string" || s["pattern"] != `^-?[0-9]+\.[0-9]{2}$` {
		t.Errorf("Schema: %v", s)
	}
	if ft.Display(f, "12.50") != "12.50" {
		t.Errorf("Display")
	}
	for _, field := range []content.Field{f, free, tight, fieldOf("number", map[string]any{"decimals": 4, "min": "-1.5"})} {
		if !checkFake(t, ft, field) {
			t.Errorf("Fake returned nothing for %v", field.Config)
		}
	}
	checkConfigCases(t, ft, map[string]configCase{
		"decimal bounds": {map[string]any{"decimals": 2, "min": 0.5, "max": "99.99"}, ""},
		"bound places":   {map[string]any{"decimals": 1, "min": "0.25"}, "at most 1 decimal places"},
		"huge":           {map[string]any{"decimals": 2, "max": "1000000000000000000000000000000"}, "plain decimal form"},
	})
	// A whole-number field's config is read as whole numbers: min 1.0 as 1.
	if err := ft.(content.ConfigChecker).CheckConfig(fieldOf("number", map[string]any{"min": 1.0})); err != nil {
		t.Errorf("min 1.0: %v", err)
	}
}

func TestFormCurrencyType(t *testing.T) {
	ft := formType(t, "currency")
	f := fieldOf("currency", map[string]any{"currency": "EUR", "max": "500"})
	runNormalize(t, ft, f, []normCase{
		{in: "12.5", want: "12.50"},
		{in: "0", want: "0.00"},
		{in: 20, want: "20.00"},
		{in: "500.00", want: "500.00"},
		{in: "500.01", rule: "max"},
		{in: "-1", rule: "min"}, // the default minimum is 0
		{in: "1.005", rule: "decimals"},
		{in: 1.5, rule: "type"},
		{in: "€5", rule: "type"},
		{in: "", rule: "type"},
	})
	signed := fieldOf("currency", map[string]any{"min": "-10"})
	runNormalize(t, ft, signed, []normCase{{in: "-10", want: "-10.00"}, {in: "-10.01", rule: "min"}})
	if got := ft.Describe(f); got != `an amount in EUR with two decimal places, written as text such as "12.50", from 0.00 to 500.00` {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(fieldOf("currency", nil)); got != `an amount in USD with two decimal places, written as text such as "12.50", at least 0.00` {
		t.Errorf("Describe default: %s", got)
	}
	if ft.Display(f, "12.50") != "12.50 EUR" || ft.Display(f, nil) != "" || ft.Display(fieldOf("currency", nil), "1.00") != "1.00 USD" {
		t.Errorf("Display: %q", ft.Display(f, "12.50"))
	}
	if ft.Coerce(f, []string{"12.5"}) != "12.5" || ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{""}) != nil {
		t.Errorf("Coerce")
	}
	if s := ft.Schema(f); s["pattern"] != `^-?[0-9]+\.[0-9]{2}$` {
		t.Errorf("Schema: %v", s)
	}
	for _, field := range []content.Field{f, signed, fieldOf("currency", nil), fieldOf("currency", map[string]any{"min": "5", "max": "5.5"})} {
		if !checkFake(t, ft, field) {
			t.Errorf("Fake returned nothing")
		}
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":           {nil, ""},
		"jpy":            {map[string]any{"currency": "JPY", "min": 1, "max": 10000}, ""},
		"lower":          {map[string]any{"currency": "eur"}, "ISO 4217 code in capitals"},
		"unknown code":   {map[string]any{"currency": "ZZZ"}, "ISO 4217 code in capitals"},
		"gold":           {map[string]any{"currency": "XAU"}, "ISO 4217 code in capitals"},
		"number":         {map[string]any{"currency": 5}, "ISO 4217 code in capitals"},
		"min over max":   {map[string]any{"min": 10, "max": 5}, `"min" (10.00) must not be more than "max" (5.00)`},
		"max below zero": {map[string]any{"max": -1}, "below the default minimum 0"},
		"three places":   {map[string]any{"min": "0.001"}, "at most 2 decimal places"},
		"unknown":        {map[string]any{"decimals": 3}, "not used by"},
	})
}
