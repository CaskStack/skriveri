package content_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/caskstack/skriveri/content"
)

func TestDictionaries(t *testing.T) {
	if got := content.DictionaryNames(); !reflect.DeepEqual(got, []string{"countries", "currencies", "timezones"}) {
		t.Errorf("DictionaryNames: %v", got)
	}
	if _, ok := content.DictionaryEntries("planets"); ok {
		t.Errorf("an unknown dictionary was found")
	}
	if _, ok := content.DictionaryLabel("planets", "X"); ok {
		t.Errorf("an unknown dictionary has a label")
	}

	countries, ok := content.DictionaryEntries("countries")
	if !ok {
		t.Fatal("no countries")
	}
	if len(countries) != 249 {
		t.Errorf("%d countries, want the 249 officially assigned ISO 3166-1 codes", len(countries))
	}
	seen := map[string]bool{}
	for _, e := range countries {
		if len(e.Code) != 2 || e.Code != strings.ToUpper(e.Code) || e.Label == "" || seen[e.Code] {
			t.Fatalf("bad country entry %+v", e)
		}
		seen[e.Code] = true
	}
	for code, label := range map[string]string{"NO": "Norway", "US": "United States", "GB": "United Kingdom", "DE": "Germany", "JP": "Japan", "AX": "Åland Islands", "KR": "South Korea", "CI": "Côte d'Ivoire"} {
		if got, ok := content.DictionaryLabel("countries", code); !ok || got != label {
			t.Errorf("country %s: %q, %v; want %q", code, got, ok, label)
		}
	}
	if got, ok := content.DictionaryLabel("countries", "no"); !ok || got != "Norway" {
		t.Errorf("codes are read in any case: %q, %v", got, ok)
	}
	if _, ok := content.DictionaryLabel("countries", "ZZ"); ok {
		t.Errorf("ZZ is not a country")
	}
	// Sorted by label: the first is Afghanistan, the one with a diacritic is not last.
	if countries[0].Label != "Afghanistan" || countries[1].Label != "Åland Islands" {
		t.Errorf("order starts %q, %q", countries[0].Label, countries[1].Label)
	}
	if countries[len(countries)-1].Label != "Zimbabwe" {
		t.Errorf("order ends %q", countries[len(countries)-1].Label)
	}

	currencies, _ := content.DictionaryEntries("currencies")
	if len(currencies) < 150 {
		t.Errorf("%d currencies", len(currencies))
	}
	seen = map[string]bool{}
	for _, e := range currencies {
		if len(e.Code) != 3 || e.Code != strings.ToUpper(e.Code) || e.Label == "" || seen[e.Code] {
			t.Fatalf("bad currency entry %+v", e)
		}
		seen[e.Code] = true
	}
	for _, code := range []string{"USD", "EUR", "GBP", "JPY", "NOK", "CHF", "XAF", "XOF"} {
		if !seen[code] {
			t.Errorf("no currency %s", code)
		}
	}
	for _, code := range []string{"XAU", "XXX", "XTS", "XDR", "BOV"} {
		if seen[code] {
			t.Errorf("currency %s is not a currency to choose", code)
		}
	}
	if got, _ := content.DictionaryLabel("currencies", "eur"); got == "" {
		t.Errorf("eur has no label")
	}

	zones, _ := content.DictionaryEntries("timezones")
	if len(zones) < 400 {
		t.Errorf("%d time zones", len(zones))
	}
	seen = map[string]bool{}
	for _, e := range zones {
		if seen[e.Code] {
			t.Fatalf("time zone %s twice", e.Code)
		}
		seen[e.Code] = true
		if _, err := time.LoadLocation(e.Code); err != nil {
			t.Errorf("time zone %q does not load: %v", e.Code, err)
		}
		if e.Label == "" || strings.Contains(e.Label, "_") {
			t.Errorf("time zone label %q", e.Label)
		}
	}
	for _, code := range []string{"UTC", "Europe/Oslo", "America/New_York", "Asia/Kolkata", "Pacific/Auckland"} {
		if !seen[code] {
			t.Errorf("no time zone %s", code)
		}
	}
	if got, _ := content.DictionaryLabel("timezones", "America/New_York"); got != "America/New York" {
		t.Errorf("label %q", got)
	}
	// Time zone codes are case-sensitive.
	if _, ok := content.DictionaryLabel("timezones", "europe/oslo"); ok {
		t.Errorf("a time zone was read in the wrong case")
	}
	// The list is sorted by label.
	if !sort.SliceIsSorted(zones, func(i, j int) bool { return zones[i].Label < zones[j].Label }) {
		t.Errorf("time zones are not sorted by label")
	}

	// The caller may change what it gets.
	countries[0].Label = "changed"
	again, _ := content.DictionaryEntries("countries")
	if again[0].Label != "Afghanistan" {
		t.Errorf("DictionaryEntries shares its list")
	}
}

func TestFormDictionaryType(t *testing.T) {
	ft := formType(t, "dictionary")
	countries := fieldOf("dictionary", map[string]any{"dictionary": "countries"})
	currencies := fieldOf("dictionary", map[string]any{"dictionary": "currencies"})
	zones := fieldOf("dictionary", map[string]any{"dictionary": "timezones"})
	if ft.Name() != "dictionary" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	runNormalize(t, ft, countries, []normCase{
		{in: "NO", want: "NO"},
		{in: "no", want: "NO"},
		{in: " us ", want: "US"},
		{in: "ZZ", rule: "options"},
		{in: "Norway", rule: "options"},
		{in: "NOR", rule: "options"},
		{in: "", rule: "options"},
		{in: 47, rule: "type"},
		{in: nil, rule: "type"},
		{in: []string{"NO"}, rule: "type"},
	})
	runNormalize(t, ft, currencies, []normCase{{in: "NOK", want: "NOK"}, {in: "eur", want: "EUR"}, {in: "XAU", rule: "options"}, {in: "NO", rule: "options"}})
	runNormalize(t, ft, zones, []normCase{
		{in: "Europe/Oslo", want: "Europe/Oslo"},
		{in: "UTC", want: "UTC"},
		{in: "europe/oslo", rule: "options"},
		{in: "Mars/Olympus", rule: "options"},
	})
	if got := ft.Describe(countries); got != `an ISO 3166-1 alpha-2 country code, such as "NO"` {
		t.Errorf("Describe: %s", got)
	}
	if ft.Describe(currencies) != `an ISO 4217 currency code, such as "NOK"` || ft.Describe(zones) != `an IANA time zone name, such as "Europe/Oslo"` {
		t.Errorf("Describe")
	}
	if ft.Display(countries, "NO") != "Norway" || ft.Display(zones, "Europe/Oslo") != "Europe/Oslo" || ft.Display(countries, "ZZ") != "ZZ" || ft.Display(countries, nil) != "" {
		t.Errorf("Display")
	}
	if ft.Coerce(countries, []string{"NO", "SE"}) != "NO" || ft.Coerce(countries, nil) != nil {
		t.Errorf("Coerce")
	}
	s := ft.Schema(countries)
	if codes, _ := s["enum"].([]string); s["type"] != "string" || len(codes) != 249 {
		t.Errorf("Schema: %v", s["type"])
	}
	checkConfigCases(t, ft, map[string]configCase{
		"countries":  {map[string]any{"dictionary": "countries"}, ""},
		"with hints": {map[string]any{"dictionary": "timezones", "placeholder": "Pick one"}, ""},
		"missing":    {nil, `config "dictionary" is required: use one of "countries", "currencies", "timezones"`},
		"unknown":    {map[string]any{"dictionary": "planets"}, `must be one of "countries", "currencies", "timezones"; got string "planets"`},
		"not text":   {map[string]any{"dictionary": 5}, `config "dictionary" must be one of`},
		"extra":      {map[string]any{"dictionary": "countries", "options": []any{"a"}}, "not used by"},
	})
	for _, f := range []map[string]any{countries.Config, currencies.Config, zones.Config} {
		if !checkFake(t, ft, fieldOf("dictionary", f)) {
			t.Errorf("Fake returned nothing for %v", f)
		}
	}
	// Without a valid dictionary Fake has nothing, and Normalize says why.
	broken := fieldOf("dictionary", nil)
	if ft.Fake(broken, rng(1)) != nil {
		t.Errorf("Fake of a broken field")
	}
	if _, err := ft.Normalize(broken, "NO"); err == nil || fieldError(t, err).Rule != "config" {
		t.Errorf("Normalize of a broken field: %v", err)
	}
}
