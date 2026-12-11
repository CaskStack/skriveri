package content_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestFormNameType(t *testing.T) {
	ft := formType(t, "name")
	f := fieldOf("name", nil)
	if ft.Name() != "name" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	runNormalize(t, ft, f, []normCase{
		{in: "Ada Lovelace", want: "Ada Lovelace"},
		{in: "  Ada  ", want: "Ada"},
		{in: "Zoë Ångström 李", want: "Zoë Ångström 李"},
		{in: "", want: ""},
		{in: "Ada\nLovelace", rule: "single_line"},
		{in: strings.Repeat("a", 201), rule: "max_length"},
		{in: 5, rule: "type"},
		{in: nil, rule: "type"},
		{in: "a\x00b", rule: "type"},
	})
	if _, err := ft.Normalize(f, strings.Repeat("é", 200)); err != nil {
		t.Errorf("200 characters: %v", err)
	}
	checkConfigCases(t, ft, map[string]configCase{
		"none":         {nil, ""},
		"placeholder":  {map[string]any{"placeholder": "Your name", "width": "half"}, ""},
		"max_length":   {map[string]any{"max_length": 10}, "not used by"},
		"bad width":    {map[string]any{"width": "wide"}, `"width" must be "full" or "half"`},
		"multi-line":   {map[string]any{"placeholder": "a\nb"}, "one line"},
		"unknown":      {map[string]any{"nonesuch": 1}, `config "nonesuch" is not used by the "name" field type`},
		"placeholder#": {map[string]any{"placeholder": 5}, "must be text"},
	})
	if ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{"Ada", "x"}) != "Ada" {
		t.Errorf("Coerce")
	}
	if ft.Display(f, "Ada") != "Ada" {
		t.Errorf("Display")
	}
	if got := ft.Schema(f); got["type"] != "string" || got["maxLength"] != int64(200) {
		t.Errorf("Schema: %v", got)
	}
	if !checkFake(t, ft, f) {
		t.Errorf("Fake returned nothing")
	}
}

func TestFormURLType(t *testing.T) {
	ft := formType(t, "url")
	f := fieldOf("url", nil)
	runNormalize(t, ft, f, []normCase{
		{in: "https://example.com", want: "https://example.com"},
		{in: " http://example.com/a/b?c=d#e ", want: "http://example.com/a/b?c=d#e"},
		{in: "HTTPS://Example.com:8080/x", want: "HTTPS://Example.com:8080/x"},
		{in: "http://localhost:3000", want: "http://localhost:3000"},
		{in: "", want: ""},
		{in: "example.com", rule: "url"},
		{in: "ftp://example.com", rule: "url"},
		{in: "javascript:alert(1)", rule: "url"},
		{in: "https://", rule: "url"},
		{in: "//example.com", rule: "url"},
		{in: "https://user:pw@example.com", rule: "url"},
		{in: "https://exa mple.com", rule: "url"},
		{in: "mailto:a@b.co", rule: "url"},
		{in: "https://example.com/" + strings.Repeat("a", 2048), rule: "max_length"},
		{in: "https://example.com\nx", rule: "single_line"},
		{in: 3, rule: "type"},
	})
	checkConfigCases(t, ft, map[string]configCase{
		"none":    {nil, ""},
		"unknown": {map[string]any{"schemes": []any{"ftp"}}, "not used by"},
	})
	if ft.Coerce(f, []string{"https://a.co"}) != "https://a.co" || ft.Coerce(f, nil) != nil {
		t.Errorf("Coerce")
	}
	if ft.Display(f, "https://a.co") != "https://a.co" {
		t.Errorf("Display")
	}
	if got := ft.Schema(f); got["format"] != "uri" {
		t.Errorf("Schema: %v", got)
	}
	if !checkFake(t, ft, f) {
		t.Errorf("Fake returned nothing")
	}
}

func TestFormPhoneType(t *testing.T) {
	ft := formType(t, "phone")
	f := fieldOf("phone", nil)
	runNormalize(t, ft, f, []normCase{
		{in: "+47 22 33 44 55", want: "+47 22 33 44 55"},
		{in: " (555) 123-4567 ", want: "(555) 123-4567"},
		{in: "020.7946.0958", want: "020.7946.0958"},
		{in: "12345", want: "12345"},
		{in: strings.Repeat("1", 30), want: strings.Repeat("1", 30)},
		{in: "", want: ""},
		{in: "1234", rule: "phone"},
		{in: strings.Repeat("1", 31), rule: "phone"},
		{in: "call me", rule: "phone"},
		{in: "555-1234 ext 5", rule: "phone"},
		{in: "((((((", rule: "phone"},
		{in: "+47 22 33 44 55\n", want: "+47 22 33 44 55"},
		{in: "12\n345 67", rule: "single_line"},
		{in: 5551234, rule: "type"},
	})
	checkConfigCases(t, ft, map[string]configCase{
		"none":    {nil, ""},
		"unknown": {map[string]any{"format": "us"}, "not used by"},
	})
	if ft.Coerce(f, []string{"555 1234"}) != "555 1234" || ft.Coerce(f, nil) != nil {
		t.Errorf("Coerce")
	}
	if ft.Display(f, "555 1234") != "555 1234" {
		t.Errorf("Display")
	}
	if got := ft.Schema(f); !reflect.DeepEqual(got["minLength"], int64(5)) {
		t.Errorf("Schema: %v", got)
	}
	if !checkFake(t, ft, f) {
		t.Errorf("Fake returned nothing")
	}
}

func TestFormTextTypesInAForm(t *testing.T) {
	f := &content.Form{Handle: "f", Sections: []content.FormSection{{Fields: []content.FormField{
		{Field: content.Field{Handle: "who", Type: "name", Required: true}},
		{Field: content.Field{Handle: "site", Type: "url"}},
		{Field: content.Field{Handle: "tel", Type: "phone"}},
	}}}}
	ts := types()
	if err := f.Check(ts); err != nil {
		t.Fatal(err)
	}
	data := f.FormData(ts, map[string][]string{"who": {" Ada "}, "site": {"https://example.com"}, "tel": {"+1 555 0100"}})
	out, err := f.Validate(ts, data)
	if err != nil || out["who"] != "Ada" || out["tel"] != "+1 555 0100" {
		t.Errorf("got %v, %v", out, err)
	}
	_, err = f.Validate(ts, f.FormData(ts, map[string][]string{"who": {"Ada"}, "site": {"nope"}}))
	if err == nil || !strings.Contains(err.Error(), "site") {
		t.Errorf("bad url: %v", err)
	}
}

func TestFormTextTypesRemoveControlAndBidiCharacters(t *testing.T) {
	const (
		esc = "\x1b[31m"
		rlo = "‮"
	)
	for _, tc := range []struct {
		typ, in, want string
	}{
		{"text", "Ada" + esc + "!", "Ada[31m!"},
		{"text", "a\x07b\x7fc\u0085d\u009be", "abcde"},
		{"text", "gnp" + rlo + "gpj.exe", "gnpgpj.exe"},
		{"text", "x⁦y⁩z", "xyz"},
		{"text", "tab\there", "tab\there"},
		{"text", "family \U0001F468‍\U0001F469‍\U0001F467", "family \U0001F468‍\U0001F469‍\U0001F467"},
		{"text", "ZWNJ‌ok", "ZWNJ‌ok"},
		{"textarea", "one\r\ntwo\x1b\rthree\tx", "one\ntwo\nthree\tx"},
		{"name", "Ada\x1b[2J", "Ada[2J"},
		{"email", "ada\x1b@example.com", "ada@example.com"},
		{"email", "ada@example.com" + rlo, "ada@example.com"},
		{"phone", "+47 22\x1b 33", "+47 22 33"},
		{"url", "https://example.com/‮a", "https://example.com/a"},
	} {
		ft := formType(t, tc.typ)
		got, err := ft.Normalize(fieldOf("f", nil), tc.in)
		if err != nil || got != tc.want {
			t.Errorf("%s %q = %q, %v; want %q", tc.typ, tc.in, got, err, tc.want)
		}
	}
}
