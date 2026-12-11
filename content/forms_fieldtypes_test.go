package content_test

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/caskstack/skriveri/content"
)

func rng(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed*7+1)) }

func formType(t *testing.T, name string) content.FormFieldType {
	t.Helper()
	ft, ok := content.NewFormFieldTypes().Get(name)
	if !ok {
		t.Fatalf("form field type %q is not registered", name)
	}

	return ft
}

func fieldError(t *testing.T, err error) *content.FieldError {
	t.Helper()
	var fe *content.FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("want *FieldError, got %T: %v", err, err)
	}

	return fe
}

// planFormTypeNames are the form field types of the plan's section 4 table,
// sorted.
const planFormTypeNames = "banner,checkboxes,currency,date,dictionary,email,group,heading,image_choice,name,number,paragraph,phone,radio,ranking,rating,scale,select,spacer,text,textarea,time,toggle,upload,url,yes_no"

// normCase is a value given to Normalize: accepted as want, or refused with
// the rule (rule "" means accepted).
type normCase struct {
	in   any
	want any
	rule string
}

// runNormalize checks each case.
func runNormalize(t *testing.T, ft content.FormFieldType, f content.Field, cases []normCase) {
	t.Helper()
	for _, tc := range cases {
		out, err := ft.Normalize(f, tc.in)
		if tc.rule == "" {
			if err != nil || !reflect.DeepEqual(out, tc.want) {
				t.Errorf("%s: Normalize(%#v) = %#v, %v; want %#v", ft.Name(), tc.in, out, err, tc.want)
			}

			continue
		}
		var fe *content.FieldError
		if !errors.As(err, &fe) || fe.Rule != tc.rule {
			t.Errorf("%s: Normalize(%#v) = %#v, %v; want rule %s", ft.Name(), tc.in, out, err, tc.rule)
		} else if fe.Message == "" {
			t.Errorf("%s: Normalize(%#v): empty message", ft.Name(), tc.in)
		}
	}
}

// checkConfigCases checks CheckConfig: each field is accepted when the
// problem is "", and refused with an error containing it otherwise.
func checkConfigCases(t *testing.T, ft content.FormFieldType, cases map[string]struct {
	config  map[string]any
	problem string
}) {
	t.Helper()
	cc, ok := ft.(content.ConfigChecker)
	if !ok {
		t.Fatalf("%s has no CheckConfig", ft.Name())
	}
	for name, tc := range cases {
		err := cc.CheckConfig(content.Field{Handle: "f", Type: ft.Name(), Config: tc.config})
		switch {
		case tc.problem == "" && err != nil:
			t.Errorf("%s/%s: %v", ft.Name(), name, err)
		case tc.problem != "" && (err == nil || !strings.Contains(err.Error(), tc.problem)):
			t.Errorf("%s/%s: got %v, want an error containing %q", ft.Name(), name, err, tc.problem)
		}
	}
}

// checkFake checks Fake over many seeds: the same generator gives the same
// value, Normalize accepts it and returns it unchanged, and it survives a
// JSON round trip. It returns whether Fake returned a value.
func checkFake(t *testing.T, ft content.FormFieldType, f content.Field) bool {
	t.Helper()
	produced := false
	for seed := uint64(0); seed < 300; seed++ {
		a := ft.Fake(f, rng(seed))
		b := ft.Fake(f, rng(seed))
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s: Fake is not deterministic for seed %d: %#v then %#v", ft.Name(), seed, a, b)
		}
		if a == nil {
			continue
		}
		produced = true
		n, err := ft.Normalize(f, a)
		if err != nil {
			t.Fatalf("%s: Normalize refused Fake's %#v (seed %d): %v", ft.Name(), a, seed, err)
		}
		if !reflect.DeepEqual(n, a) {
			t.Fatalf("%s: Normalize changed Fake's %#v to %#v", ft.Name(), a, n)
		}
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var back any
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if again, err := ft.Normalize(f, back); err != nil || !reflect.DeepEqual(again, a) {
			t.Fatalf("%s: %#v does not survive JSON: %#v, %v", ft.Name(), a, again, err)
		}
	}

	return produced
}

// config is shorthand for a field of a type with config.
func fieldOf(typ string, config map[string]any) content.Field {
	return content.Field{Handle: "f", Type: typ, Config: config}
}

type configCase = struct {
	config  map[string]any
	problem string
}

// TestEveryFormTypeIsComplete walks the registry: each type's name matches
// its key, it describes itself, and its Fake is deterministic and valid
// for a minimal field of its kind.
func TestEveryFormTypeIsComplete(t *testing.T) {
	r := content.NewFormFieldTypes()
	if got := strings.Join(r.Names(), ","); got != planFormTypeNames {
		t.Fatalf("registered: %s\nwant:       %s", got, planFormTypeNames)
	}
	minimal := map[string]map[string]any{
		"select": {"options": []any{"a", "b"}}, "radio": {"options": []any{"a", "b"}},
		"checkboxes": {"options": []any{"a", "b"}}, "ranking": {"options": []any{"a", "b", "c"}},
		"image_choice": {"options": []any{map[string]any{"value": "a", "image": "x/a.jpg"}}},
		"dictionary":   {"dictionary": "countries"},
	}
	for _, name := range r.Names() {
		ft, _ := r.Get(name)
		if ft.Name() != name {
			t.Errorf("%s: Name() = %q", name, ft.Name())
		}
		f := fieldOf(name, minimal[name])
		if cc, ok := ft.(content.ConfigChecker); ok {
			if err := cc.CheckConfig(f); err != nil {
				t.Errorf("%s: a minimal field is refused: %v", name, err)
			}
		}
		if ft.Describe(f) == "" || ft.Schema(f) == nil {
			t.Errorf("%s: Describe or Schema is empty", name)
		}
		if !ft.Input() {
			if ft.Fake(f, rng(1)) != nil || ft.Coerce(f, []string{"x"}) != nil {
				t.Errorf("%s: a layout type has a value", name)
			}

			continue
		}
		checkFake(t, ft, f)
		// Every input type reads nothing as no value, or as false.
		if v := ft.Coerce(f, nil); v != nil && v != false {
			t.Errorf("%s: Coerce(nil) = %#v", name, v)
		}
		if ft.Display(f, nil) != "" {
			t.Errorf("%s: Display(nil) = %q", name, ft.Display(f, nil))
		}
	}
}

func TestFormFieldTypesRegistry(t *testing.T) {
	r := content.NewFormFieldTypes()
	if got := strings.Join(r.Names(), ","); got != planFormTypeNames {
		t.Errorf("built-ins: %s", got)
	}
	var nilReg *content.FormFieldTypes
	if _, ok := nilReg.Get("text"); ok || nilReg.Names() != nil {
		t.Errorf("nil registry has types")
	}
	if _, ok := r.Get("nonesuch"); ok {
		t.Errorf("found a type that is not there")
	}
	// Registries are values: a type added to one is not in another.
	r.Register(shoutType{})
	if _, ok := r.Get("shout"); !ok {
		t.Fatalf("Register")
	}
	if _, ok := content.NewFormFieldTypes().Get("shout"); ok {
		t.Errorf("registries share state")
	}
	// A registered type works in a form, and replaces one of the same name.
	f := &content.Form{Handle: "f", Sections: []content.FormSection{{Fields: []content.FormField{{Field: content.Field{Handle: "a", Type: "shout"}}}}}}
	if err := f.Check(r); err != nil {
		t.Fatal(err)
	}
	out, err := f.Validate(r, map[string]any{"a": "hi"})
	if err != nil || out["a"] != "HI" {
		t.Errorf("got %v, %v", out, err)
	}
	if err := f.Check(content.NewFormFieldTypes()); err == nil {
		t.Errorf("an unregistered type passed Check")
	}
	r.Register(shoutType{name: "text"})
	if ft, _ := r.Get("text"); ft.Name() != "text" || ft.(shoutType).name != "text" {
		t.Errorf("Register did not replace")
	}
}

type shoutType struct{ name string }

func (s shoutType) Name() string {
	if s.name != "" {
		return s.name
	}
	return "shout"
}
func (shoutType) Describe(content.Field) string       { return "text" }
func (shoutType) Schema(content.Field) map[string]any { return map[string]any{"type": "string"} }
func (shoutType) Input() bool                         { return true }
func (shoutType) Normalize(_ content.Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, content.Invalid("type", "must be text")
	}
	return strings.ToUpper(s), nil
}
func (shoutType) Coerce(_ content.Field, raw []string) any { return nil }
func (shoutType) Display(_ content.Field, v any) string    { return "" }
func (shoutType) Fake(_ content.Field, r *rand.Rand) any   { return "x" }

func TestFormTextType(t *testing.T) {
	ft := formType(t, "text")
	f := content.Field{Handle: "t", Type: "text"}
	if ft.Name() != "text" || !ft.Input() {
		t.Errorf("Name/Input")
	}
	if got := ft.Describe(f); got != "a single line of text of at most 10000 characters" {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(content.Field{Config: map[string]any{"max_length": 20}}); got != "a single line of text of at most 20 characters" {
		t.Errorf("Describe with max: %s", got)
	}

	for _, tc := range []struct {
		in   any
		want any
	}{
		{"Ada", "Ada"},
		{"  Ada Lovelace \t", "Ada Lovelace"},
		{"", ""},
		{"   ", ""},
		{"Ada\n", "Ada"}, // a trailing line break is trimmed, not refused
		{"é世界😀", "é世界😀"},
	} {
		out, err := ft.Normalize(f, tc.in)
		if err != nil || out != tc.want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", tc.in, out, err, tc.want)
		}
	}
	for _, tc := range []struct {
		in   any
		rule string
	}{
		{"a\nb", "single_line"},
		{"a\r\nb", "single_line"},
		{"a\rb", "single_line"},
		{5, "type"},
		{nil, "type"},
		{true, "type"},
		{[]string{}, "type"},
		{"a\x00b", "type"},
		{"bad\xffxx", "type"},
	} {
		_, err := ft.Normalize(f, tc.in)
		if err == nil || fieldError(t, err).Rule != tc.rule {
			t.Errorf("Normalize(%#v): got %v, want rule %s", tc.in, err, tc.rule)
		}
	}

	// The default cap is 10,000 characters, counted as characters.
	ok := strings.Repeat("é", 10000)
	if _, err := ft.Normalize(f, ok); err != nil {
		t.Errorf("10000 characters: %v", err)
	}
	_, err := ft.Normalize(f, ok+"é")
	fe := fieldError(t, err)
	if fe.Rule != "max_length" || fe.Params["max"] != int64(10000) || !strings.Contains(fe.Message, "at most 10000 characters; got 10001") {
		t.Errorf("over the cap: %+v", fe)
	}
	// A max_length of its own replaces the cap, up or down.
	short := content.Field{Handle: "t", Type: "text", Config: map[string]any{"max_length": 3}}
	if _, err := ft.Normalize(short, "abcd"); err == nil || fieldError(t, err).Params["max"] != int64(3) {
		t.Errorf("max_length 3: %v", err)
	}
	if _, err := ft.Normalize(short, "abc"); err != nil {
		t.Errorf("max_length 3: %v", err)
	}
	long := content.Field{Handle: "t", Type: "text", Config: map[string]any{"max_length": 20000}}
	if _, err := ft.Normalize(long, strings.Repeat("a", 15000)); err != nil {
		t.Errorf("max_length 20000: %v", err)
	}

	if got := ft.Coerce(f, nil); got != nil {
		t.Errorf("Coerce(nil) = %v", got)
	}
	if got := ft.Coerce(f, []string{}); got != nil {
		t.Errorf("Coerce(empty) = %v", got)
	}
	if got := ft.Coerce(f, []string{" Ada ", "second"}); got != " Ada " {
		t.Errorf("Coerce = %q", got)
	}
	if got := ft.Coerce(f, []string{""}); got != "" {
		t.Errorf("Coerce(empty string) = %q", got)
	}
	if got := ft.Display(f, "Ada"); got != "Ada" {
		t.Errorf("Display = %q", got)
	}
	if got := ft.Display(f, nil); got != "" {
		t.Errorf("Display(nil) = %q", got)
	}
	if got := ft.Display(f, 5); got != "5" {
		t.Errorf("Display(5) = %q", got)
	}

	want := map[string]any{"type": "string", "maxLength": int64(10000), "pattern": `^[^\r\n]*$`}
	if got := ft.Schema(f); !reflect.DeepEqual(got, want) {
		t.Errorf("Schema = %v", got)
	}
	if got := ft.Schema(short)["maxLength"]; got != int64(3) {
		t.Errorf("Schema max = %v", got)
	}
}

func TestFormTextareaType(t *testing.T) {
	ft := formType(t, "textarea")
	f := content.Field{Handle: "m", Type: "textarea"}
	if !ft.Input() || ft.Name() != "textarea" {
		t.Errorf("Name/Input")
	}
	if got := ft.Describe(f); got != "text, which may span several lines of at most 10000 characters" {
		t.Errorf("Describe: %s", got)
	}
	// Browsers post CRLF; the value is stored with LF.
	out, err := ft.Normalize(f, "  one\r\ntwo\rthree\n\nfour \r\n")
	if err != nil || out != "one\ntwo\nthree\n\nfour" {
		t.Errorf("Normalize = %q, %v", out, err)
	}
	if _, err := ft.Normalize(f, 3); fieldError(t, err).Rule != "type" {
		t.Errorf("type: %v", err)
	}
	if _, err := ft.Normalize(f, "a\x00"); fieldError(t, err).Rule != "type" {
		t.Errorf("NUL: %v", err)
	}
	_, err = ft.Normalize(content.Field{Config: map[string]any{"max_length": 5}}, "abc\ndef")
	if fe := fieldError(t, err); fe.Rule != "max_length" || fe.Params["max"] != int64(5) {
		t.Errorf("max_length counts the line break: %+v", fe)
	}
	if _, err := ft.Normalize(f, strings.Repeat("a\n", 5000)); err != nil {
		t.Errorf("10000 characters with breaks: %v", err)
	}
	if got := ft.Coerce(f, []string{"a\r\nb"}); got != "a\r\nb" || ft.Coerce(f, nil) != nil {
		t.Errorf("Coerce = %v", got)
	}
	if got := ft.Display(f, "a\nb"); got != "a\nb" {
		t.Errorf("Display keeps line breaks: %q", got)
	}
	got := ft.Schema(f)
	if _, has := got["pattern"]; has || got["type"] != "string" || got["maxLength"] != int64(10000) {
		t.Errorf("Schema = %v", got)
	}
}

func TestFormEmailType(t *testing.T) {
	ft := formType(t, "email")
	f := content.Field{Handle: "e", Type: "email"}
	if !ft.Input() || ft.Name() != "email" {
		t.Errorf("Name/Input")
	}
	if got := ft.Describe(f); got != `a single email address of at most 254 characters, such as "ada@example.com"` {
		t.Errorf("Describe: %s", got)
	}
	out, err := ft.Normalize(f, "  ada@example.com\t")
	if err != nil || out != "ada@example.com" {
		t.Errorf("Normalize = %q, %v", out, err)
	}
	if out, err := ft.Normalize(f, "  "); err != nil || out != "" {
		t.Errorf("blank: %q, %v", out, err)
	}
	for in, rule := range map[any]string{
		"Ada <ada@example.com>":               "email",
		"ada@example":                         "email",
		"ada":                                 "email",
		7:                                     "type",
		"ada@example.com\nBcc: x@example.com": "single_line",
	} {
		_, err := ft.Normalize(f, in)
		if err == nil || fieldError(t, err).Rule != rule {
			t.Errorf("Normalize(%#v): got %v, want rule %s", in, err, rule)
		}
	}
	if got := ft.Coerce(f, []string{"a@b.co", "x"}); got != "a@b.co" || ft.Coerce(f, nil) != nil {
		t.Errorf("Coerce = %v", got)
	}
	if got := ft.Display(f, "ada@example.com"); got != "ada@example.com" {
		t.Errorf("Display = %q", got)
	}
	if got := ft.Schema(f); !reflect.DeepEqual(got, map[string]any{"type": "string", "format": "email"}) {
		t.Errorf("Schema = %v", got)
	}
}

// TestFormTypesFake checks that fake values are valid, honour the field's
// limits, and are the same for the same generator.
func TestFormTypesFake(t *testing.T) {
	fields := map[string]content.Field{
		"text":     {Handle: "a", Type: "text"},
		"textarea": {Handle: "a", Type: "textarea"},
		"email":    {Handle: "a", Type: "email"},
	}
	for name, f := range fields {
		ft := formType(t, name)
		for seed := uint64(0); seed < 200; seed++ {
			v := ft.Fake(f, rng(seed))
			out, err := ft.Normalize(f, v)
			if err != nil || out != v {
				t.Fatalf("%s seed %d: fake %q normalises to %q, %v", name, seed, v, out, err)
			}
			if again := ft.Fake(f, rng(seed)); again != v {
				t.Fatalf("%s seed %d: %q then %q", name, seed, v, again)
			}
		}
		// One generator gives a deterministic sequence, and a varied one.
		a, b := rng(42), rng(42)
		seen := map[any]bool{}
		for i := 0; i < 30; i++ {
			x, y := ft.Fake(f, a), ft.Fake(f, b)
			if x != y {
				t.Fatalf("%s: sequences differ at %d: %q %q", name, i, x, y)
			}
			seen[x] = true
		}
		if len(seen) < 5 {
			t.Errorf("%s: only %d different values in 30", name, len(seen))
		}
	}
	// Limits are honoured.
	for _, name := range []string{"text", "textarea"} {
		ft := formType(t, name)
		f := content.Field{Handle: "a", Type: name, Config: map[string]any{"max_length": 12}}
		for seed := uint64(0); seed < 100; seed++ {
			v := ft.Fake(f, rng(seed)).(string)
			if utf8.RuneCountInString(v) > 12 || v == "" {
				t.Fatalf("%s seed %d: %q", name, seed, v)
			}
			if _, err := ft.Normalize(f, v); err != nil {
				t.Fatalf("%s seed %d: %q: %v", name, seed, v, err)
			}
		}
	}
	// A fake email is on a reserved example domain.
	em := formType(t, "email").Fake(fields["email"], rng(1)).(string)
	if !strings.HasSuffix(em, "@example.com") && !strings.HasSuffix(em, "@example.org") && !strings.HasSuffix(em, "@example.net") {
		t.Errorf("fake email %q", em)
	}
	// A multi-line fake has line breaks sometimes, and never in a text.
	multi := false
	for seed := uint64(0); seed < 50; seed++ {
		if strings.Contains(formType(t, "textarea").Fake(fields["textarea"], rng(seed)).(string), "\n") {
			multi = true
		}
		if strings.Contains(formType(t, "text").Fake(fields["text"], rng(seed)).(string), "\n") {
			t.Fatalf("text with a line break")
		}
	}
	if !multi {
		t.Errorf("a textarea never got a paragraph break")
	}
}

func TestFormLayoutTypes(t *testing.T) {
	for _, name := range []string{"heading", "paragraph", "banner", "spacer", "group"} {
		ft := formType(t, name)
		f := content.Field{Handle: "x", Type: name}
		if ft.Name() != name || ft.Input() {
			t.Errorf("%s: Name/Input", name)
		}
		if _, err := ft.Normalize(f, "x"); fieldError(t, err).Rule != "type" {
			t.Errorf("%s: Normalize takes a value: %v", name, err)
		}
		if ft.Coerce(f, []string{"x"}) != nil || ft.Display(f, "x") != "" || ft.Fake(f, rng(1)) != nil {
			t.Errorf("%s: Coerce/Display/Fake", name)
		}
		if ft.Describe(f) == "" || ft.Schema(f) == nil {
			t.Errorf("%s: Describe/Schema", name)
		}
		if cc, ok := ft.(content.ConfigChecker); !ok || cc.CheckConfig(f) != nil {
			t.Errorf("%s: no config is valid", name)
		}
	}
}

func TestFormFieldConfigChecks(t *testing.T) {
	check := func(typ string, cfg map[string]any) error {
		ft := formType(t, typ)
		return ft.(content.ConfigChecker).CheckConfig(content.Field{Handle: "x", Type: typ, Config: cfg})
	}
	for name, tc := range map[string]struct {
		typ  string
		cfg  map[string]any
		want string // "" for valid
	}{
		"text ok":            {"text", map[string]any{"max_length": 20, "placeholder": "Name", "autocomplete": "name", "width": "half"}, ""},
		"text max 0":         {"text", map[string]any{"max_length": 0}, `config "max_length" must be a positive whole number`},
		"text max negative":  {"text", map[string]any{"max_length": -1}, "positive whole number"},
		"text max text":      {"text", map[string]any{"max_length": "5"}, "positive whole number"},
		"text rows":          {"text", map[string]any{"rows": 3}, `config "rows" is not used by the "text" field type`},
		"text placeholder":   {"text", map[string]any{"placeholder": 5}, `config "placeholder" must be text`},
		"placeholder lines":  {"text", map[string]any{"placeholder": "a\nb"}, "one line"},
		"autocomplete":       {"text", map[string]any{"autocomplete": []any{"a"}}, `config "autocomplete" must be text`},
		"width":              {"text", map[string]any{"width": "third"}, `config "width" must be "full" or "half"`},
		"width full":         {"text", map[string]any{"width": "full"}, ""},
		"textarea rows":      {"textarea", map[string]any{"rows": 6, "max_length": 5000}, ""},
		"textarea rows 0":    {"textarea", map[string]any{"rows": 0}, `config "rows" must be a positive whole number`},
		"textarea bad":       {"textarea", map[string]any{"cols": 6}, `config "cols" is not used by the "textarea" field type; use one of "autocomplete", "max_length", "placeholder", "rows", "width"`},
		"email ok":           {"email", map[string]any{"placeholder": "you@example.com", "autocomplete": "email"}, ""},
		"email max_length":   {"email", map[string]any{"max_length": 20}, `config "max_length" is not used by the "email" field type`},
		"heading text":       {"heading", map[string]any{"text": "Hello"}, ""},
		"heading lines":      {"heading", map[string]any{"text": "a\nb"}, "one line"},
		"heading width":      {"heading", map[string]any{"width": "half"}, `config "width" is not used by the "heading" field type; use one of "text"`},
		"paragraph lines":    {"paragraph", map[string]any{"text": "a\n\nb"}, ""},
		"paragraph text int": {"paragraph", map[string]any{"text": 5}, `config "text" must be text`},
		"banner ok":          {"banner", map[string]any{"text": "Careful", "tone": "warning"}, ""},
		"banner tone":        {"banner", map[string]any{"tone": "danger"}, `config "tone" must be one of "info", "success", "warning"; got string "danger"`},
		"spacer config":      {"spacer", map[string]any{"height": 4}, "takes no config"},
		"group config":       {"group", map[string]any{"x": 1}, "takes no config"},
	} {
		err := check(tc.typ, tc.cfg)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}
