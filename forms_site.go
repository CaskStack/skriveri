package skriveri

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/view"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// A form on the public site. A page draws one with one line,
//
//	{{template "skriveri::form" (skriveriForm "contact")}}
//
// or lays out its own markup from the fields of the *SiteForm that
// skriveriForm returns. The visitor's submission goes to the route in
// forms_site_route.go. See docs/rendering.md.

// Session keys of what the submit route flashes for the next page. The form
// handle is a path segment of the key, so one form's state never reaches
// another's.
const (
	// formSuccessKey holds a form's success message (a string).
	formSuccessKey = "skriveri.form."
	// formInputKey holds what the visitor typed into a form, by field
	// handle: a list of the strings posted under it.
	formInputKey = "skriveri.form_input."
	// formBagPrefix starts the name of a form's error bag.
	formBagPrefix = "skriveri-"
	// formErrorKey is the field name of an error that belongs to no field.
	formErrorKey = "_form"
	// formIDPrefix starts the id of the element that holds a form.
	formIDPrefix = "skriveri-form-"
)

// SiteForm is a form as the public site draws it: what a view needs to
// show the fields, with the visitor's last answers and the problems the
// last submission had. skriveriForm returns it; see [CMS.FormProps] for the
// same in JSON.
//
// It holds the state of this form only: the success message, errors, and
// old input of another form on the page never show here.
type SiteForm struct {
	// Handle is the form's handle.
	Handle string `json:"handle"`
	// Title is the form's title, or its handle in words.
	Title string `json:"title"`
	// ID is the id of the element holding the form, which a redirect back
	// to the page names so that the browser scrolls to the form.
	ID string `json:"id"`
	// Action is the path the form posts to.
	Action string `json:"action"`
	// SubmitLabel is the submit button's text.
	SubmitLabel string `json:"submit_label"`
	// Honeypot is the name of the hidden input that bots fill in, or ""
	// when the form has none. Draw an input of that name, hidden from
	// people; the partial does.
	Honeypot string `json:"honeypot"`
	// Sections are the form's sections with their fields, in order.
	Sections []SiteFormSection `json:"sections"`
	// Fields lists every field of the form flat and in order, a group's
	// fields right after the group.
	Fields []SiteFormField `json:"fields"`
	// Multipart says the form has an upload field, so its <form> needs
	// enctype="multipart/form-data".
	Multipart bool `json:"multipart"`
	// Submitted says the visitor has just submitted the form: show Success
	// instead of the form.
	Submitted bool `json:"submitted"`
	// Success is the message to show after a submission.
	Success string `json:"success"`
	// Restricted says the form takes no submission from this visitor now
	// (it is closed, full, or needs signing in): show RestrictionMessage
	// instead of the form.
	Restricted bool `json:"restricted"`
	// RestrictionMessage says why the form is restricted.
	RestrictionMessage string `json:"restriction_message"`
	// Errors are the problems of the last submission that belong to no
	// field, in words for the visitor.
	Errors []string `json:"errors"`
	// Problems lists every field with an error, in form order, for a
	// summary above the form that links to each.
	Problems []SiteFormProblem `json:"problems"`
	// Config holds the values of the settings extensions added to the form,
	// for the templates that draw it on the server. It is not part of the
	// JSON of [CMS.FormProps], which goes to the visitor's browser: an
	// extension's settings may hold what a visitor must not read, and a
	// page that needs one sends it itself.
	Config map[string]any `json:"-"`

	page *formRequest
}

// SiteFormSection is a section of a form.
type SiteFormSection struct {
	// Display is the section's heading, or "".
	Display string `json:"display"`
	// Instructions explain the section, or are "".
	Instructions string `json:"instructions"`
	// Fields are the section's fields; a group's are in its Fields.
	Fields []SiteFormField `json:"fields"`
	// Condition is the section's condition as JSON for the script, or ""
	// when the section is always shown.
	Condition string `json:"condition"`
}

// SiteFormProblem is a field with an error, as the summary lists it.
type SiteFormProblem struct {
	// Label is the field's label.
	Label string `json:"label"`
	// Message is what is wrong.
	Message string `json:"message"`
	// Anchor is the id of the input to link to.
	Anchor string `json:"anchor"`
}

// SiteFormField is one field of a form, with what a view needs to draw it.
// A layout field (a heading, paragraph, banner, or spacer) has no value
// and Input is false; its text is Label.
type SiteFormField struct {
	// Handle is the field's handle.
	Handle string `json:"handle"`
	// Type is the field type's name, such as "text".
	Type string `json:"type"`
	// Label is the field's display text, or its handle in words. A heading,
	// paragraph, or banner has no label: its text is here.
	Label string `json:"label"`
	// Instructions explain the field, or are "".
	Instructions string `json:"instructions"`
	// ID is the id of the field's control (of its <fieldset> for a group
	// of choices), unique on the page even with several forms.
	ID string `json:"id"`
	// Name is the name the field posts under: its handle, with "[]" after
	// it for a field that posts several values.
	Name string `json:"name"`
	// View is the name of the view that draws the field:
	// skriveri::form.fields.<type>.
	View string `json:"-"`
	// Input says the field takes a value.
	Input bool `json:"input"`
	// Required says the field must be answered.
	Required bool `json:"required"`
	// Value is what the visitor last typed: a string, a list of strings
	// for a field of several values, or a boolean for a toggle. It is nil
	// when there is nothing, and holds what was posted, not a value that
	// passed validation.
	Value any `json:"value"`
	// Error is the first problem with the field in the last submission, in
	// words for the visitor, or "".
	Error string `json:"error"`
	// Options are the choices of a select, radio, checkboxes, image choice,
	// ranking, dictionary, yes/no, scale, or rating field.
	Options []SiteFormOption `json:"options"`
	// Config is the field's config.
	Config map[string]any `json:"config"`
	// Fields are a group's fields.
	Fields []SiteFormField `json:"fields"`
	// Condition is the field's condition as JSON for the script, or "".
	Condition string `json:"condition"`
	// InputType is the type attribute of the <input> for a text-like field
	// (text, email, url, tel, number, date, time), or "".
	InputType string `json:"input_type"`
	// Width is "full" or "half".
	Width string `json:"width"`
	// AnchorID is the id of the first control of the field, which a link to
	// the field focuses: ID, or the first option's ID for a group.
	AnchorID string `json:"anchor_id"`
	// Placeholder is the field's placeholder, which a select shows as its
	// first, empty option.
	Placeholder string `json:"placeholder"`
	// Unit is the currency code shown beside a currency field.
	Unit string `json:"unit"`
	// MinLabel and MaxLabel name the ends of a scale.
	MinLabel string `json:"min_label"`
	MaxLabel string `json:"max_label"`
	// Tone is a banner's tone: info, success, or warning.
	Tone string `json:"tone"`
	// Multiple says the field posts several values: checkboxes, a ranking,
	// and an image choice that takes more than one.
	Multiple bool `json:"multiple"`
	// Attrs are the HTML attributes of the field's control: id, name,
	// required, maxlength, aria-invalid, aria-describedby, autocomplete,
	// and placeholder, and those its type needs (min, max, step, rows,
	// accept, multiple). A group of choices gets only id and
	// aria-describedby, for its <fieldset>. Every value is escaped.
	Attrs template.HTMLAttr `json:"-"`

	ctx context.Context
}

// SiteFormOption is a choice of a field.
type SiteFormOption struct {
	// Value is what the option posts.
	Value string `json:"value"`
	// Label is what the visitor sees.
	Label string `json:"label"`
	// Image is the public URL of an image choice's picture, or "".
	Image string `json:"image"`
	// Selected says the visitor chose it.
	Selected bool `json:"selected"`
	// ID is the id of the option's input.
	ID string `json:"id"`
	// Positions are what a ranking option's <select> offers without the
	// script: each position, posted as "POSITION:VALUE".
	Positions []SiteFormPosition `json:"positions"`
}

// SiteFormPosition is a position a ranking option may be given.
type SiteFormPosition struct {
	// Value is what the position posts: "2:sales" for the second place of
	// the option "sales".
	Value string `json:"value"`
	// Label is the position as the visitor reads it: "2".
	Label string `json:"label"`
	// Selected says the visitor gave the option this position.
	Selected bool `json:"selected"`
}

// SiteSubmission is a stored submission as a page of the public site shows
// it. A page that lists submissions publishes what visitors typed: see
// skriveriSubmissions.
type SiteSubmission struct {
	// ID is the submission's ID.
	ID string
	// Date is when it was received.
	Date time.Time
	// Fields are the answers, in the form's order. A field the visitor
	// did not answer, or that its condition hid, is not listed.
	Fields []SiteSubmissionField

	display map[string]string
}

// SiteSubmissionField is an answer of a submission.
type SiteSubmissionField struct {
	// Handle is the field's handle.
	Handle string
	// Label is the field's label.
	Label string
	// Type is the field type's name.
	Type string
	// Display is the answer in words: the label of a chosen option, "Yes",
	// "4 of 5", the names of uploaded files.
	Display string
	// Value is the stored value; nil for an upload, whose files are not
	// public.
	Value any
}

// Get returns the answer to a field in words, or "" when there is none.
func (s *SiteSubmission) Get(handle string) string { return s.display[handle] }

// --- the request a page is drawn for ---

// formRequestKey is the context key of the *formRequest the web middleware
// adds.
type formRequestKey struct{}

// formRequest is the request a page is drawn for, which view functions
// cannot reach themselves, with the page's state.
type formRequest struct {
	r      *web.Request
	script atomic.Bool
}

// pageRequest returns the request ctx belongs to, or nil for a context
// that is not a request's, such as a job's.
func pageRequest(ctx context.Context) *formRequest {
	if fr, ok := ctx.Value(formRequestKey{}).(*formRequest); ok {
		return fr
	}
	if r, ok := ctx.(*web.Request); ok {
		return &formRequest{r: r}
	}

	return nil
}

// NeedsScript reports whether the page should load the script now: true the
// first time it is asked for a page, false after, so that several forms on
// a page load it once.
func (f *SiteForm) NeedsScript() bool {
	if f.page == nil {
		return true
	}

	return f.page.script.CompareAndSwap(false, true)
}

// --- reading what the submit route flashed ---

// formFlash is what the last submission to a form left in the session.
type formFlash struct {
	success string
	input   map[string][]string
	errors  validation.Errors
}

func (fr *formRequest) flash(handle string) formFlash {
	var fl formFlash
	if fr == nil || fr.r == nil || !fr.r.HasSession() {
		return fl
	}
	s := fr.r.Session()
	if v, ok := s.Get(formSuccessKey + handle).(string); ok {
		fl.success = v
	}
	if m, ok := s.Get(formInputKey + handle).(map[string]any); ok {
		fl.input = make(map[string][]string, len(m))
		for k, v := range m {
			switch x := v.(type) {
			case []any:
				for _, it := range x {
					if str, ok := it.(string); ok {
						fl.input[k] = append(fl.input[k], str)
					}
				}
			case []string:
				fl.input[k] = slices.Clone(x)
			case string:
				fl.input[k] = []string{x}
			}
		}
	}
	fl.errors = s.Errors(formBagPrefix + handle)

	return fl
}

// --- building the form ---

// siteForm builds the form handle for the page ctx belongs to.
func (c *CMS) siteForm(ctx context.Context, handle string) (*SiteForm, error) {
	markStaticDynamic(ctx)
	if c.types == nil {
		return nil, errNotRegistered
	}
	if !c.cfg.FormsEnabled {
		return nil, fmt.Errorf("skriveri: forms are turned off (SKRIVERI_FORMS_ENABLED): turn them on to draw the form %q", handle)
	}
	form, err := c.findForm(ctx, handle)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, c.unknownFormError(ctx, handle)
	}
	if err != nil {
		return nil, err
	}
	page := pageRequest(ctx)
	fl := page.flash(handle)
	b := &formBuilder{c: c, ctx: ctx, form: form, old: fl.input}
	b.problems = map[string][]string{}
	for field, msgs := range fl.errors.All() {
		b.problems[field] = msgs
	}
	f := &SiteForm{
		Handle:      handle,
		Title:       cmp.Or(form.Title, titleize(handle)),
		ID:          formIDPrefix + handle,
		Action:      c.cfg.FormsPath + "/" + handle,
		SubmitLabel: form.SubmitText(),
		Honeypot:    form.HoneypotName(),
		Config:      content.CloneData(form.Config),
		Sections:    []SiteFormSection{},
		Fields:      []SiteFormField{},
		Errors:      []string{},
		Problems:    []SiteFormProblem{},
		page:        page,
	}
	if fl.success != "" {
		f.Submitted, f.Success = true, fl.success

		return f, nil
	}
	authenticated := page != nil && page.r != nil && auth.ID(page.r) != ""
	rerr, err := c.FormRestriction(ctx, handle, authenticated)
	var ferr *ForbiddenError
	switch {
	case errors.As(err, &ferr):
		f.Restricted, f.RestrictionMessage = true, formForbiddenMessage

		return f, nil
	case err != nil:
		return nil, err
	case rerr != nil:
		f.Restricted, f.RestrictionMessage = true, rerr.Message()

		return f, nil
	}
	for _, s := range form.Sections {
		sec := SiteFormSection{Display: s.Display, Instructions: s.Instructions, Condition: conditionJSON(s.If), Fields: []SiteFormField{}}
		for _, ff := range s.Fields {
			sec.Fields = append(sec.Fields, b.field(ff))
		}
		f.Sections = append(f.Sections, sec)
		f.Fields = appendFlat(f.Fields, sec.Fields)
	}
	for _, ff := range form.AllFields() {
		if ff.Type == uploadFieldType {
			f.Multipart = true
		}
	}
	known := map[string]bool{}
	for _, field := range f.Fields {
		known[field.Handle] = true
		if field.Error != "" {
			f.Problems = append(f.Problems, SiteFormProblem{Label: field.Label, Message: field.Error, Anchor: field.AnchorID})
		}
	}
	f.Errors = append(f.Errors, b.problems[formErrorKey]...)
	for field, msgs := range b.problems {
		if field != formErrorKey && !known[field] {
			f.Errors = append(f.Errors, msgs...)
		}
	}
	slices.Sort(f.Errors[len(b.problems[formErrorKey]):])

	return f, nil
}

// unknownFormError says a form does not exist and lists those that do.
func (c *CMS) unknownFormError(ctx context.Context, handle string) error {
	var names []string
	if s, err := c.Store(); err == nil {
		if forms, err := s.Forms().All(ctx); err == nil {
			for _, f := range forms {
				names = append(names, f.Handle)
			}
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return fmt.Errorf("skriveri: there is no form %q, and there are no forms: create content/forms/%s.yaml, or run skriveri:make:form %s: %w", handle, handle, handle, storage.ErrNotFound)
	}

	return fmt.Errorf("skriveri: there is no form %q: the forms are %s: %w", handle, strings.Join(names, ", "), storage.ErrNotFound)
}

// appendFlat adds fields to out in order, each group's fields right after
// the group.
func appendFlat(out, fields []SiteFormField) []SiteFormField {
	for _, f := range fields {
		out = append(out, f)
		out = appendFlat(out, f.Fields)
	}

	return out
}

// conditionJSON returns a condition as JSON for the script, or "" for none.
func conditionJSON(c *content.Conditions) string {
	if c == nil || len(c.Rules) == 0 {
		return ""
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return ""
	}

	return string(raw)
}

// formBuilder builds the fields of one form for one render.
type formBuilder struct {
	c    *CMS
	ctx  context.Context
	form *content.Form
	// old is what the visitor last typed, by handle.
	old map[string][]string
	// problems are the last submission's messages, by field handle.
	problems map[string][]string
}

// textFieldTypes are the types drawn as one <input> of a type attribute.
var inputTypes = map[string]string{
	"text": "text", "name": "text", "email": "email", "url": "url", "phone": "tel",
	"number": "number", "currency": "number", "date": "date", "time": "time",
}

// choiceGroups are the types drawn as a group of controls in a <fieldset>.
var choiceGroups = map[string]bool{
	"radio": true, "checkboxes": true, "image_choice": true, "yes_no": true,
	"scale": true, "rating": true, "ranking": true,
}

// field builds one field and, for a group, its fields.
func (b *formBuilder) field(ff content.FormField) SiteFormField {
	t, registered := b.c.forms.types.Get(ff.Type)
	input := !registered && ff.Type != "group" || registered && t.Input()
	id := "skriveri-" + b.form.Handle + "-" + ff.Handle
	f := SiteFormField{
		Handle:       ff.Handle,
		Type:         ff.Type,
		Label:        ff.Display,
		Instructions: ff.Instructions,
		ID:           id,
		Name:         ff.Handle,
		View:         "skriveri::form.fields." + ff.Type,
		Input:        input,
		Required:     ff.Required && input,
		Config:       content.CloneData(ff.Config),
		Condition:    conditionJSON(ff.If),
		InputType:    inputTypes[ff.Type],
		Width:        "full",
		AnchorID:     id,
		Options:      []SiteFormOption{},
		Fields:       []SiteFormField{},
		ctx:          b.ctx,
	}
	if f.Config == nil {
		f.Config = map[string]any{}
	}
	if input && f.Label == "" {
		f.Label = titleize(ff.Handle)
	}
	if w, _ := f.Config["width"].(string); w == "half" {
		f.Width = "half"
	}
	f.Placeholder, _ = f.Config["placeholder"].(string)
	if msgs := b.problems[ff.Handle]; input && len(msgs) > 0 {
		f.Error = msgs[0]
	}
	multi := ff.Type == "checkboxes" || ff.Type == "ranking" || ff.Type == "image_choice" && configBoolOf(f.Config, "multiple")
	if multi {
		f.Name += "[]"
		f.Multiple = true
	}
	if !input && (ff.Type == "heading" || ff.Type == "paragraph" || ff.Type == "banner") {
		f.Label = cmp.Or(stringOf(f.Config["text"]), ff.Display)
		if ff.Type == "banner" {
			f.Tone = cmp.Or(stringOf(f.Config["tone"]), "info")
		}
	}
	raw, posted := b.old[ff.Handle]
	switch {
	case ff.Type == "toggle":
		f.Value = false
		if posted && t != nil {
			f.Value = t.Coerce(ff.Field, raw)
		}
	case !posted || len(raw) == 0:
	case multi:
		f.Value = slices.Clone(raw)
	default:
		f.Value = raw[0]
	}
	b.options(&f, ff, raw)
	switch ff.Type {
	case "currency":
		f.Unit = strings.ToUpper(cmp.Or(stringOf(f.Config["currency"]), "USD"))
	case "scale":
		f.MinLabel, f.MaxLabel = stringOf(f.Config["min_label"]), stringOf(f.Config["max_label"])
	}
	if len(f.Options) > 0 && (choiceGroups[ff.Type]) {
		f.AnchorID = f.Options[0].ID
	}
	for _, child := range ff.Fields {
		f.Fields = append(f.Fields, b.field(child))
	}
	f.Attrs = fieldAttrs(f, ff)

	return f
}

// options fills a field's options from its type and config, marking those
// the visitor chose.
func (b *formBuilder) options(f *SiteFormField, ff content.FormField, raw []string) {
	var opts []content.FormOption
	switch ff.Type {
	case "yes_no":
		opts = []content.FormOption{{Value: "yes", Label: "Yes"}, {Value: "no", Label: "No"}}
	case "scale":
		lo, hi := int64(1), int64(5)
		if n, ok := intOf(f.Config["min"]); ok {
			lo = n
		}
		if n, ok := intOf(f.Config["max"]); ok {
			hi = n
		}
		for n := lo; n <= hi && n-lo < 100; n++ {
			opts = append(opts, content.FormOption{Value: strconv.FormatInt(n, 10), Label: strconv.FormatInt(n, 10)})
		}
	case "rating":
		hi := int64(5)
		if n, ok := intOf(f.Config["max"]); ok {
			hi = n
		}
		for n := int64(1); n <= hi && n <= 100; n++ {
			opts = append(opts, content.FormOption{Value: strconv.FormatInt(n, 10), Label: fmt.Sprintf("%d of %d", n, hi)})
		}
	case "dictionary":
		entries, _ := content.DictionaryEntries(stringOf(f.Config["dictionary"]))
		for _, e := range entries {
			opts = append(opts, content.FormOption{Value: e.Code, Label: e.Label})
		}
	default:
		if _, ok := ff.Config["options"]; !ok {
			return
		}
		opts, _ = content.FormOptions(ff.Field)
	}
	chosen := map[string]bool{}
	if ff.Type != "ranking" {
		for _, s := range raw {
			chosen[s] = true
		}
	}
	for i, o := range opts {
		so := SiteFormOption{
			Value:    o.Value,
			Label:    o.Label,
			ID:       f.ID + "-" + strconv.Itoa(i+1),
			Selected: chosen[o.Value],
		}
		if o.Image != "" {
			if u, err := b.c.AssetURL(b.ctx, o.Image); err == nil {
				so.Image = u
			}
		}
		if ff.Type == "ranking" {
			at := rankedPosition(raw, o.Value)
			for p := 1; p <= len(opts); p++ {
				so.Positions = append(so.Positions, SiteFormPosition{
					Value: strconv.Itoa(p) + ":" + o.Value, Label: strconv.Itoa(p), Selected: p == at,
				})
			}
		}
		f.Options = append(f.Options, so)
	}
}

// rankedPosition returns the position a ranking post gave an option: its
// "POSITION:VALUE" item's position, or its place in a list posted in
// order. It is 0 for an option left unranked.
func rankedPosition(raw []string, value string) int {
	for i, s := range raw {
		if s == value {
			return i + 1
		}
		if pos, v, ok := strings.Cut(s, ":"); ok && v == value {
			if n, err := strconv.Atoi(pos); err == nil && n > 0 {
				return n
			}
		}
	}

	return 0
}

// fieldAttrs builds a field's Attrs. Every value is escaped.
func fieldAttrs(f SiteFormField, ff content.FormField) template.HTMLAttr {
	var a attrBuilder
	a.str("id", f.ID)
	if !f.Input && ff.Type != "group" {
		return a.build()
	}
	if described := f.describedBy(); described != "" {
		a.str("aria-describedby", described)
	}
	if choiceGroups[ff.Type] || ff.Type == "group" {
		return a.build()
	}
	a.str("name", f.Name)
	if f.Required {
		a.flag("required")
	}
	if f.Error != "" {
		a.str("aria-invalid", "true")
	}
	if ac := cmp.Or(stringOf(f.Config["autocomplete"]), defaultAutocomplete[ff.Type]); ac != "" {
		a.str("autocomplete", ac)
	}
	if f.Placeholder != "" && ff.Type != "select" && ff.Type != "dictionary" {
		a.str("placeholder", f.Placeholder)
	}
	switch ff.Type {
	case "text", "textarea":
		max := int64(10000)
		if n, ok := intOf(f.Config["max_length"]); ok && n > 0 {
			max = n
		}
		a.str("maxlength", strconv.FormatInt(max, 10))
		if ff.Type == "textarea" {
			rows := int64(5)
			if n, ok := intOf(f.Config["rows"]); ok && n > 0 {
				rows = n
			}
			a.str("rows", strconv.FormatInt(rows, 10))
		}
	case "number":
		places, _ := intOf(f.Config["decimals"])
		a.str("step", stepFor(places))
		a.bound(f.Config, "min")
		a.bound(f.Config, "max")
	case "currency":
		a.str("step", "0.01")
		a.str("inputmode", "decimal")
		a.bound(f.Config, "min")
		a.bound(f.Config, "max")
	case "date":
		a.bound(f.Config, "min")
		a.bound(f.Config, "max")
	case "upload":
		if exts := uploadExtensions(content.Field{Config: f.Config}); len(exts) > 0 {
			dotted := make([]string, len(exts))
			for i, e := range exts {
				dotted[i] = "." + e
			}
			a.str("accept", strings.Join(dotted, ","))
		}
		if n, ok := intOf(f.Config["max_files"]); ok && n > 1 {
			a.flag("multiple")
		}
	}

	return a.build()
}

// defaultAutocomplete are the autocomplete tokens of types that have one.
var defaultAutocomplete = map[string]string{"name": "name", "email": "email", "phone": "tel", "url": "url"}

// describedBy returns the ids of the elements that describe the field: its
// instructions and its error.
func (f SiteFormField) describedBy() string {
	var ids []string
	if f.Type == "ranking" {
		ids = append(ids, f.ID+"-hint")
	}
	if f.Instructions != "" {
		ids = append(ids, f.ID+"-instructions")
	}
	if f.Error != "" {
		ids = append(ids, f.ID+"-error")
	}

	return strings.Join(ids, " ")
}

// stepFor returns the step of a number input that takes that many decimal
// places.
func stepFor(places int64) string {
	if places <= 0 {
		return "1"
	}
	places = min(places, 12)

	return "0." + strings.Repeat("0", int(places)-1) + "1"
}

// attrBuilder writes HTML attributes, escaping every value.
type attrBuilder struct {
	parts []string
}

func (a *attrBuilder) str(name, value string) {
	a.parts = append(a.parts, name+`="`+template.HTMLEscapeString(value)+`"`)
}

func (a *attrBuilder) flag(name string) { a.parts = append(a.parts, name) }

// bound adds a min or max attribute from the config, unless it is the word
// "today", which a browser can't be told.
func (a *attrBuilder) bound(config map[string]any, key string) {
	v, ok := config[key]
	if !ok || v == nil {
		return
	}
	if s := fmt.Sprint(v); s != "today" {
		a.str(key, s)
	}
}

func (a *attrBuilder) build() template.HTMLAttr {
	return template.HTMLAttr(strings.Join(a.parts, " "))
}

// stringOf returns v when it is a string, and "" otherwise.
func stringOf(v any) string {
	s, _ := v.(string)

	return s
}

// intOf reads a whole number from a config value.
func intOf(v any) (int64, bool) {
	switch n := v.(type) {
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)

		return i, err == nil
	case json.Number:
		i, err := n.Int64()

		return i, err == nil
	}

	return toInt(v)
}

// configBoolOf reads a boolean from a field's config.
func configBoolOf(config map[string]any, key string) bool {
	b, _ := config[key].(bool)

	return b
}

// Text returns the value as the text of a single-valued field, "" for none.
func (f SiteFormField) Text() string {
	switch v := f.Value.(type) {
	case string:
		return v
	case nil:
		return ""
	case bool, int, int64, float64:
		return fmt.Sprint(v)
	}

	return ""
}

// appFieldView is the prefix of the application's views for the field types
// it added.
const appFieldView = "skriveri.form.fields."

// HTML draws the field with its view, skriveri::form.fields.<type>, which
// an application may replace at
// resources/views/vendor/skriveri/form/fields/<type>.html. The view
// receives the field, and the view of a group draws its fields with HTML in
// turn. A field type the application added has its view at
// resources/views/skriveri/form/fields/<type>.html (the package's namespace
// takes no other views). It fails with a message naming that file when there
// is no view for the type.
func (f SiteFormField) HTML() (template.HTML, error) {
	if f.ctx == nil {
		return "", fmt.Errorf("skriveri: field %q was not built for a page: draw it from the form skriveriForm returns", f.Handle)
	}
	name := f.View
	if !view.Exists(f.ctx, name) {
		// A field type the application added has no view in the package's
		// namespace, which only the package's own views may fill: the
		// application's view is resources/views/skriveri/form/fields/<type>.html.
		name = appFieldView + f.Type
		if !view.Exists(f.ctx, name) {
			return "", fmt.Errorf("skriveri: there is no view for the form field type %q: create resources/views/skriveri/form/fields/%s.html, which receives the field (a skriveri.SiteFormField) and draws it", f.Type, f.Type)
		}
	}
	out, err := view.Render(f.ctx, name, f)
	if err != nil {
		return "", fmt.Errorf("skriveri: drawing field %q with the view %s: %w", f.Handle, name, err)
	}

	return template.HTML(out), nil
}

// FormProps returns a form for an Inertia page: what [SiteForm] holds, in
// JSON keys (handle, title, id, action, submit_label, honeypot, sections,
// fields, multipart, submitted, success, restricted, restriction_message,
// errors, problems), with each field's label, name, id, value,
// error, options, and condition. ctx is the request, so the flashed
// success, errors, and old input of this form reach the page:
//
//	props, err := cms.FormProps(r, "contact")
//
// An Inertia form posts to the action with the _token and field names,
// reading its errors from the error bag "skriveri-<handle>". An unknown
// handle is an error matching [storage.ErrNotFound] that names the forms
// there are.
func (c *CMS) FormProps(ctx context.Context, handle string) (map[string]any, error) {
	f, err := c.siteForm(ctx, handle)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return nil, fmt.Errorf("skriveri: describing form %q for the page: %w", handle, err)
	}
	var props map[string]any
	if err := json.Unmarshal(raw, &props); err != nil {
		return nil, fmt.Errorf("skriveri: describing form %q for the page: %w", handle, err)
	}

	return props, nil
}

// --- submissions on the page ---

// defaultSiteSubmissions is how many submissions skriveriSubmissions
// returns unless it is told.
const defaultSiteSubmissions = 10

// siteSubmissions returns the newest submitted, non-spam submissions of a
// form for a page. It does not ask for the view permission: a page that
// lists submissions publishes them, which the form's author chose by
// putting it there.
func (c *CMS) siteSubmissions(ctx context.Context, handle string, limit int) ([]*SiteSubmission, error) {
	markStaticDynamic(ctx)
	form, err := c.findForm(ctx, handle)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, c.unknownFormError(ctx, handle)
	}
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultSiteSubmissions
	}
	limit = min(limit, maxSubmissionsLimit)
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	repo, err := c.SubmissionStore()
	if err != nil {
		return nil, err
	}
	list, err := repo.List(ctx, storage.SubmissionQuery{Form: handle, Site: site, Status: content.SubmissionSubmitted, Limit: limit})
	if err != nil {
		return nil, err
	}
	fields := form.InputFields(c.forms.types)
	out := make([]*SiteSubmission, 0, len(list))
	for _, s := range list {
		if s.Spam() {
			continue
		}
		sub := &SiteSubmission{ID: s.ID, Date: s.CreatedAt, display: map[string]string{}}
		for _, ff := range fields {
			v, ok := s.Data[ff.Handle]
			if !ok {
				continue
			}
			field := SiteSubmissionField{Handle: ff.Handle, Label: cmp.Or(ff.Display, titleize(ff.Handle)), Type: ff.Type}
			if t, ok := c.forms.types.Get(ff.Type); ok {
				field.Display = t.Display(ff.Field, v)
			} else {
				field.Display = fmt.Sprint(v)
			}
			if ff.Type != uploadFieldType {
				field.Value = v
			}
			sub.Fields = append(sub.Fields, field)
			sub.display[ff.Handle] = field.Display
		}
		out = append(out, sub)
	}

	return out, nil
}
