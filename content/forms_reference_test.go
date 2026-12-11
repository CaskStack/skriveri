package content_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func formField(config map[string]any) content.Field {
	return content.Field{Handle: "form", Type: content.FormReferenceFieldType, Config: config}
}

func TestFormFieldNormalize(t *testing.T) {
	ft, ok := content.NewFieldTypes().Get("form")
	if !ok {
		t.Fatal("the form field type is not registered")
	}
	f := formField(nil)
	for _, in := range []string{"contact", "survey_2", "a"} {
		got, err := ft.Normalize(f, in)
		if err != nil || got != in {
			t.Errorf("Normalize(%q) = %v, %v", in, got, err)
		}
	}
	if got, err := ft.Normalize(f, ""); err != nil || got != "" {
		t.Errorf(`Normalize("") = %v, %v; an empty value is no form`, got, err)
	}
	for _, tc := range []struct {
		in   any
		rule string
	}{
		{42, "type"},
		{[]string{"contact"}, "type"},
		{true, "type"},
		{"Contact Us", "handle"},
		{"contact/../x", "handle"},
		{"-contact", "handle"},
	} {
		_, err := ft.Normalize(f, tc.in)
		var fe *content.FieldError
		if !errors.As(err, &fe) || fe.Rule != tc.rule {
			t.Errorf("Normalize(%#v) = %v, want a field error with rule %q", tc.in, err, tc.rule)
		}
	}
	limited := formField(map[string]any{"forms": []any{"contact", "survey"}})
	if _, err := ft.Normalize(limited, "survey"); err != nil {
		t.Errorf("a listed form: %v", err)
	}
	_, err := ft.Normalize(limited, "newsletter")
	var fe *content.FieldError
	if !errors.As(err, &fe) || fe.Rule != "forms" || !strings.Contains(err.Error(), `"contact", "survey"`) {
		t.Errorf("a form outside the list: %v", err)
	}
}

func TestFormFieldSchemaAndConfig(t *testing.T) {
	ft, _ := content.NewFieldTypes().Get("form")
	s := ft.Schema(formField(nil))
	if s["type"] != "string" || s["pattern"] != `^[a-z0-9][a-z0-9_-]{0,63}$` || s["enum"] != nil {
		t.Errorf("Schema = %#v", s)
	}
	s = ft.Schema(formField(map[string]any{"forms": []any{"contact", "survey"}}))
	if !reflect.DeepEqual(s["enum"], []any{"contact", "survey"}) {
		t.Errorf("Schema enum = %#v", s["enum"])
	}
	if d := ft.Describe(formField(nil)); !strings.Contains(d, "handle of one form") || !strings.Contains(d, "empty") {
		t.Errorf("Describe = %q", d)
	}
	if d := ft.Describe(formField(map[string]any{"forms": []string{"contact"}})); !strings.Contains(d, `one of "contact"`) {
		t.Errorf("Describe = %q", d)
	}
	for _, tc := range []struct {
		config map[string]any
		ok     bool
	}{
		{nil, true},
		{map[string]any{"forms": []any{"contact"}}, true},
		{map[string]any{"forms": []string{"contact", "survey"}}, true},
		{map[string]any{"forms": "contact"}, false},
		{map[string]any{"forms": []any{"contact", 3}}, false},
		{map[string]any{"forms": []any{"Not A Handle"}}, false},
		{map[string]any{"forms": []any{"contact", "contact"}}, false},
	} {
		err := ft.(content.ConfigChecker).CheckConfig(formField(tc.config))
		if (err == nil) != tc.ok {
			t.Errorf("CheckConfig(%v) = %v, want ok %v", tc.config, err, tc.ok)
		}
	}
}

func TestFormFieldInBlueprint(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "pages", Fields: []content.Field{formField(nil)}}
	if err := bp.Check(types); err != nil {
		t.Fatal(err)
	}
	out, err := bp.Validate(types, map[string]any{"form": "contact"})
	if err != nil || out["form"] != "contact" {
		t.Errorf("Validate = %v, %v", out, err)
	}
	if _, err := bp.Validate(types, map[string]any{"form": "No Form"}); err == nil {
		t.Errorf("an invalid handle was accepted")
	}
	bad := &content.Blueprint{Handle: "pages", Fields: []content.Field{formField(map[string]any{"forms": 3})}}
	if err := bad.Check(types); err == nil {
		t.Errorf("a bad forms config passed Check")
	}
}
