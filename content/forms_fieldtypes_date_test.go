package content_test

import (
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func TestFormDateType(t *testing.T) {
	ft := formType(t, "date")
	f := fieldOf("date", nil)
	if ft.Name() != "date" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	runNormalize(t, ft, f, []normCase{
		{in: "2026-12-11", want: "2026-12-11"},
		{in: " 2024-02-29 ", want: "2024-02-29"}, // a leap day
		{in: "0001-01-01", want: "0001-01-01"},
		{in: time.Date(2026, 3, 4, 15, 0, 0, 0, time.UTC), want: "2026-03-04"}, // YAML reads bare dates as times
		{in: "2025-02-29", rule: "date"},
		{in: "2026-13-01", rule: "date"},
		{in: "2026-00-10", rule: "date"},
		{in: "2026-04-31", rule: "date"},
		{in: "2026-1-5", rule: "date"},
		{in: "26-01-05", rule: "date"},
		{in: "11/12/2026", rule: "date"},
		{in: "2026-12-11T10:00:00Z", rule: "date"},
		{in: "tomorrow", rule: "date"},
		{in: "", rule: "date"},
		{in: 20261211, rule: "type"},
		{in: nil, rule: "type"},
	})

	bounded := fieldOf("date", map[string]any{"min": "2026-01-01", "max": "2026-12-31"})
	runNormalize(t, ft, bounded, []normCase{
		{in: "2026-01-01", want: "2026-01-01"},
		{in: "2026-12-31", want: "2026-12-31"},
		{in: "2025-12-31", rule: "min"},
		{in: "2027-01-01", rule: "max"},
	})
	_, err := ft.Normalize(bounded, "2025-12-31")
	if fe := fieldError(t, err); fe.Params["min"] != "2026-01-01" {
		t.Errorf("params: %v", fe.Params)
	}
	// Bounds may be times, as YAML reads bare dates.
	yamlBounds := fieldOf("date", map[string]any{"min": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	runNormalize(t, ft, yamlBounds, []normCase{{in: "2026-01-01", want: "2026-01-01"}, {in: "2025-12-31", rule: "min"}})

	if got := ft.Describe(bounded); got != `a date written YYYY-MM-DD, such as "2027-01-31", from 2026-01-01 to 2026-12-31` {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(fieldOf("date", map[string]any{"min": "today"})); got != `a date written YYYY-MM-DD, such as "2027-01-31", today or later` {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(fieldOf("date", map[string]any{"max": "today"})); got != `a date written YYYY-MM-DD, such as "2027-01-31", today or earlier` {
		t.Errorf("Describe: %s", got)
	}

	checkConfigCases(t, ft, map[string]configCase{
		"none":        {nil, ""},
		"dates":       {map[string]any{"min": "2026-01-01", "max": "2026-01-01"}, ""},
		"today":       {map[string]any{"min": "today", "max": "2030-01-01"}, ""},
		"both today":  {map[string]any{"min": "today", "max": "today"}, ""},
		"time":        {map[string]any{"min": time.Now()}, ""},
		"bad min":     {map[string]any{"min": "2026-02-30"}, `config "min" must be a date written YYYY-MM-DD`},
		"tomorrow":    {map[string]any{"max": "tomorrow"}, `or the word "today"`},
		"number":      {map[string]any{"max": 2026}, `config "max" must be a date`},
		"min > max":   {map[string]any{"min": "2026-02-01", "max": "2026-01-01"}, "must not be after"},
		"unknown key": {map[string]any{"format": "d/m/y"}, "not used by"},
	})

	if ft.Coerce(f, []string{"2026-12-11"}) != "2026-12-11" || ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{" "}) != nil {
		t.Errorf("Coerce")
	}
	if got := ft.Display(f, "2026-12-01"); got != "1 December 2026" {
		t.Errorf("Display: %q", got)
	}
	if ft.Display(f, "garbage") != "garbage" || ft.Display(f, nil) != "" {
		t.Errorf("Display of odd values")
	}
	if s := ft.Schema(f); s["format"] != "date" || s["type"] != "string" {
		t.Errorf("Schema: %v", s)
	}
	for _, field := range []content.Field{
		f, bounded, yamlBounds,
		fieldOf("date", map[string]any{"max": "2020-01-01"}),
		fieldOf("date", map[string]any{"min": "today"}),
		fieldOf("date", map[string]any{"min": "2026-05-05", "max": "2026-05-05"}),
	} {
		if !checkFake(t, ft, field) {
			t.Errorf("Fake returned nothing for %v", field.Config)
		}
	}
}

func TestCheckFormDateToday(t *testing.T) {
	today := time.Date(2026, 12, 11, 23, 30, 0, 0, time.FixedZone("x", 14*3600))
	min := fieldOf("date", map[string]any{"min": "today"})
	max := fieldOf("date", map[string]any{"max": "today"})
	both := fieldOf("date", map[string]any{"min": "today", "max": "today"})
	explicit := fieldOf("date", map[string]any{"min": "2030-01-01"})

	for _, tc := range []struct {
		name  string
		f     content.Field
		v     any
		rule  string
		param string
	}{
		{"min: today", min, "2026-12-11", "", ""},
		{"min: future", min, "2027-01-01", "", ""},
		{"min: yesterday", min, "2026-12-10", "min", "2026-12-11"},
		{"max: today", max, "2026-12-11", "", ""},
		{"max: past", max, "2020-01-01", "", ""},
		{"max: tomorrow", max, "2026-12-12", "max", "2026-12-11"},
		{"both: today", both, "2026-12-11", "", ""},
		{"both: other day", both, "2026-12-12", "max", "2026-12-11"},
		{"explicit bounds are Normalize's", explicit, "2020-01-01", "", ""},
		{"no bounds", fieldOf("date", nil), "2020-01-01", "", ""},
		{"invalid value is Normalize's", min, "nonsense", "", ""},
		{"wrong type is Normalize's", min, 5, "", ""},
	} {
		fe := content.CheckFormDateToday(tc.f, tc.v, today)
		switch {
		case tc.rule == "" && fe != nil:
			t.Errorf("%s: %v", tc.name, fe)
		case tc.rule != "" && (fe == nil || fe.Rule != tc.rule || fe.Params[tc.rule] != tc.param):
			t.Errorf("%s: got %+v, want rule %s with %s", tc.name, fe, tc.rule, tc.param)
		}
	}
	// A bad config is Check's to report, not this function's.
	if fe := content.CheckFormDateToday(fieldOf("date", map[string]any{"min": "soon"}), "2026-01-01", today); fe != nil {
		t.Errorf("bad config: %v", fe)
	}
	// Normalize does not refuse by "today": the word is resolved by the caller.
	if _, err := formType(t, "date").Normalize(min, "1999-01-01"); err != nil {
		t.Errorf("Normalize with a today bound: %v", err)
	}
}

func TestFormTimeType(t *testing.T) {
	ft := formType(t, "time")
	f := fieldOf("time", nil)
	runNormalize(t, ft, f, []normCase{
		{in: "00:00", want: "00:00"},
		{in: "07:05", want: "07:05"},
		{in: " 23:59 ", want: "23:59"},
		{in: "12:00", want: "12:00"},
		{in: "24:00", rule: "time"},
		{in: "12:60", rule: "time"},
		{in: "7:05", rule: "time"},
		{in: "07:5", rule: "time"},
		{in: "07:05:00", rule: "time"},
		{in: "7pm", rule: "time"},
		{in: "07-05", rule: "time"},
		{in: "٠٧:٠٥", rule: "time"},
		{in: "", rule: "time"},
		{in: 730, rule: "type"},
		{in: nil, rule: "type"},
	})
	checkConfigCases(t, ft, map[string]configCase{
		"none":    {nil, ""},
		"width":   {map[string]any{"width": "half"}, ""},
		"unknown": {map[string]any{"min": "09:00"}, "not used by"},
	})
	if ft.Coerce(f, []string{"07:05"}) != "07:05" || ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{""}) != nil {
		t.Errorf("Coerce")
	}
	if ft.Display(f, "07:05") != "07:05" {
		t.Errorf("Display")
	}
	if s := ft.Schema(f); s["type"] != "string" || s["pattern"] != `^([01][0-9]|2[0-3]):[0-5][0-9]$` {
		t.Errorf("Schema: %v", s)
	}
	if !checkFake(t, ft, f) {
		t.Errorf("Fake returned nothing")
	}
}
