package content

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// A form is configuration: one YAML file holding its fields, its
// restrictions, and its connections. Its submissions are runtime data (see
// [Submission]), kept outside the content directory.

// The Kinds of a form's errors: of a [ConfigError] about a form's
// definition, and of a storage NotFoundError for a form or submission that
// does not exist.
const (
	KindForm       = "form"
	KindSubmission = "submission"
)

// DefaultHoneypot is the name of a form's honeypot input when the form does
// not choose one.
const DefaultHoneypot = "fax_number"

// The statuses of a [Submission]: kept for use, or caught as spam.
const (
	SubmissionSubmitted = "submitted"
	SubmissionSpam      = "spam"
)

const (
	defaultSubmitLabel     = "Submit"
	defaultFormSuccess     = "Thanks. Your submission has been received."
	honeypotBehaviorSpam   = "spam"
	honeypotBehaviorIgnore = "ignore"
	formGroupType          = "group"
)

// reservedFormKeys are handles no field may have: the posted CSRF token and
// the name of the form's error bag, and "id" and "date", which are columns
// of exports and keys of webhook payloads.
var reservedFormKeys = []string{"_token", "_form", "id", "date"}

// limitPeriods are the values of FormAccess.LimitPeriod.
var limitPeriods = []string{"total", "day", "week", "month"}

// connectionIDPattern is a connection's id: a ULID, or any other short
// identifier of letters, digits, "_" and "-".
var connectionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Form defines a form: its fields, what happens to a submission, and who
// may submit. It is a YAML file, content/forms/<handle>.yaml.
type Form struct {
	// Handle identifies the form. It is the file name, not a YAML key.
	Handle string `yaml:"-"`
	// Title is the form's name, such as "Contact".
	Title string `yaml:"title,omitempty"`
	// SubmitLabel is the submit button's text; see [Form.SubmitText].
	SubmitLabel string `yaml:"submit_label,omitempty"`
	// Store says whether submissions are kept; see [Form.Stores]. Nil
	// means they are.
	Store *bool `yaml:"store,omitempty"`
	// Honeypot is the name of the hidden input bots fill in; see
	// [Form.HoneypotName]. Nil means [DefaultHoneypot], and "" turns the
	// honeypot off.
	Honeypot *string `yaml:"honeypot,omitempty"`
	// HoneypotBehavior is what happens to a submission that fills the
	// honeypot: "ignore" (the default) drops it, "spam" keeps it as spam
	// and needs the form to store; see [Form.SavesSpam].
	HoneypotBehavior string `yaml:"honeypot_behavior,omitempty"`
	// Success is the message shown after a submission; see
	// [Form.SuccessMessage].
	Success string `yaml:"success,omitempty"`
	// Redirect is a local path (such as "/thanks") to send the visitor to
	// after a submission. Empty means back to the page.
	Redirect string `yaml:"redirect,omitempty"`
	// RetentionDays deletes submissions older than this many days. 0 keeps
	// them until they are deleted.
	RetentionDays int `yaml:"retention_days,omitempty"`
	// Access restricts who may submit and when. Nil restricts nothing.
	Access *FormAccess `yaml:"access,omitempty"`
	// Sections holds the form's fields in display order. A form with one
	// section and no section text may be written with a top-level
	// `fields:` instead, and is written back that way.
	Sections []FormSection `yaml:"sections,omitempty"`
	// Connections holds what happens with a submission, by connector
	// handle (such as "email" or "webhook"): one map of settings per
	// connection, each with an "id", "enabled" (default true), and "if".
	// The connector checks the rest.
	Connections map[string][]map[string]any `yaml:"connections,omitempty"`
	// Config holds the values of settings that extensions added to forms.
	Config map[string]any `yaml:"config,omitempty"`

	// flat records that the form was read from (or is to be written as) a
	// top-level `fields:`.
	flat bool
}

// FormAccess restricts who may submit a form and when.
type FormAccess struct {
	// CloseAt is when the form stops taking submissions. Nil means never.
	CloseAt *time.Time `yaml:"close_at,omitempty"`
	// Limit is how many submissions the form takes in LimitPeriod. 0 means
	// no limit.
	Limit int `yaml:"limit,omitempty"`
	// LimitPeriod is what Limit counts over: "total" (the default), "day",
	// "week", or "month", by the application's time zone.
	LimitPeriod string `yaml:"limit_period,omitempty"`
	// RequireLogin lets only signed-in visitors submit.
	RequireLogin bool `yaml:"require_login,omitempty"`
	// ClosedMessage is shown when the form is closed or its limit is
	// reached.
	ClosedMessage string `yaml:"closed_message,omitempty"`
	// LoginMessage is shown to a visitor who must sign in.
	LoginMessage string `yaml:"login_message,omitempty"`
}

// FormSection groups fields under a heading.
type FormSection struct {
	// Display is the section's heading.
	Display string `yaml:"display,omitempty"`
	// Instructions explain the section to visitors.
	Instructions string `yaml:"instructions,omitempty"`
	// If shows the section only when its conditions are met. Hidden, none
	// of its fields is asked, validated, or stored.
	If *Conditions `yaml:"if,omitempty"`
	// Fields lists the section's fields in display order.
	Fields []FormField `yaml:"fields"`
}

// FormField is a field of a form: a [Field] (its handle, type, display,
// instructions, required flag, and config; the type is a [FormFieldType])
// with a condition and, for a group, its fields.
type FormField struct {
	Field `yaml:",inline"`
	// If asks the field only when its conditions are met.
	If *Conditions `yaml:"if,omitempty"`
	// Fields holds a group's fields. A group's fields store their values
	// flat, so their handles are unique across the whole form.
	Fields []FormField `yaml:"fields,omitempty"`
}

// Stores reports whether the form keeps its submissions: true unless the
// form says `store: false`. A form that does not store only sends
// submissions on, through its connections.
func (f *Form) Stores() bool { return f.Store == nil || *f.Store }

// HoneypotName returns the name of the form's honeypot input:
// [DefaultHoneypot] unless the form sets one, or "" when the honeypot is
// off.
func (f *Form) HoneypotName() string {
	if f.Honeypot == nil {
		return DefaultHoneypot
	}

	return *f.Honeypot
}

// SavesSpam reports whether a submission that fills the honeypot is kept as
// spam (honeypot_behavior: spam) rather than dropped.
func (f *Form) SavesSpam() bool { return f.HoneypotBehavior == honeypotBehaviorSpam }

// SuccessMessage returns the message shown after a submission, or a default
// when the form has none.
func (f *Form) SuccessMessage() string {
	if f.Success != "" {
		return f.Success
	}

	return defaultFormSuccess
}

// SubmitText returns the submit button's text, or "Submit" when the form
// has none.
func (f *Form) SubmitText() string {
	if f.SubmitLabel != "" {
		return f.SubmitLabel
	}

	return defaultSubmitLabel
}

// Clone returns a deep copy of f.
func (f *Form) Clone() *Form {
	if f == nil {
		return nil
	}
	c := *f
	if f.Store != nil {
		v := *f.Store
		c.Store = &v
	}
	if f.Honeypot != nil {
		v := *f.Honeypot
		c.Honeypot = &v
	}
	if f.Access != nil {
		a := *f.Access
		if a.CloseAt != nil {
			t := *a.CloseAt
			a.CloseAt = &t
		}
		c.Access = &a
	}
	if f.Sections != nil {
		c.Sections = make([]FormSection, len(f.Sections))
		for i, s := range f.Sections {
			s.If = s.If.Clone()
			s.Fields = cloneFormFields(s.Fields)
			c.Sections[i] = s
		}
	}
	if f.Connections != nil {
		c.Connections = make(map[string][]map[string]any, len(f.Connections))
		for k, list := range f.Connections {
			if list == nil {
				c.Connections[k] = nil
				continue
			}
			cl := make([]map[string]any, len(list))
			for i, m := range list {
				cl[i] = CloneData(m)
			}
			c.Connections[k] = cl
		}
	}
	c.Config = CloneData(f.Config)

	return &c
}

func cloneFormFields(fields []FormField) []FormField {
	if fields == nil {
		return nil
	}
	out := make([]FormField, len(fields))
	for i, ff := range fields {
		ff.Config = CloneData(ff.Config)
		ff.If = ff.If.Clone()
		ff.Fields = cloneFormFields(ff.Fields)
		out[i] = ff
	}

	return out
}

// AllFields returns every field of the form in display order, a group's
// fields right after the group.
func (f *Form) AllFields() []FormField {
	var out []FormField
	var walk func(fields []FormField)
	walk = func(fields []FormField) {
		for _, ff := range fields {
			out = append(out, ff)
			walk(ff.Fields)
		}
	}
	for _, s := range f.Sections {
		walk(s.Fields)
	}

	return out
}

// formInput reports whether ff takes a value. A field of a type that is not
// registered counts as one, so that using it is an error rather than
// silently skipped; the group type counts as layout even without a
// registry.
func formInput(types *FormFieldTypes, ff FormField) bool {
	t, ok := types.Get(ff.Type)
	if !ok {
		return ff.Type != formGroupType
	}

	return t.Input()
}

// InputFields returns the fields that take a value, in display order,
// groups' fields flattened in.
func (f *Form) InputFields(types *FormFieldTypes) []FormField {
	var out []FormField
	for _, ff := range f.AllFields() {
		if formInput(types, ff) {
			out = append(out, ff)
		}
	}

	return out
}

// Blueprint returns the form's input fields as a blueprint (with the form's
// handle and title), so that JSON Schema and presenting are those of
// entries. A field that only sometimes applies (its own, its group's, or its
// section's condition) is not required in the blueprint, since the
// blueprint cannot tell when; [Form.Validate] checks it.
func (f *Form) Blueprint(types *FormFieldTypes) *Blueprint {
	b := &Blueprint{Handle: f.Handle, Title: f.Title}
	var walk func(fields []FormField, conditional bool)
	walk = func(fields []FormField, conditional bool) {
		for _, ff := range fields {
			cond := conditional || ff.If != nil
			if formInput(types, ff) {
				fld := ff.Field
				fld.Config = CloneData(fld.Config)
				if cond {
					fld.Required = false
				}
				b.Fields = append(b.Fields, fld)
			}
			walk(ff.Fields, cond)
		}
	}
	for _, s := range f.Sections {
		walk(s.Fields, s.If != nil)
	}

	return b
}

// visit calls fn for every input field that applies, in display order. A
// field applies when its own condition, its group's, and its section's are
// met. Conditions are tested against the values fn returned for the fields
// above (a nil result records none), so a hidden field's value never
// counts.
func (f *Form) visit(types *FormFieldTypes, fn func(ff FormField) any) {
	seen := map[string]any{}
	var walk func(fields []FormField)
	walk = func(fields []FormField) {
		for _, ff := range fields {
			if !ff.If.Met(seen) {
				continue
			}
			if formInput(types, ff) {
				if v := fn(ff); v != nil {
					seen[ff.Handle] = v
				}
			}
			if ff.Type == formGroupType {
				walk(ff.Fields)
			}
		}
	}
	for _, s := range f.Sections {
		if !s.If.Met(seen) {
			continue
		}
		walk(s.Fields)
	}
}

// Visible returns the input fields that apply to data, in display order:
// those whose conditions, and their group's and section's, are met by the
// values of the fields above (see [Conditions]). A hidden field's value in
// data does not count towards another's condition.
func (f *Form) Visible(types *FormFieldTypes, data map[string]any) []FormField {
	var out []FormField
	f.visit(types, func(ff FormField) any {
		out = append(out, ff)
		raw, ok := data[ff.Handle]
		if !ok || raw == nil {
			return nil
		}
		// Conditions see the normalised value, as in Validate, so a
		// value such as "job " meets the same conditions as "job".
		ft, found := types.Get(ff.Type)
		if !found {
			return raw
		}
		nv, err := ft.Normalize(ff.Field, raw)
		if err != nil {
			return raw
		}
		if IsEmpty(nv) {
			return nil
		}

		return nv
	})

	return out
}

// Validate checks a submission's values against the form and returns the
// normalised values to store. Values of fields that do not apply (their
// conditions are not met) are dropped and never required; empty values are
// dropped; the rest are checked by their field types, in order, with a
// required field refusing an empty value. A key that is no input field of
// the form is refused. Nil values count as absent.
//
// On failure it returns a *ValidationError, with Form set, listing every
// failing field in form order, followed by the unknown keys.
func (f *Form) Validate(types *FormFieldTypes, data map[string]any) (map[string]any, error) {
	verr := &ValidationError{Form: f.Handle}
	out := make(map[string]any, len(data))
	f.visit(types, func(ff FormField) any {
		ft, ok := types.Get(ff.Type)
		if !ok {
			verr.add(ff.Handle, "field_type", fmt.Sprintf("the form uses field type %q, which is not registered; fix the form", ff.Type))

			return nil
		}
		raw, present := data[ff.Handle]
		if !present || IsEmpty(raw) {
			if ff.Required {
				verr.add(ff.Handle, "required", "is required: provide "+ft.Describe(ff.Field))
			}

			return nil
		}
		nv, err := ft.Normalize(ff.Field, raw)
		if err != nil {
			fe, ok := err.(*FieldError)
			if !ok {
				fe = &FieldError{Rule: "invalid", Message: err.Error()}
			}
			verr.Errors = append(verr.Errors, FieldError{Field: ff.Handle, Rule: fe.Rule, Message: fe.Message, Params: fe.Params})

			return raw
		}
		if IsEmpty(nv) {
			if ff.Required {
				verr.add(ff.Handle, "required", "is required and must not be empty: provide "+ft.Describe(ff.Field))
			}

			return nil
		}
		if fe := nulCharacter(ff.Handle, nv); fe != nil {
			verr.Errors = append(verr.Errors, *fe)

			return nv
		}
		out[ff.Handle] = nv

		return nv
	})
	inputs := map[string]bool{}
	var names []string
	for _, ff := range f.InputFields(types) {
		inputs[ff.Handle] = true
		names = append(names, ff.Handle)
	}
	var unknown []string
	for k := range data {
		if !inputs[k] {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	list := "(none)"
	if len(names) > 0 {
		list = strings.Join(names, ", ")
	}
	for _, k := range unknown {
		verr.add(k, "unknown", fmt.Sprintf("is not a field of form %q; remove it or use one of: %s", f.Handle, list))
	}
	if len(verr.Errors) > 0 {
		return nil, verr
	}

	return out, nil
}

// FormData turns what an HTML form posted (every value under each name)
// into the form's data, by handle: for each input field, its type's Coerce
// of the values posted under its handle (none for a field that was not
// posted, which a type such as a toggle reads as false). Keys that are no
// input field are left out; the caller decides what they are (a CSRF token,
// a CAPTCHA response). Nothing is validated: pass the result to
// [Form.Validate].
func (f *Form) FormData(types *FormFieldTypes, values map[string][]string) map[string]any {
	out := map[string]any{}
	for _, ff := range f.InputFields(types) {
		t, ok := types.Get(ff.Type)
		if !ok {
			// Unknown types take the first value as text, so that
			// Validate can report the type rather than lose the value.
			if raw, ok := firstFormValue(values[ff.Handle]); ok {
				out[ff.Handle] = raw
			}

			continue
		}
		if v := t.Coerce(ff.Field, values[ff.Handle]); v != nil {
			out[ff.Handle] = v
		}
	}

	return out
}

// --- checking ---

// Check validates the form's definition: its handle, settings, fields, and
// connections, and returns a *ConfigError (Kind [KindForm]) listing every
// problem, each saying what a valid value looks like. When types is not nil
// it also checks that each field's type is registered and that its config is
// valid for the type, and that no condition names a field that takes no
// value. A connection's own settings are the connector's to check.
func (f *Form) Check(types *FormFieldTypes) error {
	cerr := &ConfigError{Kind: KindForm, Handle: f.Handle}
	add := func(format string, args ...any) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf(format, args...))
	}
	if !ValidHandle(f.Handle) {
		add("handle %q is invalid: %s", f.Handle, HandleRule)
	}
	honeypot := f.HoneypotName()
	if honeypot != "" && !ValidHandle(honeypot) {
		add(`honeypot %q is invalid: name the hidden input with a handle (%s), such as "fax_number", or write "" to turn the honeypot off`, honeypot, HandleRule)
	}
	switch f.HoneypotBehavior {
	case "", honeypotBehaviorIgnore:
	case honeypotBehaviorSpam:
		if !f.Stores() {
			add(`honeypot_behavior "spam" keeps caught submissions as spam, which needs store: true; set store to true or use honeypot_behavior: ignore`)
		}
	default:
		add(`honeypot_behavior %q is invalid: use "ignore" (drop the submission, the default) or "spam" (keep it, marked as spam)`, f.HoneypotBehavior)
	}
	if f.RetentionDays < 0 {
		add("retention_days is %d: use how many days to keep submissions, such as 90, or 0 to keep them until deleted", f.RetentionDays)
	}
	if p := redirectProblem(f.Redirect); p != "" {
		add("%s", p)
	}
	if a := f.Access; a != nil {
		if a.Limit < 0 {
			add("access: limit is %d: use how many submissions to take, such as 100, or 0 for no limit", a.Limit)
		}
		if a.LimitPeriod != "" && !inList(limitPeriods, a.LimitPeriod) {
			add("access: limit_period %q is invalid: use one of %s", a.LimitPeriod, strings.Join(limitPeriods, ", "))
		}
	}

	f.checkFields(types, add)
	f.checkConnections(types, add)

	if len(cerr.Problems) > 0 {
		return cerr
	}

	return nil
}

// redirectProblem returns what is wrong with a redirect, or "".
func redirectProblem(s string) string {
	if s == "" {
		return ""
	}
	msg := fmt.Sprintf(`redirect %q is not a local path: use a path on this site that starts with a single "/", such as "/thanks"`, s)
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, `\`) {
		return msg
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return msg
		}
	}
	if u, err := url.Parse(s); err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return msg
	}

	return ""
}

// checkFields reports problems in the form's sections and fields.
func (f *Form) checkFields(types *FormFieldTypes, add func(format string, args ...any)) {
	all := f.AllFields()
	order := make(map[string]bool, len(all))
	for _, ff := range all {
		order[ff.Handle] = true
	}
	honeypot := f.HoneypotName()
	seen := map[string]bool{}
	var earlier []string
	later := map[string]bool{}
	layout := map[string]bool{}
	for h := range order {
		later[h] = true
	}
	scope := func() conditionScope {
		return conditionScope{earlier: earlier, later: later, layout: layout}
	}
	var walk func(fields []FormField)
	walk = func(fields []FormField) {
		for i, ff := range fields {
			name := fmt.Sprintf("field %d", i+1)
			if ff.Handle != "" {
				name = fmt.Sprintf("field %q", ff.Handle)
			}
			valid := ValidHandle(ff.Handle)
			switch {
			case !valid:
				add("%s: handle %q is invalid: %s", name, ff.Handle, HandleRule)
			case inList(reservedFormKeys, ff.Handle):
				add("%s: %q is reserved for the form itself and cannot be a field handle", name, ff.Handle)
			case honeypot != "" && ff.Handle == honeypot:
				add("%s: the handle is the form's honeypot name; rename the field, or choose another honeypot (honeypot: other_name, or \"\" to turn it off)", name)
			case seen[ff.Handle]:
				add("%s: handle is used more than once; handles are unique across the whole form, groups included", name)
			}
			dup := valid && seen[ff.Handle]
			if ff.Type == "" {
				add("%s: type is required", name)
			} else if types != nil {
				if ft, ok := types.Get(ff.Type); !ok {
					add("%s: unknown type %q; use one of %s", name, ff.Type, strings.Join(types.Names(), ", "))
				} else {
					if cc, ok := ft.(ConfigChecker); ok {
						if err := cc.CheckConfig(ff.Field); err != nil {
							add("%s: %v", name, err)
						}
					}
					if !ft.Input() && ff.Required {
						add("%s: a %s field takes no value, so it cannot be required; remove required", name, ff.Type)
					}
				}
			}
			if len(ff.Fields) > 0 && ff.Type != formGroupType {
				add("%s: only a group has fields; use type: group, or remove fields", name)
			}
			for _, p := range conditionProblems(ff.If, name, scope()) {
				add("%s", p)
			}
			if !dup && valid {
				seen[ff.Handle] = true
			}
			delete(later, ff.Handle)
			if formInput(types, ff) {
				if valid {
					earlier = append(earlier, ff.Handle)
				}
			} else if valid {
				layout[ff.Handle] = true
			}
			if ff.Type == formGroupType {
				walk(ff.Fields)
			}
		}
	}
	for i, s := range f.Sections {
		for _, p := range conditionProblems(s.If, fmt.Sprintf("section %d", i+1), scope()) {
			add("%s", p)
		}
		walk(s.Fields)
	}
}

// checkConnections reports problems in the form's connections.
func (f *Form) checkConnections(types *FormFieldTypes, add func(format string, args ...any)) {
	inputs := make([]string, 0)
	layout := map[string]bool{}
	for _, ff := range f.AllFields() {
		if !formInput(types, ff) {
			layout[ff.Handle] = true
			continue
		}
		inputs = append(inputs, ff.Handle)
	}
	scope := conditionScope{earlier: inputs, layout: layout}
	handles := make([]string, 0, len(f.Connections))
	for h := range f.Connections {
		handles = append(handles, h)
	}
	sort.Strings(handles)
	ids := map[string]string{}
	for _, h := range handles {
		if !ValidHandle(h) {
			add("connections: %q is not a valid connector handle: %s", h, HandleRule)
		}
		for i, conn := range f.Connections[h] {
			where := fmt.Sprintf("connection %s[%d]", h, i)
			switch id := conn["id"].(type) {
			case nil:
				add(`%s: id is required: give every connection a unique id, such as a ULID or "contact-email"`, where)
			case string:
				switch {
				case !connectionIDPattern.MatchString(id):
					add(`%s: id %q is invalid: use 1-64 letters, digits, "_" and "-", such as a ULID`, where, id)
				case ids[id] != "":
					add("%s: id %q is already used by %s; every connection's id is unique across the form", where, id, ids[id])
				default:
					ids[id] = where
				}
			default:
				add(`%s: id must be text, such as a ULID; got %s`, where, got(id))
			}
			if v, ok := conn["enabled"]; ok && v != nil {
				if _, isBool := v.(bool); !isBool {
					add("%s: enabled must be true or false; got %s", where, got(v))
				}
			}
			c, err := ConnectionConditions(conn)
			if err != nil {
				add("%s: %v", where, err)
				continue
			}
			for _, p := range conditionProblems(c, where, scope) {
				add("%s", p)
			}
		}
	}
}

// --- YAML ---

// formFile is a form as its YAML file has it: the `fields:` shorthand and
// the `sections:` list are both there, and a connection's keys are ordered.
// Its key order is the file's.
type formFile struct {
	Title            string                  `yaml:"title,omitempty"`
	SubmitLabel      string                  `yaml:"submit_label,omitempty"`
	Store            *bool                   `yaml:"store,omitempty"`
	Honeypot         *string                 `yaml:"honeypot,omitempty"`
	HoneypotBehavior string                  `yaml:"honeypot_behavior,omitempty"`
	Success          string                  `yaml:"success,omitempty"`
	Redirect         string                  `yaml:"redirect,omitempty"`
	RetentionDays    int                     `yaml:"retention_days,omitempty"`
	Access           *FormAccess             `yaml:"access,omitempty"`
	Fields           []FormField             `yaml:"fields,omitempty"`
	Sections         []FormSection           `yaml:"sections,omitempty"`
	Connections      map[string][]connection `yaml:"connections,omitempty"`
	Config           map[string]any          `yaml:"config,omitempty"`
}

// connection is one connection's settings, written with its id and enabled
// first and the other keys in sorted order.
type connection map[string]any

// MarshalYAML implements yaml.Marshaler.
func (c connection) MarshalYAML() (any, error) {
	keys := make([]string, 0, len(c))
	for k := range c {
		if k != "id" && k != "enabled" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	ordered := keys
	for _, k := range []string{"enabled", "id"} {
		if _, ok := c[k]; ok {
			ordered = append([]string{k}, ordered...)
		}
	}
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range ordered {
		key := &yaml.Node{}
		if err := key.Encode(k); err != nil {
			return nil, err
		}
		val := &yaml.Node{}
		if err := val.Encode(c[k]); err != nil {
			return nil, err
		}
		node.Content = append(node.Content, key, val)
	}

	return node, nil
}

// ParseForm parses a form's definition. The handle comes from the caller
// (the file name), not the YAML. Unknown keys are an error. A form may give
// its fields as `sections:` or, when it has one section without text, as a
// top-level `fields:`, not both. It checks the form's structure but not its
// field types; call [Form.Check] with a registry for that. It returns a
// *ConfigError.
func ParseForm(handle string, data []byte) (*Form, error) {
	var file formFile
	if err := DecodeStrict(data, &file); err != nil {
		return nil, &ConfigError{Kind: KindForm, Handle: handle, Err: err}
	}
	f := &Form{
		Handle:           handle,
		Title:            file.Title,
		SubmitLabel:      file.SubmitLabel,
		Store:            file.Store,
		Honeypot:         file.Honeypot,
		HoneypotBehavior: file.HoneypotBehavior,
		Success:          file.Success,
		Redirect:         file.Redirect,
		RetentionDays:    file.RetentionDays,
		Access:           file.Access,
		Sections:         file.Sections,
		Config:           file.Config,
	}
	if file.Connections != nil {
		f.Connections = make(map[string][]map[string]any, len(file.Connections))
		for k, list := range file.Connections {
			if list == nil {
				f.Connections[k] = nil
				continue
			}
			conns := make([]map[string]any, len(list))
			for i, c := range list {
				conns[i] = plainConnection(c)
			}
			f.Connections[k] = conns
		}
	}
	if file.Fields != nil {
		if len(file.Sections) > 0 {
			return nil, &ConfigError{Kind: KindForm, Handle: handle, Problems: []string{
				"fields and sections are both written: use `sections:` for a form with several sections or with section text, or a top-level `fields:` for a form with one plain section, not both",
			}}
		}
		f.flat = true
		if len(file.Fields) > 0 {
			f.Sections = []FormSection{{Fields: file.Fields}}
		}
	}
	if err := f.Check(nil); err != nil {
		return nil, err
	}

	return f, nil
}

// plainConnection returns a connection's settings as plain maps and lists.
// The YAML decoder gives the maps nested in a connection the connection
// type, which nothing that reads Connections (conditions, cloning, JSON)
// expects.
func plainConnection(c connection) map[string]any {
	out := make(map[string]any, len(c))
	for k, v := range c {
		out[k] = plainConnectionValue(v)
	}

	return out
}

func plainConnectionValue(v any) any {
	switch x := v.(type) {
	case connection:
		return plainConnection(x)
	case map[string]any:
		return plainConnection(connection(x))
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = plainConnectionValue(item)
		}
		return out
	}

	return v
}

// EncodeYAML returns the form's YAML definition, its keys in a fixed order
// (title, submit_label, store, honeypot, honeypot_behavior, success,
// redirect, retention_days, access, sections or fields, connections,
// config; a field's keys: handle, type, display, instructions, required,
// config, if, fields; a connection's: id, enabled, then the rest sorted),
// so parsing and re-encoding a file reproduces it. A form read from a
// top-level `fields:` is written that way again, as long as it still has
// one section without text or condition.
func (f *Form) EncodeYAML() ([]byte, error) {
	if err := f.Check(nil); err != nil {
		return nil, err
	}
	file := formFile{
		Title:            f.Title,
		SubmitLabel:      f.SubmitLabel,
		Store:            f.Store,
		Honeypot:         f.Honeypot,
		HoneypotBehavior: f.HoneypotBehavior,
		Success:          f.Success,
		Redirect:         f.Redirect,
		RetentionDays:    f.RetentionDays,
		Access:           f.Access,
		Sections:         f.Sections,
		Config:           f.Config,
	}
	if f.flat && len(f.Sections) == 1 {
		if s := f.Sections[0]; s.Display == "" && s.Instructions == "" && s.If == nil {
			file.Sections = nil
			file.Fields = s.Fields
		}
	}
	if f.Connections != nil {
		file.Connections = make(map[string][]connection, len(f.Connections))
		for k, list := range f.Connections {
			conns := make([]connection, len(list))
			for i, m := range list {
				conns[i] = connection(m)
			}
			file.Connections[k] = conns
		}
	}

	return EncodeYAML(&file)
}

// LoadForm reads a form's definition from a YAML file, taking the handle
// from the file name. It returns a *ConfigError naming the file.
func LoadForm(path string) (*Form, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{Kind: KindForm, Handle: handleFromPath(path), File: path, Err: err}
	}
	f, err := ParseForm(handleFromPath(path), data)

	return f, withFile(err, path)
}

// --- tokens ---

// formTokenPattern matches {{handle}}, with optional spaces inside.
var formTokenPattern = regexp.MustCompile(`\{\{\s*([a-z0-9][a-z0-9_-]{0,63})\s*\}\}`)

// maxOneLineTokenLength is the most characters one token's value may add to
// a single line, such as an email's subject.
const maxOneLineTokenLength = 200

// FormTokens returns the field handles that s mentions as {{handle}}, in the
// order they first appear, each once.
func FormTokens(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range formTokenPattern.FindAllStringSubmatch(s, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}

	return out
}

// ExpandFormTokens replaces each {{handle}} in s with display[handle], the
// value worded for people (see [FormFieldType.Display]). A handle that has
// no entry in display, or an empty one, becomes the empty string, so the
// template's own syntax never reaches the reader.
//
// With oneLine, for a subject or a header, every inserted value becomes one
// line: runs of white space and control characters (line breaks included)
// collapse to a single space, the value is trimmed, and it is cut to 200
// characters. The text of s itself is not changed.
func ExpandFormTokens(s string, display map[string]string, oneLine bool) string {
	return formTokenPattern.ReplaceAllStringFunc(s, func(tok string) string {
		m := formTokenPattern.FindStringSubmatch(tok)
		v := display[m[1]]
		if oneLine {
			v = collapseToLine(v)
		}

		return v
	})
}

// collapseToLine makes v one line of at most [maxOneLineTokenLength]
// characters.
func collapseToLine(v string) string {
	var b strings.Builder
	space := false
	for _, r := range v {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == ' ' || r == ' ' {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	out := b.String()
	if utf8.RuneCountInString(out) > maxOneLineTokenLength {
		out = strings.TrimSpace(string([]rune(out)[:maxOneLineTokenLength]))
	}

	return out
}

// --- submissions ---

// Submission is what a visitor sent to a form. It is runtime data, kept
// outside the content directory, not content.
type Submission struct {
	// ID is the submission's ULID. It is empty until the submission is
	// first saved.
	ID string
	// Form is the handle of the form the submission is to.
	Form string
	// Site is the site the submission was made in: empty for the default
	// site, as [Entry.Site] is.
	Site string
	// Status is [SubmissionSubmitted] or [SubmissionSpam]. Storage treats
	// an empty status as submitted.
	Status string
	// Fake marks a submission generated for trying out the form's
	// connections, in the local environment only.
	Fake bool
	// CreatedAt is when the submission was received.
	CreatedAt time.Time
	// FinalizedAt is when the submission's connections were dispatched, or
	// nil if they have not been.
	FinalizedAt *time.Time
	// Dispatched holds the IDs of the connections already dispatched, in
	// the order they were. A submission that is not finalized keeps them,
	// so that dispatching it again sends only the connections that failed.
	Dispatched []string `json:",omitempty"`
	// Data holds the values, by field handle, in plain form (see
	// [PlainData]).
	Data map[string]any
}

// Spam reports whether the submission was caught as spam.
func (s *Submission) Spam() bool { return s.Status == SubmissionSpam }

// Clone returns a deep copy of s.
func (s *Submission) Clone() *Submission {
	if s == nil {
		return nil
	}
	c := *s
	if s.FinalizedAt != nil {
		t := *s.FinalizedAt
		c.FinalizedAt = &t
	}
	c.Dispatched = slices.Clone(s.Dispatched)
	c.Data = CloneData(s.Data)

	return &c
}

// Check validates the submission's ID (when set), form, site, status, and
// data keys, for storing it. It does not check the values: see
// [Form.Validate].
func (s *Submission) Check() error {
	if s.ID != "" && !ValidID(s.ID) {
		return fmt.Errorf("skriveri: submission ID %q is invalid: use a 26-character upper-case ULID, or leave it empty to have one assigned", s.ID)
	}
	if !ValidHandle(s.Form) {
		return fmt.Errorf("skriveri: submission %q: form handle %q is invalid: %s", s.ID, s.Form, HandleRule)
	}
	if s.Site != "" && !ValidSiteHandle(s.Site) {
		return fmt.Errorf("skriveri: submission %q to form %q: site %q is invalid: %s", s.ID, s.Form, s.Site, SiteHandleRule)
	}
	switch s.Status {
	case "", SubmissionSubmitted, SubmissionSpam:
	default:
		return fmt.Errorf("skriveri: submission %q to form %q: status %q is invalid: use %q or %q", s.ID, s.Form, s.Status, SubmissionSubmitted, SubmissionSpam)
	}
	keys := make([]string, 0, len(s.Data))
	for k := range s.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !ValidHandle(k) {
			return fmt.Errorf("skriveri: submission %q to form %q: data key %q is not a valid field handle: %s", s.ID, s.Form, k, HandleRule)
		}
	}

	return nil
}

// CodeSpam is the code of a [SpamError].
const CodeSpam = "spam"

// SpamError reports a submission that was caught as spam: a filled
// honeypot, or an extension's verdict. The caller answers it as a success,
// so that a bot learns nothing.
type SpamError struct {
	// Form is the handle of the form the submission was to.
	Form string
	// Reason says why it was caught, such as "honeypot".
	Reason string
	// Submission is the submission as it was kept as spam, or nil when the
	// form does not keep spam.
	Submission *Submission
}

// Code returns [CodeSpam].
func (e *SpamError) Code() string { return CodeSpam }

// Error implements error.
func (e *SpamError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("skriveri: submission to form %q was caught as spam", e.Form)
	}

	return fmt.Sprintf("skriveri: submission to form %q was caught as spam: %s", e.Form, e.Reason)
}
