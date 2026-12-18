package content_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

const formSections = `title: Contact
submit_label: Send
store: true
honeypot: fax_number
honeypot_behavior: ignore
success: Thanks. We'll be in touch soon.
redirect: /thanks
retention_days: 90
access:
  close_at: 2027-01-31T23:59:00Z
  limit: 100
  limit_period: total
  closed_message: This form is closed.
  login_message: Sign in to use this form.
sections:
  - display: About you
    instructions: So we can reply.
    fields:
      - handle: name
        type: text
        display: Your name
        required: true
      - handle: email
        type: email
        display: Email
        instructions: We reply here.
        required: true
        config:
          placeholder: you@example.com
      - handle: company
        type: text
        display: Company
        if:
          match: all
          rules:
            - field: name
              is: equals
              value: sales
  - display: Your message
    if:
      match: any
      rules:
        - field: name
          is: not_empty
    fields:
      - handle: message
        type: textarea
        display: Message
        required: true
        config:
          max_length: 5000
          rows: 6
connections:
  email:
    - id: 01JEXAMPLE0000000000000000
      enabled: true
      reply_to:
        - field:email
      subject: New enquiry from {{name}}
      to:
        - hello@example.com
  webhook:
    - id: 01JEXAMPLE0000000000000001
      enabled: true
      url: https://example.com/hooks/contact
config:
  crm_list: abc123
`

const formFields = `title: Newsletter
fields:
  - handle: email
    type: email
    required: true
  - handle: topics
    type: group
    display: Topics
    fields:
      - handle: note
        type: text
`

func types() *content.FormFieldTypes { return content.NewFormFieldTypes() }

// validForm returns a small form that passes Check with the built-in types.
func validForm() *content.Form {
	return &content.Form{
		Handle: "contact",
		Title:  "Contact",
		Sections: []content.FormSection{{
			Fields: []content.FormField{
				{Field: content.Field{Handle: "name", Type: "text", Required: true}},
				{Field: content.Field{Handle: "email", Type: "email", Required: true}},
				{Field: content.Field{Handle: "message", Type: "textarea"}},
			},
		}},
	}
}

func problems(t *testing.T, err error) []string {
	t.Helper()
	var cerr *content.ConfigError
	if !errors.As(err, &cerr) {
		t.Fatalf("want *ConfigError, got %T: %v", err, err)
	}
	if cerr.Kind != content.KindForm {
		t.Errorf("Kind = %q", cerr.Kind)
	}

	return cerr.Problems
}

func hasProblem(ps []string, sub string) bool {
	for _, p := range ps {
		if strings.Contains(p, sub) {
			return true
		}
	}

	return false
}

func TestFormYAMLRoundTripSections(t *testing.T) {
	f, err := content.ParseForm("contact", []byte(formSections))
	if err != nil {
		t.Fatal(err)
	}
	if f.Handle != "contact" || f.Title != "Contact" || len(f.Sections) != 2 || len(f.Sections[0].Fields) != 3 {
		t.Fatalf("parsed: %+v", f)
	}
	if f.Access == nil || f.Access.Limit != 100 || !f.Access.CloseAt.Equal(time.Date(2027, 1, 31, 23, 59, 0, 0, time.UTC)) {
		t.Errorf("access: %+v", f.Access)
	}
	if got := f.Sections[0].Fields[2].If; got == nil || got.Rules[0].Field != "name" || got.Rules[0].Value != "sales" {
		t.Errorf("if: %+v", got)
	}
	if got := f.Connections["email"][0]["id"]; got != "01JEXAMPLE0000000000000000" {
		t.Errorf("connection id: %v", got)
	}
	out, err := f.EncodeYAML()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != formSections {
		t.Errorf("round trip changed the file:\n%s", out)
	}
	if err := f.Check(types()); err != nil {
		t.Errorf("Check: %v", err)
	}
}

func TestFormYAMLRoundTripFieldsShorthand(t *testing.T) {
	f, err := content.ParseForm("news", []byte(formFields))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Sections) != 1 || len(f.Sections[0].Fields) != 2 || f.Sections[0].Display != "" {
		t.Fatalf("sections: %+v", f.Sections)
	}
	if got := f.AllFields(); len(got) != 3 || got[2].Handle != "note" {
		t.Errorf("AllFields: %+v", got)
	}
	out, err := f.EncodeYAML()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != formFields {
		t.Errorf("round trip changed the file:\n%s", out)
	}
	// A clone is written the same way.
	out, _ = f.Clone().EncodeYAML()
	if string(out) != formFields {
		t.Errorf("clone:\n%s", out)
	}
	// A second section, or section text, can only be written as sections.
	g := f.Clone()
	g.Sections[0].Display = "Details"
	out, _ = g.EncodeYAML()
	if !strings.Contains(string(out), "sections:\n  - display: Details\n    fields:") || strings.Contains(string(out), "\nfields:") {
		t.Errorf("section text:\n%s", out)
	}
	h := f.Clone()
	h.Sections = append(h.Sections, content.FormSection{Fields: []content.FormField{{Field: content.Field{Handle: "x", Type: "text"}}}})
	out, _ = h.EncodeYAML()
	if !strings.HasPrefix(string(out), "title: Newsletter\nsections:\n") {
		t.Errorf("two sections:\n%s", out)
	}
	// A form written with sections stays that way, even with one plain one.
	s, err := content.ParseForm("s", []byte("sections:\n  - fields:\n      - handle: a\n        type: text\n"))
	if err != nil {
		t.Fatal(err)
	}
	out, _ = s.EncodeYAML()
	if !strings.HasPrefix(string(out), "sections:\n") {
		t.Errorf("sections spelling:\n%s", out)
	}
}

func TestFormEmptyEncodes(t *testing.T) {
	f, err := content.ParseForm("empty", nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.EncodeYAML()
	if err != nil || string(out) != "{}\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

func TestParseFormRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ handle, src, want string }{
		"unknown key":       {"f", "title: X\nbogus: 1\n", "bogus"},
		"unknown field key": {"f", "fields:\n  - handle: a\n    type: text\n    colour: red\n", "colour"},
		"unknown if key":    {"f", "fields:\n  - handle: a\n    type: text\n    if: {when: x}\n", "when"},
		"both spellings":    {"f", "fields:\n  - {handle: a, type: text}\nsections:\n  - fields: []\n", "both written"},
		"bad handle":        {"Bad Handle", "title: X\n", "handle"},
		"bad yaml":          {"f", "title: [\n", "yaml"},
		"bad redirect":      {"f", "redirect: https://evil.example\n", "redirect"},
	} {
		_, err := content.ParseForm(tc.handle, []byte(tc.src))
		var cerr *content.ConfigError
		if !errors.As(err, &cerr) || cerr.Kind != content.KindForm || !strings.Contains(strings.ToLower(err.Error()), tc.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestLoadForm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "contact.yaml")
	if err := os.WriteFile(path, []byte(formSections), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := content.LoadForm(path)
	if err != nil || f.Handle != "contact" {
		t.Fatalf("got %+v, %v", f, err)
	}
	bad := filepath.Join(dir, "broken.yaml")
	if err := os.WriteFile(bad, []byte("honeypot_behavior: maybe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = content.LoadForm(bad)
	var cerr *content.ConfigError
	if !errors.As(err, &cerr) || cerr.File != bad || cerr.Handle != "broken" {
		t.Errorf("got %v", err)
	}
	_, err = content.LoadForm(filepath.Join(dir, "missing.yaml"))
	if !errors.As(err, &cerr) || cerr.File == "" || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestFormCheckValid(t *testing.T) {
	if err := validForm().Check(types()); err != nil {
		t.Fatal(err)
	}
	// Without a registry only the structure is checked.
	f := validForm()
	f.Sections[0].Fields[0].Type = "nonesuch"
	if err := f.Check(nil); err != nil {
		t.Errorf("Check(nil): %v", err)
	}
}

func TestFormCheckRefusals(t *testing.T) {
	boolPtr := func(b bool) *bool { return &b }
	strPtr := func(s string) *string { return &s }
	field := func(handle, typ string) content.FormField {
		return content.FormField{Field: content.Field{Handle: handle, Type: typ}}
	}
	cond := func(rules ...content.ConditionRule) *content.Conditions {
		return &content.Conditions{Rules: rules}
	}
	rule := func(field, is string, value any) content.ConditionRule {
		return content.ConditionRule{Field: field, Is: is, Value: value}
	}
	// with returns the valid form changed by fn.
	with := func(fn func(f *content.Form)) *content.Form {
		f := validForm()
		fn(f)
		return f
	}
	first := func(f *content.Form) *content.FormField { return &f.Sections[0].Fields[0] }
	third := func(f *content.Form) *content.FormField { return &f.Sections[0].Fields[2] }

	for name, tc := range map[string]struct {
		form *content.Form
		want string
	}{
		"form handle": {with(func(f *content.Form) { f.Handle = "Bad Handle" }), "handle"},
		"field handle": {with(func(f *content.Form) { first(f).Handle = "Name!" }),
			`handle "Name!" is invalid: use 1-64 lowercase`},
		"empty handle": {with(func(f *content.Form) { first(f).Handle = "" }), "field 1: handle"},
		"duplicate handle": {with(func(f *content.Form) { third(f).Handle = "name" }),
			"handle is used more than once"},
		"duplicate in group": {with(func(f *content.Form) {
			g := field("details", "group")
			g.Fields = []content.FormField{field("name", "text")}
			f.Sections = append(f.Sections, content.FormSection{Fields: []content.FormField{g}})
		}), "handle is used more than once"},
		"missing type": {with(func(f *content.Form) { first(f).Type = "" }), "type is required"},
		"unknown type": {with(func(f *content.Form) { first(f).Type = "nonesuch" }),
			`unknown type "nonesuch"; use one of banner, checkboxes, currency,`},
		"bad max_length": {with(func(f *content.Form) { first(f).Config = map[string]any{"max_length": "ten"} }),
			`config "max_length" must be a positive whole number`},
		"unknown config key": {with(func(f *content.Form) { first(f).Config = map[string]any{"colour": "red"} }),
			`config "colour" is not used by the "text" field type; use one of "autocomplete", "max_length", "placeholder", "width"`},
		"bad width": {with(func(f *content.Form) { first(f).Config = map[string]any{"width": "wide"} }),
			`config "width" must be "full" or "half"`},
		"bad tone": {with(func(f *content.Form) {
			b := field("note", "banner")
			b.Config = map[string]any{"tone": "loud"}
			f.Sections[0].Fields = append(f.Sections[0].Fields, b)
		}), `config "tone" must be one of "info", "success", "warning"`},
		"required layout": {with(func(f *content.Form) {
			h := field("intro", "heading")
			h.Required = true
			f.Sections[0].Fields = append(f.Sections[0].Fields, h)
		}), "takes no value, so it cannot be required"},
		"fields on non-group": {with(func(f *content.Form) { first(f).Fields = []content.FormField{field("x", "text")} }),
			"only a group has fields"},
		"honeypot collision": {with(func(f *content.Form) { first(f).Handle = "fax_number" }),
			"honeypot name"},
		"custom honeypot collision": {with(func(f *content.Form) {
			f.Honeypot = strPtr("website")
			first(f).Handle = "website"
		}), "honeypot name"},
		"reserved handle":      {with(func(f *content.Form) { first(f).Handle = "_token" }), `"_token"`},
		"reserved form handle": {with(func(f *content.Form) { first(f).Handle = "_form" }), `"_form"`},
		"reserved id handle":   {with(func(f *content.Form) { first(f).Handle = "id" }), `"id" is reserved for the form itself`},
		"reserved date handle": {with(func(f *content.Form) { first(f).Handle = "date" }), `"date" is reserved for the form itself`},
		"bad honeypot":         {with(func(f *content.Form) { f.Honeypot = strPtr("Bad Name") }), "honeypot"},
		"condition unknown field": {with(func(f *content.Form) { third(f).If = cond(rule("nonesuch", "equals", "x")) }),
			`field "nonesuch" is not an input field of the form: name a field above it; use one of name, email`},
		"condition later field": {with(func(f *content.Form) { first(f).If = cond(rule("message", "equals", "x")) }),
			`field "message" comes later in the form, or is the field itself`},
		"condition on itself": {with(func(f *content.Form) { third(f).If = cond(rule("message", "empty", nil)) }),
			"or is the field itself"},
		"condition on layout": {with(func(f *content.Form) {
			f.Sections[0].Fields = []content.FormField{field("intro", "heading"), {Field: content.Field{Handle: "a", Type: "text"}, If: cond(rule("intro", "empty", nil))}}
		}), "takes no value"},
		"condition on group": {with(func(f *content.Form) {
			g := field("details", "group")
			g.Fields = []content.FormField{{Field: content.Field{Handle: "a", Type: "text"}, If: cond(rule("details", "empty", nil))}}
			f.Sections[0].Fields = []content.FormField{g}
		}), "takes no value"},
		"condition unknown operator": {with(func(f *content.Form) { third(f).If = cond(rule("name", "like", "x")) }),
			`operator "like" is unknown: use one of equals, not, contains, not_contains, empty, not_empty, greater_than, less_than, one_of`},
		"condition no operator": {with(func(f *content.Form) { third(f).If = cond(rule("name", "", "x")) }), "is is required"},
		"condition no field":    {with(func(f *content.Form) { third(f).If = cond(rule("", "empty", nil)) }), "field is required"},
		"condition no value":    {with(func(f *content.Form) { third(f).If = cond(rule("name", "equals", nil)) }), `operator "equals" needs a value`},
		"condition one_of scalar": {with(func(f *content.Form) { third(f).If = cond(rule("name", "one_of", "a")) }),
			`operator "one_of" needs a list of values`},
		"condition greater_than bool": {with(func(f *content.Form) { third(f).If = cond(rule("name", "greater_than", true)) }),
			"not true or false"},
		"condition no rules": {with(func(f *content.Form) { third(f).If = &content.Conditions{} }), "rules is empty"},
		"condition bad match": {with(func(f *content.Form) {
			third(f).If = &content.Conditions{Match: "some", Rules: []content.ConditionRule{rule("name", "empty", nil)}}
		}), `match is "some"`},
		"section condition later": {with(func(f *content.Form) {
			f.Sections[0].If = cond(rule("name", "empty", nil))
		}), "section 1: if: rule 1: field \"name\" comes later"},
		"spam without store": {with(func(f *content.Form) {
			f.HoneypotBehavior = "spam"
			f.Store = boolPtr(false)
		}), "needs store: true"},
		"bad behavior":  {with(func(f *content.Form) { f.HoneypotBehavior = "block" }), `honeypot_behavior "block" is invalid: use "ignore"`},
		"retention":     {with(func(f *content.Form) { f.RetentionDays = -1 }), "retention_days is -1"},
		"limit":         {with(func(f *content.Form) { f.Access = &content.FormAccess{Limit: -3} }), "limit is -3"},
		"limit period":  {with(func(f *content.Form) { f.Access = &content.FormAccess{LimitPeriod: "year"} }), `limit_period "year" is invalid: use one of total, day, week, month`},
		"redirect abs":  {with(func(f *content.Form) { f.Redirect = "https://evil.example/" }), "not a local path"},
		"redirect //":   {with(func(f *content.Form) { f.Redirect = "//evil.example" }), "not a local path"},
		"redirect rel":  {with(func(f *content.Form) { f.Redirect = "thanks" }), "not a local path"},
		"redirect \\":   {with(func(f *content.Form) { f.Redirect = `/\evil.example` }), "not a local path"},
		"redirect crlf": {with(func(f *content.Form) { f.Redirect = "/a\r\nSet-Cookie: x=1" }), "not a local path"},
		"redirect js":   {with(func(f *content.Form) { f.Redirect = "javascript:alert(1)" }), "not a local path"},
		"connection no id": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"to": "a@example.com"}}}
		}), "connection email[0]: id is required"},
		"connection bad id": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a b"}}}
		}), `id "a b" is invalid`},
		"connection id type": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": 5}}}
		}), "id must be text"},
		"connection duplicate id": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a"}}, "webhook": {{"id": "a"}}}
		}), `id "a" is already used by connection email[0]`},
		"connection duplicate id same connector": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a"}, {"id": "a"}}}
		}), `id "a" is already used`},
		"connector handle": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"My Mail": {{"id": "a"}}}
		}), `"My Mail" is not a valid connector handle`},
		"connection enabled": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a", "enabled": "yes"}}}
		}), "enabled must be true or false"},
		"connection condition field": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a", "if": map[string]any{"rules": []any{map[string]any{"field": "nonesuch", "is": "empty"}}}}}}
		}), `connection email[0]: if: rule 1: field "nonesuch"`},
		"connection condition shape": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a", "if": "always"}}}
		}), "if: must be an object"},
		"connection condition key": {with(func(f *content.Form) {
			f.Connections = map[string][]map[string]any{"email": {{"id": "a", "if": map[string]any{"when": 1}}}}
		}), `unknown key "when"`},
	} {
		if tc.form == nil {
			continue
		}
		err := tc.form.Check(types())
		if err == nil {
			t.Errorf("%s: want a problem containing %q, got none", name, tc.want)
			continue
		}
		ps := problems(t, err)
		if !hasProblem(ps, tc.want) {
			t.Errorf("%s: want a problem containing %q, got %q", name, tc.want, ps)
		}
	}
}

func TestFormCheckAcceptsValidRedirectsAndConnections(t *testing.T) {
	f := validForm()
	for _, r := range []string{"", "/", "/thanks", "/a/b?c=d#e", "/caf%C3%A9"} {
		f.Redirect = r
		if err := f.Check(types()); err != nil {
			t.Errorf("redirect %q: %v", r, err)
		}
	}
	f.Connections = map[string][]map[string]any{"email": {{
		"id": "01JEXAMPLE0000000000000000", "enabled": false,
		"if": map[string]any{"match": "any", "rules": []any{map[string]any{"field": "name", "is": "equals", "value": "x"}}},
	}}}
	if err := f.Check(types()); err != nil {
		t.Errorf("connections: %v", err)
	}
	c, err := content.ConnectionConditions(f.Connections["email"][0])
	if err != nil || c == nil || c.Match != "any" || len(c.Rules) != 1 || c.Rules[0].Field != "name" {
		t.Errorf("ConnectionConditions: %+v, %v", c, err)
	}
	if c, err := content.ConnectionConditions(map[string]any{"id": "a"}); c != nil || err != nil {
		t.Errorf("none: %+v, %v", c, err)
	}
}

func TestFormCheckReportsEveryProblem(t *testing.T) {
	f := validForm()
	f.Handle = "Bad"
	f.RetentionDays = -1
	f.Redirect = "//x"
	f.Sections[0].Fields[0].Type = "nonesuch"
	err := f.Check(types())
	ps := problems(t, err)
	if len(ps) != 4 {
		t.Errorf("want 4 problems, got %q", ps)
	}
	if !strings.HasPrefix(err.Error(), `skriveri: form "Bad" is invalid: `) {
		t.Errorf("message: %v", err)
	}
	// Encoding refuses an invalid form too.
	if _, err := f.EncodeYAML(); err == nil {
		t.Errorf("EncodeYAML accepted an invalid form")
	}
}

func TestFormAccessors(t *testing.T) {
	f := &content.Form{Handle: "x"}
	if !f.Stores() || f.HoneypotName() != content.DefaultHoneypot || f.SavesSpam() ||
		f.SubmitText() != "Submit" || f.SuccessMessage() != "Thanks. Your submission has been received." {
		t.Errorf("defaults: %v %q %v %q %q", f.Stores(), f.HoneypotName(), f.SavesSpam(), f.SubmitText(), f.SuccessMessage())
	}
	no, off := false, ""
	f = &content.Form{Handle: "x", Store: &no, Honeypot: &off, HoneypotBehavior: "spam", SubmitLabel: "Send", Success: "Done."}
	if f.Stores() || f.HoneypotName() != "" || !f.SavesSpam() || f.SubmitText() != "Send" || f.SuccessMessage() != "Done." {
		t.Errorf("set: %v %q %v %q %q", f.Stores(), f.HoneypotName(), f.SavesSpam(), f.SubmitText(), f.SuccessMessage())
	}
	// "" is written, so that a form can say its honeypot is off.
	g := &content.Form{Handle: "x", Honeypot: &off}
	out, err := g.EncodeYAML()
	if err != nil || string(out) != "honeypot: \"\"\n" {
		t.Errorf("got %q, %v", out, err)
	}
	back, err := content.ParseForm("x", out)
	if err != nil || back.Honeypot == nil || back.HoneypotName() != "" {
		t.Errorf("back: %+v, %v", back, err)
	}
}

func TestFormClone(t *testing.T) {
	f, err := content.ParseForm("contact", []byte(formSections))
	if err != nil {
		t.Fatal(err)
	}
	c := f.Clone()
	if !reflect.DeepEqual(f, c) {
		t.Fatalf("clone differs:\n%+v\n%+v", f, c)
	}
	c.Sections[0].Fields[0].Config = map[string]any{"max_length": 1}
	c.Sections[0].Fields[2].If.Rules[0].Value = "changed"
	c.Sections[1].If.Rules[0].Is = "empty"
	c.Connections["email"][0]["id"] = "changed"
	c.Connections["email"][0]["to"].([]any)[0] = "changed"
	c.Config["crm_list"] = "changed"
	c.Access.Limit = 1
	closeAt := c.Access.CloseAt
	*closeAt = time.Time{}
	if err := f.Check(nil); err != nil {
		t.Fatal(err)
	}
	out, _ := f.EncodeYAML()
	if string(out) != formSections {
		t.Errorf("original changed through the clone:\n%s", out)
	}
	if (*content.Form)(nil).Clone() != nil {
		t.Errorf("nil clone")
	}
}

func TestFormFieldsAndBlueprint(t *testing.T) {
	f := &content.Form{
		Handle: "survey", Title: "Survey",
		Sections: []content.FormSection{
			{Fields: []content.FormField{
				{Field: content.Field{Handle: "intro", Type: "heading", Config: map[string]any{"text": "Hello"}}},
				{Field: content.Field{Handle: "who", Type: "text", Required: true}},
				{Field: content.Field{Handle: "box", Type: "group"}, Fields: []content.FormField{
					{Field: content.Field{Handle: "inner", Type: "text", Required: true}},
					{Field: content.Field{Handle: "inner_cond", Type: "text", Required: true}, If: &content.Conditions{Rules: []content.ConditionRule{{Field: "who", Is: "not_empty"}}}},
				}},
			}},
			{If: &content.Conditions{Rules: []content.ConditionRule{{Field: "who", Is: "not_empty"}}}, Fields: []content.FormField{
				{Field: content.Field{Handle: "later", Type: "textarea", Required: true}},
			}},
		},
	}
	var all, inputs []string
	for _, ff := range f.AllFields() {
		all = append(all, ff.Handle)
	}
	for _, ff := range f.InputFields(types()) {
		inputs = append(inputs, ff.Handle)
	}
	if got := strings.Join(all, ","); got != "intro,who,box,inner,inner_cond,later" {
		t.Errorf("AllFields: %s", got)
	}
	if got := strings.Join(inputs, ","); got != "who,inner,inner_cond,later" {
		t.Errorf("InputFields: %s", got)
	}
	bp := f.Blueprint(types())
	if bp.Handle != "survey" || bp.Title != "Survey" || len(bp.Fields) != 4 {
		t.Fatalf("Blueprint: %+v", bp)
	}
	req := map[string]bool{}
	for _, fld := range bp.Fields {
		req[fld.Handle] = fld.Required
	}
	if !req["who"] || !req["inner"] || req["inner_cond"] || req["later"] {
		t.Errorf("required in the blueprint: %v", req)
	}
	// The blueprint does not share the form's config.
	bp.Fields[0].Config = map[string]any{"x": 1}
	if err := bp.Check(content.NewFieldTypes()); err != nil && !strings.Contains(err.Error(), "type") {
		t.Logf("blueprint check: %v", err)
	}
	schema := bp.JSONSchema(content.NewFieldTypes())
	props, _ := schema["properties"].(map[string]any)
	if _, ok := props["intro"]; ok || len(props) != 4 {
		t.Errorf("schema properties: %v", props)
	}
}

func TestVisibleDropsHiddenFields(t *testing.T) {
	f, err := content.ParseForm("f", []byte(`sections:
  - fields:
      - {handle: topic, type: text}
      - handle: company
        type: text
        required: true
        if: {rules: [{field: topic, is: equals, value: sales}]}
      - handle: size
        type: text
        required: true
        if: {rules: [{field: company, is: not_empty}]}
      - handle: box
        type: group
        if: {rules: [{field: topic, is: equals, value: other}]}
        fields:
          - {handle: detail, type: text, required: true}
  - display: Extra
    if: {rules: [{field: topic, is: equals, value: extra}]}
    fields:
      - {handle: extra_note, type: text, required: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	handles := func(data map[string]any) string {
		var hs []string
		for _, ff := range f.Visible(types(), data) {
			hs = append(hs, ff.Handle)
		}
		return strings.Join(hs, ",")
	}
	for name, tc := range map[string]struct {
		data map[string]any
		want string
	}{
		"nothing":           {nil, "topic"},
		"sales":             {map[string]any{"topic": "sales"}, "topic,company"},
		"sales and company": {map[string]any{"topic": "sales", "company": "Acme"}, "topic,company,size"},
		"other":             {map[string]any{"topic": "other"}, "topic,detail"},
		"extra section":     {map[string]any{"topic": "extra"}, "topic,extra_note"},
		// A hidden field's stale value never opens another field.
		"stale": {map[string]any{"topic": "x", "company": "Acme"}, "topic"},
		// Conditions see normalised values, as Validate does.
		"trailing space": {map[string]any{"topic": "sales "}, "topic,company"},
	} {
		if got := handles(tc.data); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
}

func TestFormValidate(t *testing.T) {
	f, err := content.ParseForm("contact", []byte(`sections:
  - fields:
      - {handle: name, type: text, required: true, config: {max_length: 10}}
      - {handle: email, type: email, required: true}
      - {handle: topic, type: text}
      - handle: company
        type: text
        required: true
        if: {rules: [{field: topic, is: equals, value: sales}]}
      - handle: team
        type: group
        fields:
          - {handle: nickname, type: text}
          - {handle: note, type: textarea}
  - if: {rules: [{field: topic, is: equals, value: extra}]}
    fields:
      - {handle: extra, type: text, required: true}
`))
	if err != nil {
		t.Fatal(err)
	}
	ts := types()

	// Valid: values are normalised, empty and hidden ones dropped, groups flat.
	out, err := f.Validate(ts, map[string]any{
		"name":     "  Ada ",
		"email":    "ada@example.com ",
		"topic":    "help",
		"company":  "ignored: hidden",
		"extra":    "ignored: hidden section",
		"nickname": "",
		"note":     "line one\r\nline two\r\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "Ada", "email": "ada@example.com", "topic": "help", "note": "line one\nline two"}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("got %v, want %v", out, want)
	}

	// Required, shown by a condition.
	_, err = f.Validate(ts, map[string]any{"name": "Ada", "email": "ada@example.com", "topic": "sales"})
	var verr *content.ValidationError
	if !errors.As(err, &verr) || verr.Form != "contact" || len(verr.Errors) != 1 || verr.For("company").Rule != "required" {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), `skriveri: form "contact" is invalid: 1 problem: company: is required`) {
		t.Errorf("message: %v", err)
	}

	// Every problem at once, in form order, then unknown keys sorted.
	_, err = f.Validate(ts, map[string]any{
		"name":  "A name that is too long",
		"email": "not an address",
		"topic": "sales",
		"zeta":  1, "alpha": 2, "note": 5, "extra": "hidden",
	})
	if !errors.As(err, &verr) {
		t.Fatalf("got %v", err)
	}
	var got []string
	for _, fe := range verr.Errors {
		got = append(got, fe.Field+":"+fe.Rule)
	}
	if g := strings.Join(got, " "); g != "name:max_length email:email company:required note:type alpha:unknown zeta:unknown" {
		t.Errorf("problems: %s", g)
	}
	if verr.Form != "contact" || verr.For("name").Params["max"] != int64(10) {
		t.Errorf("verr: %+v", verr)
	}
	if !strings.Contains(verr.For("alpha").Message, `is not a field of form "contact"; remove it or use one of: name, email, topic, company, nickname, note, extra`) {
		t.Errorf("unknown message: %s", verr.For("alpha").Message)
	}

	// Required with whitespace only, and nil values.
	_, err = f.Validate(ts, map[string]any{"name": "   ", "email": nil})
	if !errors.As(err, &verr) || verr.For("name").Rule != "required" || verr.For("email").Rule != "required" {
		t.Errorf("got %v", err)
	}
	if !strings.Contains(verr.For("name").Message, "must not be empty") {
		t.Errorf("name: %s", verr.For("name").Message)
	}

	// A layout field's handle is not a key a submission may carry.
	g := &content.Form{Handle: "g", Sections: []content.FormSection{{Fields: []content.FormField{
		{Field: content.Field{Handle: "intro", Type: "heading"}},
		{Field: content.Field{Handle: "box", Type: "group"}, Fields: []content.FormField{{Field: content.Field{Handle: "a", Type: "text"}}}},
	}}}}
	if _, err := g.Validate(ts, map[string]any{"intro": "x"}); !errors.As(err, &verr) || verr.For("intro").Rule != "unknown" {
		t.Errorf("layout key: %v", err)
	}
	if _, err := g.Validate(ts, map[string]any{"box": "x"}); !errors.As(err, &verr) || verr.For("box").Rule != "unknown" {
		t.Errorf("group key: %v", err)
	}
	// Hidden field keys are known, so they are dropped, not refused.
	if out, err := f.Validate(ts, map[string]any{"name": "Ada", "email": "a@b.co", "company": "x"}); err != nil || len(out) != 2 {
		t.Errorf("hidden key: %v, %v", out, err)
	}
	// An unregistered type is reported, not skipped.
	h := &content.Form{Handle: "h", Sections: []content.FormSection{{Fields: []content.FormField{{Field: content.Field{Handle: "a", Type: "nonesuch"}}}}}}
	if _, err := h.Validate(ts, nil); !errors.As(err, &verr) || verr.For("a").Rule != "field_type" {
		t.Errorf("unregistered: %v", err)
	}
	// A form with no data and nothing required is valid and empty.
	if out, err := (&content.Form{Handle: "e"}).Validate(ts, nil); err != nil || len(out) != 0 {
		t.Errorf("empty: %v, %v", out, err)
	}
}

func TestFormValidateConditionsSeeNormalisedValues(t *testing.T) {
	f, err := content.ParseForm("f", []byte(`fields:
  - {handle: choice, type: text}
  - handle: more
    type: text
    required: true
    if: {rules: [{field: choice, is: equals, value: yes}]}
`))
	if err != nil {
		t.Fatal(err)
	}
	// "  yes " trims to "yes", so the second field applies and is required.
	_, err = f.Validate(types(), map[string]any{"choice": "  yes "})
	var verr *content.ValidationError
	if !errors.As(err, &verr) || verr.For("more") == nil {
		t.Errorf("got %v", err)
	}
	// A value that fails its type still counts for conditions: all the
	// problems are reported at once.
	_, err = f.Validate(types(), map[string]any{"choice": "yes\nyes"})
	if !errors.As(err, &verr) || verr.For("choice") == nil {
		t.Errorf("got %v", err)
	}
}

func TestFormData(t *testing.T) {
	f, err := content.ParseForm("f", []byte(`fields:
  - {handle: name, type: text}
  - {handle: bio, type: textarea}
  - {handle: intro, type: heading}
  - handle: box
    type: group
    fields:
      - {handle: email, type: email}
      - {handle: other, type: text}
`))
	if err != nil {
		t.Fatal(err)
	}
	got := f.FormData(types(), map[string][]string{
		"name":       {"Ada", "ignored second"},
		"bio":        {"Hi"},
		"email":      {" ada@example.com "},
		"intro":      {"layout fields take nothing"},
		"box":        {"nor do groups"},
		"_token":     {"abc"},
		"fax_number": {""},
		"unknown":    {"x"},
	})
	want := map[string]any{"name": "Ada", "bio": "Hi", "email": " ada@example.com "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := f.FormData(types(), nil); len(got) != 0 {
		t.Errorf("none posted: %v", got)
	}
	// An unregistered type keeps its first value, so Validate can say why.
	g := &content.Form{Handle: "g", Sections: []content.FormSection{{Fields: []content.FormField{{Field: content.Field{Handle: "a", Type: "nonesuch"}}}}}}
	if got := g.FormData(types(), map[string][]string{"a": {"x"}}); got["a"] != "x" {
		t.Errorf("unregistered: %v", got)
	}
}

func TestFormTokens(t *testing.T) {
	if got := content.FormTokens("Hi {{name}}, {{ email }} and {{name}} again {{Bad}} {{ }} {{a b}}"); !reflect.DeepEqual(got, []string{"name", "email"}) {
		t.Errorf("FormTokens: %q", got)
	}
	if got := content.FormTokens("no tokens {{ }} {{Bad}} {{a b}} {x} {{}}"); got != nil {
		t.Errorf("none: %q", got)
	}
	display := map[string]string{"name": "Ada", "email": "ada@example.com", "message": "line 1\nline 2\r\n\tline 3"}
	if got := content.ExpandFormTokens("From {{name}} <{{ email }}>: {{message}}", display, false); got != "From Ada <ada@example.com>: line 1\nline 2\r\n\tline 3" {
		t.Errorf("multi-line: %q", got)
	}
	if got := content.ExpandFormTokens("From {{name}}: {{message}}", display, true); got != "From Ada: line 1 line 2 line 3" {
		t.Errorf("one line: %q", got)
	}
	// Unknown and empty tokens vanish; other text, braces and all, stays.
	if got := content.ExpandFormTokens("[{{missing}}] {{name}} {x} {{ NAME }}", display, false); got != "[] Ada {x} {{ NAME }}" {
		t.Errorf("unknown: %q", got)
	}
	// Header injection: a value cannot end the line, however it is spelled.
	evil := map[string]string{"name": "Ada\r\nBcc: spy@example.com x\u0085y\x00z"}
	got := content.ExpandFormTokens("Subject {{name}}", evil, true)
	if strings.ContainsAny(got, "\r\n \u0085\x00") || got != "Subject Ada Bcc: spy@example.com x y z" {
		t.Errorf("injection: %q", got)
	}
	// One-line values are cut at 200 characters, counted as characters.
	long := map[string]string{"name": strings.Repeat("é", 300)}
	got = content.ExpandFormTokens("{{name}}!", long, true)
	if got != strings.Repeat("é", 200)+"!" {
		t.Errorf("cap: %d characters", len([]rune(got)))
	}
	if got := content.ExpandFormTokens("{{name}}", long, false); len([]rune(got)) != 300 {
		t.Errorf("no cap without oneLine: %d", len([]rune(got)))
	}
	// The cap is per value: two values of 200 are both kept.
	two := map[string]string{"a": strings.Repeat("x", 250), "b": strings.Repeat("y", 250)}
	if got := content.ExpandFormTokens("{{a}}{{b}}", two, true); len(got) != 400 {
		t.Errorf("per value: %d", len(got))
	}
	// Trailing space left by the cut is trimmed.
	sp := map[string]string{"a": strings.Repeat("x", 199) + " " + strings.Repeat("y", 10)}
	if got := content.ExpandFormTokens("{{a}}", sp, true); got != strings.Repeat("x", 199) {
		t.Errorf("trim after cut: %q", got)
	}
}

func TestSubmission(t *testing.T) {
	now := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	s := &content.Submission{
		ID: content.NewID(), Form: "contact", Status: content.SubmissionSubmitted, CreatedAt: now,
		Data: map[string]any{"name": "Ada", "tags": []string{"a"}},
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if s.Spam() {
		t.Errorf("submitted is not spam")
	}
	s.Status = content.SubmissionSpam
	if !s.Spam() {
		t.Errorf("spam")
	}
	// An unsaved submission has no ID and no status; both are fine.
	if err := (&content.Submission{Form: "contact", Site: "de"}).Check(); err != nil {
		t.Errorf("unsaved: %v", err)
	}
	for name, tc := range map[string]struct {
		s    *content.Submission
		want string
	}{
		"id":     {&content.Submission{ID: "abc", Form: "contact"}, `ID "abc" is invalid: use a 26-character upper-case ULID`},
		"form":   {&content.Submission{Form: "../etc"}, `form handle "../etc" is invalid`},
		"site":   {&content.Submission{Form: "contact", Site: "values"}, `site "values" is invalid`},
		"status": {&content.Submission{Form: "contact", Status: "pending"}, `status "pending" is invalid: use "submitted" or "spam"`},
		"key":    {&content.Submission{Form: "contact", Data: map[string]any{"Bad Key": 1}}, `data key "Bad Key" is not a valid field handle`},
	} {
		err := tc.s.Check()
		if err == nil || !strings.HasPrefix(err.Error(), "skriveri: submission") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}

	fin := now.Add(time.Minute)
	s.FinalizedAt = &fin
	c := s.Clone()
	if !reflect.DeepEqual(s, c) {
		t.Fatalf("clone differs")
	}
	c.Data["name"] = "changed"
	c.Data["tags"].([]string)[0] = "changed"
	*c.FinalizedAt = now
	if s.Data["name"] != "Ada" || s.Data["tags"].([]string)[0] != "a" || !s.FinalizedAt.Equal(fin) {
		t.Errorf("clone shares state: %+v", s)
	}
	if (*content.Submission)(nil).Clone() != nil {
		t.Errorf("nil clone")
	}
}

func TestSpamError(t *testing.T) {
	var err error = &content.SpamError{Form: "contact", Reason: "honeypot"}
	var spam *content.SpamError
	if !errors.As(err, &spam) || spam.Code() != "spam" {
		t.Fatal("not a SpamError")
	}
	if err.Error() != `skriveri: submission to form "contact" was caught as spam: honeypot` {
		t.Errorf("message: %v", err)
	}
	if got := (&content.SpamError{Form: "x"}).Error(); got != `skriveri: submission to form "x" was caught as spam` {
		t.Errorf("no reason: %v", got)
	}
}

func TestFormActionsAndKinds(t *testing.T) {
	if content.ActionSubmit != "submit" || content.ActionConfigure != "configure" {
		t.Errorf("actions: %q %q", content.ActionSubmit, content.ActionConfigure)
	}
	for _, a := range content.EntryActions {
		if a == content.ActionSubmit || a == content.ActionConfigure {
			t.Errorf("%q is not an entry action", a)
		}
	}
	if content.KindForm != "form" || content.KindSubmission != "submission" || content.DefaultHoneypot != "fax_number" ||
		content.SubmissionSubmitted != "submitted" || content.SubmissionSpam != "spam" {
		t.Errorf("constants")
	}
	e := &content.ForbiddenError{Permission: "submit to contact", Form: "contact", Action: "submit"}
	if e.Form != "contact" {
		t.Errorf("ForbiddenError.Form")
	}
}

func TestFormJSONOfConditions(t *testing.T) {
	c := &content.Conditions{Match: "any", Rules: []content.ConditionRule{{Field: "topic", Is: "one_of", Value: []any{"a", "b"}}, {Field: "x", Is: "empty"}}}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"match":"any","rules":[{"field":"topic","is":"one_of","value":["a","b"]},{"field":"x","is":"empty"}]}` {
		t.Errorf("json: %s", b)
	}
}

func TestConditionValueProblems(t *testing.T) {
	for name, tc := range map[string]struct {
		rule content.ConditionRule
		want string // "" for none
	}{
		"empty needs none":     {content.ConditionRule{Field: "name", Is: "empty"}, ""},
		"not_empty needs none": {content.ConditionRule{Field: "name", Is: "not_empty"}, ""},
		"equals number":        {content.ConditionRule{Field: "name", Is: "equals", Value: 0}, ""},
		"equals false":         {content.ConditionRule{Field: "name", Is: "equals", Value: false}, ""},
		"equals empty text":    {content.ConditionRule{Field: "name", Is: "equals", Value: ""}, ""},
		"contains list":        {content.ConditionRule{Field: "name", Is: "contains", Value: []any{"a"}}, ""},
		"contains empty list":  {content.ConditionRule{Field: "name", Is: "contains", Value: []any{}}, `operator "contains" needs a value`},
		"not_contains nil":     {content.ConditionRule{Field: "name", Is: "not_contains"}, `operator "not_contains" needs a value`},
		"less_than nil":        {content.ConditionRule{Field: "name", Is: "less_than"}, "needs a value"},
		"less_than empty":      {content.ConditionRule{Field: "name", Is: "less_than", Value: ""}, "needs a value that is not empty"},
		"less_than list":       {content.ConditionRule{Field: "name", Is: "less_than", Value: []any{1}}, "not a list"},
		"less_than date":       {content.ConditionRule{Field: "name", Is: "less_than", Value: "2027-01-31"}, ""},
		"less_than number":     {content.ConditionRule{Field: "name", Is: "less_than", Value: 3.5}, ""},
		"one_of list":          {content.ConditionRule{Field: "name", Is: "one_of", Value: []any{"a"}}, ""},
		"one_of empty list":    {content.ConditionRule{Field: "name", Is: "one_of", Value: []any{}}, "needs a list of values"},
		"one_of nil":           {content.ConditionRule{Field: "name", Is: "one_of"}, "needs a list of values"},
	} {
		f := validForm()
		f.Sections[0].Fields[2].If = &content.Conditions{Rules: []content.ConditionRule{tc.rule}}
		err := f.Check(types())
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !hasProblem(problems(t, err), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	f := validForm()
	f.Sections[0].Fields[2].If = &content.Conditions{Rules: make([]content.ConditionRule, 51)}
	for i := range f.Sections[0].Fields[2].If.Rules {
		f.Sections[0].Fields[2].If.Rules[i] = content.ConditionRule{Field: "name", Is: "empty"}
	}
	if err := f.Check(types()); err == nil || !hasProblem(problems(t, err), "has 51 rules: use at most 50") {
		t.Errorf("too many rules: %v", err)
	}
}

// A "No" is an answer: a required yes/no field accepts false and refuses
// only a question left unanswered. A required toggle must be on.
func TestFormRequiredYesNoAcceptsFalse(t *testing.T) {
	f := &content.Form{Handle: "poll", Sections: []content.FormSection{{Fields: []content.FormField{
		{Field: content.Field{Handle: "agree", Type: "yes_no", Required: true}},
		{Field: content.Field{Handle: "terms", Type: "toggle", Required: true}},
	}}}}
	ts := types()
	if err := f.Check(ts); err != nil {
		t.Fatal(err)
	}
	out, err := f.Validate(ts, map[string]any{"agree": false, "terms": true})
	if err != nil || out["agree"] != false || out["terms"] != true {
		t.Fatalf("false answer: %v, %v", out, err)
	}
	// Through the posted form: "no" is an answer, nothing posted is not.
	data := f.FormData(ts, map[string][]string{"agree": {"no"}, "terms": {"on"}})
	if out, err := f.Validate(ts, data); err != nil || out["agree"] != false {
		t.Errorf("posted no: %v, %v", out, err)
	}
	data = f.FormData(ts, map[string][]string{"terms": {"on"}})
	_, err = f.Validate(ts, data)
	var verr *content.ValidationError
	if !errors.As(err, &verr) || verr.For("agree") == nil || verr.For("agree").Rule != "required" || verr.For("terms") != nil {
		t.Errorf("unanswered yes/no: %v", err)
	}
	// A required toggle that is off (nothing posted) is refused.
	data = f.FormData(ts, map[string][]string{"agree": {"yes"}})
	_, err = f.Validate(ts, data)
	if !errors.As(err, &verr) || verr.For("terms") == nil || verr.For("terms").Rule != "required" {
		t.Errorf("required toggle off: %v", err)
	}
}
