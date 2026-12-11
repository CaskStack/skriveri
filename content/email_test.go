package content_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestEmailFieldType(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "p", Fields: []content.Field{{Handle: "contact", Type: "email", Required: true}}}
	if err := bp.Check(types); err != nil {
		t.Fatal(err)
	}
	validate := func(v any) (any, *content.FieldError) {
		out, err := bp.Validate(types, map[string]any{"contact": v})
		if err != nil {
			var verr *content.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("got %T", err)
			}
			fe := verr.Errors[0]
			return nil, &fe
		}
		return out["contact"], nil
	}

	// Stored trimmed.
	for in, want := range map[string]string{
		"ada@example.com":               "ada@example.com",
		"  ada@example.com\t ":          "ada@example.com",
		"Ada.L+news@mail.example.co.uk": "Ada.L+news@mail.example.co.uk",
		"a@b.co":                        "a@b.co",
	} {
		if got, fe := validate(in); fe != nil || got != want {
			t.Errorf("%q: got %v, %v", in, got, fe)
		}
	}

	local := strings.Repeat("a", 64)
	atLimit := local + "@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 57) + ".com"
	if len(atLimit) != 254 {
		t.Fatalf("test address is %d", len(atLimit))
	}
	if _, fe := validate(atLimit); fe != nil {
		t.Errorf("254 characters: %v", fe)
	}
	over := validateOver(t, validate, atLimit+"m")
	if over.Rule != "max_length" || over.Params["max"] != 254 {
		t.Errorf("255 characters: %+v", over)
	}

	for in, rule := range map[string]string{
		"":                                      "required",
		"   ":                                   "required",
		"ada":                                   "email",
		"ada@example":                           "email",
		"ada@.example.com":                      "email",
		"ada@example.com.":                      "email",
		"ada@example..com":                      "email",
		"@example.com":                          "email",
		"ada@@example.com":                      "email",
		"ada example@example.com":               "email",
		"Ada Lovelace <ada@example.com>":        "email",
		"<ada@example.com>":                     "email",
		"ada@example.com (Ada)":                 "email",
		"ada@example.com, bob@example.com":      "email",
		`"Ada" <ada@example.com>`:               "email",
		"ada@example.com\nBcc: bob@example.com": "single_line",
		"ada@example.com\r\n":                   "email",
	} {
		_, fe := validate(in)
		if in == "ada@example.com\r\n" {
			// Trailing breaks are trimmed like other space.
			if fe != nil {
				t.Errorf("%q: %v", in, fe)
			}
			continue
		}
		if fe == nil || fe.Rule != rule {
			t.Errorf("%q: got %+v, want rule %s", in, fe, rule)
		}
	}
	if _, fe := validate(42); fe == nil || fe.Rule != "type" {
		t.Errorf("number: %+v", fe)
	}

	ft, _ := types.Get("email")
	f := content.Field{Handle: "contact", Type: "email"}
	if got := ft.Describe(f); got != `a single email address of at most 254 characters, such as "ada@example.com"` {
		t.Errorf("Describe: %s", got)
	}
	schema := ft.Schema(f)
	if schema["type"] != "string" || schema["format"] != "email" || len(schema) != 2 {
		t.Errorf("Schema: %v", schema)
	}
	props := bp.JSONSchema(types)["properties"].(map[string]any)["contact"].(map[string]any)
	if props["format"] != "email" || !strings.Contains(props["description"].(string), "a single email address") {
		t.Errorf("JSON Schema property: %v", props)
	}
}

func validateOver(t *testing.T, validate func(any) (any, *content.FieldError), v string) *content.FieldError {
	t.Helper()
	_, fe := validate(v)
	if fe == nil {
		t.Fatalf("%d characters passed", len(v))
	}
	return fe
}

func TestValidEmailAddress(t *testing.T) {
	for s, want := range map[string]bool{
		"ada@example.com":                       true,
		" ada@example.com":                      false, // not trimmed here
		"ada@example.com\n":                     false,
		"ada@localhost":                         false,
		"":                                      false,
		"é@example.com":                         true,
		"ada@exämple.com":                       true,
		"ada@例え.jp":                             true, // internationalised domains still work
		"ada@xn--n3h.com":                       true,
		"a@[127.0.0.1]":                         false,
		"a@127.0.0.1":                           false,
		"a@example.123":                         false,
		"a@-.com":                               false,
		"a@-a.com":                              false,
		"a@a-.com":                              false,
		"a@a..com":                              false,
		"a@.com":                                false,
		"a@example.com.":                        false,
		"a@" + strings.Repeat("a", 64) + ".com": false,
		"a@" + strings.Repeat("a", 63) + ".com": true,
		"a%b@example.com":                       false,
		"a!b@example.com":                       false,
		"a@b%c.com":                             false,
	} {
		if got := content.ValidEmailAddress(s); got != want {
			t.Errorf("%q: got %v", s, got)
		}
	}
}
