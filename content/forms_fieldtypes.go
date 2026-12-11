package content

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// FormFieldType is a kind of field in a form, as a visitor meets it. It
// extends [FieldType], whose Normalize checks a value and returns it in the
// form it is stored in, Describe says what a valid value looks like, and
// Schema describes it in JSON Schema. A type may also implement
// [ConfigChecker] to refuse an invalid or unknown [Field.Config].
//
// A form field type is a value: it holds no state of its own, and is used
// by every form that names it. Applications add types to a registry
// ([FormFieldTypes.Register]); a type's front-end view is
// `skriveri::form.fields.<name>`.
type FormFieldType interface {
	FieldType
	// Input reports whether the type takes a value. A layout type (a
	// heading, a spacer, a group) does not: it has no value, no
	// validation, and no column.
	Input() bool
	// Coerce turns what an HTML form posted for the field (every value
	// under its name, nil when there was none) into the value Normalize
	// takes, or nil when there is none. It does not validate: a value
	// Normalize refuses is Normalize's to report.
	Coerce(f Field, raw []string) any
	// Display words a stored value for people: in emails, CSV files, and
	// tables ("Yes", "Sales", "4 of 5"). It returns "" for no value.
	Display(f Field, v any) string
	// Fake returns a plausible value for the field, which Normalize
	// accepts, drawn from r so that the same generator gives the same
	// value; or nil for a type with no value. It must not use any other
	// source of randomness.
	Fake(f Field, r *rand.Rand) any
}

// FormFieldTypes is a registry of form field types, keyed by name. It is
// safe for concurrent use.
type FormFieldTypes struct {
	mu    sync.RWMutex
	types map[string]FormFieldType
}

// NewFormFieldTypes returns a registry holding the built-in form field
// types. To add a built-in type, write it in a file of its own and add it
// to the list here.
func NewFormFieldTypes() *FormFieldTypes {
	r := &FormFieldTypes{types: map[string]FormFieldType{}}
	for _, t := range []FormFieldType{
		formTextType{name: "text"},
		formTextType{name: "textarea", multiline: true},
		formEmailType{},
		formNameType{},
		formURLType{},
		formPhoneType{},
		formNumberType{},
		formCurrencyType{},
		formDateType{},
		formTimeType{},
		formSelectType{name: "select"},
		formSelectType{name: "radio"},
		formCheckboxesType{},
		formImageChoiceType{},
		formYesNoType{},
		formToggleType{},
		formDictionaryType{},
		formScaleType{},
		formRatingType{},
		formRankingType{},
		formUploadType{},
		layoutType{name: "heading"},
		layoutType{name: "paragraph"},
		layoutType{name: "banner"},
		layoutType{name: "spacer"},
		layoutType{name: "group"},
	} {
		r.Register(t)
	}

	return r
}

// Register adds a form field type, replacing any type with the same name.
func (r *FormFieldTypes) Register(t FormFieldType) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.types == nil {
		r.types = map[string]FormFieldType{}
	}
	r.types[t.Name()] = t
}

// Get returns the form field type with the given name. It is safe to call
// on a nil registry, which has no types.
func (r *FormFieldTypes) Get(name string) (FormFieldType, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.types[name]

	return t, ok
}

// Names returns the registered type names in sorted order.
func (r *FormFieldTypes) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.types))
	for n := range r.types {
		names = append(names, n)
	}
	sort.Strings(names)

	return names
}

// --- helpers for form field types ---

// defaultFormTextMax is the longest text a text field takes when it has no
// max_length of its own, in characters: nothing a visitor types is
// unbounded.
const defaultFormTextMax = 10000

// formMaxLength returns the field's max_length config, or
// [defaultFormTextMax].
func formMaxLength(f Field) int64 {
	if max, ok := configInt(f, "max_length"); ok && max > 0 {
		return max
	}

	return defaultFormTextMax
}

// The config keys every input field type may carry, besides its own.
var commonInputConfigKeys = []string{"placeholder", "autocomplete", "width"}

// checkFormConfig checks a form field's config: it refuses keys other than
// the common input keys (placeholder, autocomplete, width) and own, so a
// misspelt option is an error rather than ignored, and checks the common
// keys' values. A type calls it first from CheckConfig and then checks its
// own keys (see checkConfigInt, checkConfigBool, formOptions). Pass
// input=false for a layout type, which takes only its own keys.
func checkFormConfig(f Field, input bool, own ...string) error {
	allowed := append([]string{}, own...)
	if input {
		allowed = append(allowed, commonInputConfigKeys...)
	}
	var unknown []string
	for k := range f.Config {
		if !inList(allowed, k) {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		sort.Strings(allowed)
		if len(allowed) == 0 {
			return fmt.Errorf("config %s is not used by the %q field type, which takes no config; remove it", quoteList(unknown), f.Type)
		}

		return fmt.Errorf("config %s is not used by the %q field type; use one of %s", quoteList(unknown), f.Type, quoteList(allowed))
	}
	if !input {
		return nil
	}
	for _, key := range []string{"placeholder", "autocomplete"} {
		if err := checkConfigString(f, key); err != nil {
			return err
		}
	}
	if v, ok := f.Config["width"]; ok && v != nil {
		if s, _ := v.(string); s != "full" && s != "half" {
			return fmt.Errorf(`config "width" must be "full" or "half"; got %s`, got(v))
		}
	}

	return nil
}

// checkConfigString checks that a config key, when set, is a string of at
// most 200 characters without line breaks.
func checkConfigString(f Field, key string) error {
	v, ok := f.Config[key]
	if !ok || v == nil {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("config %q must be text; got %s", key, got(v))
	}
	if strings.ContainsAny(s, "\r\n") || utf8.RuneCountInString(s) > 200 {
		return fmt.Errorf("config %q must be one line of at most 200 characters", key)
	}

	return nil
}

// formOption is one choice of a select, radio, checkboxes, image choice, or
// ranking field.
type formOption struct {
	// value is what is stored, label what the visitor sees (the value when
	// no label is written), and image an asset path for an image choice
	// ("" for none).
	value, label, image string
}

// formOptions reads a field's "options" config, in the order written. It
// accepts a list of values, a list of {value, label, image} objects, or a
// map of value to label. Values are written as text; whole numbers and
// booleans are read as their text, so `options: [1, 2, 3]` works. Unlike a
// list, a map carries no order once decoded from YAML or JSON, so a map's
// options are sorted by value; write a list to keep an order. It returns an
// error saying what a valid value looks like when the config is missing,
// empty, malformed, or repeats a value.
func formOptions(f Field) ([]formOption, error) {
	raw, ok := f.Config["options"]
	if !ok || raw == nil {
		return nil, fmt.Errorf(`config "options" is required: list the allowed values, such as ["sales", "support"], or a map of value to label such as {sales: Sales, support: Support}`)
	}
	var opts []formOption
	switch x := raw.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			label, ok := optionText(x[k])
			if !ok {
				return nil, fmt.Errorf(`config "options": the label of %q must be text; got %s`, k, got(x[k]))
			}
			opts = append(opts, formOption{value: k, label: label})
		}
	case map[string]string:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			opts = append(opts, formOption{value: k, label: x[k]})
		}
	default:
		items, ok := listItems(raw)
		if !ok {
			return nil, fmt.Errorf(`config "options" must be a list of values or of {value, label} objects, or a map of value to label; got %s`, got(raw))
		}
		for i, item := range items {
			switch it := item.(type) {
			case map[string]any:
				for k := range it {
					if k != "value" && k != "label" && k != "image" {
						return nil, fmt.Errorf(`config "options" item %d has an unknown key %q: use value, label, and image`, i, k)
					}
				}
				v, vok := optionText(it["value"])
				if !vok || it["value"] == nil {
					return nil, fmt.Errorf(`config "options" item %d needs a value, such as {value: sales, label: Sales}`, i)
				}
				o := formOption{value: v, label: v}
				if l, ok := it["label"]; ok && l != nil {
					label, lok := optionText(l)
					if !lok {
						return nil, fmt.Errorf(`config "options" item %d: label must be text; got %s`, i, got(l))
					}
					if label != "" {
						o.label = label
					}
				}
				if im, ok := it["image"]; ok && im != nil {
					s, isString := im.(string)
					if !isString {
						return nil, fmt.Errorf(`config "options" item %d: image must be an asset path; got %s`, i, got(im))
					}
					o.image = s
				}
				opts = append(opts, o)
			default:
				v, ok := optionText(item)
				if !ok || item == nil {
					return nil, fmt.Errorf(`config "options" item %d must be a value or a {value, label} object; got %s`, i, got(item))
				}
				opts = append(opts, formOption{value: v, label: v})
			}
		}
	}
	seen := map[string]bool{}
	for i, o := range opts {
		if o.value == "" {
			return nil, fmt.Errorf(`config "options" item %d has an empty value`, i)
		}
		if seen[o.value] {
			return nil, fmt.Errorf(`config "options" lists %q more than once`, o.value)
		}
		seen[o.value] = true
	}
	if len(opts) == 0 {
		return nil, fmt.Errorf(`config "options" must list at least one value`)
	}

	return opts, nil
}

// optionText reads an option's value or label: text, or a whole number or
// boolean as its text.
func optionText(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	}
	if i, ok := toInt64(v); ok {
		return strconv.FormatInt(i, 10), true
	}

	return "", false
}

// formOptionValues returns the options' values, in order.
func formOptionValues(opts []formOption) []string {
	vals := make([]string, len(opts))
	for i, o := range opts {
		vals[i] = o.value
	}

	return vals
}

// formOptionLabel returns the label of the option with the given value, or
// the value itself when there is none.
func formOptionLabel(opts []formOption, value string) string {
	for _, o := range opts {
		if o.value == value {
			return o.label
		}
	}

	return value
}

// firstFormValue returns the first of the values posted under a field's
// name, for a field that takes one value, and whether there was any.
func firstFormValue(raw []string) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}

	return raw[0], true
}

// stripFormControls removes the characters that do nothing for a reader and
// can do harm to a terminal or to the order text is shown in: the C0 control
// characters except line feed and tab, DEL, the C1 control characters
// (U+0080 to U+009F), and the bidirectional override and isolate characters
// (U+202A to U+202E and U+2066 to U+2069). The joiners (U+200D, U+200C),
// which some scripts and emoji need, stay.
func stripFormControls(s string) string {
	clean := func(r rune) bool {
		switch {
		case r == '\n' || r == '\t':
			return true
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return false
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return false
		}

		return true
	}
	if !strings.ContainsFunc(s, func(r rune) bool { return !clean(r) }) {
		return s
	}

	return strings.Map(func(r rune) rune {
		if clean(r) {
			return r
		}

		return -1
	}, s)
}

// cleanFormText prepares text a visitor typed: it refuses invalid UTF-8 and
// NUL characters (which no store takes), turns line breaks into "\n" (a
// browser posts "\r\n"), removes control and bidirectional override
// characters (see stripFormControls), and trims the space around it. A single-line field
// then refuses a line break inside.
func cleanFormText(v any, multiline bool, describe string) (string, *FieldError) {
	s, ok := v.(string)
	if !ok {
		return "", Invalid("type", "must be %s; got %s", describe, got(v))
	}
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return "", Invalid("type", "must be %s; it contains characters that cannot be stored", describe)
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = stripFormControls(s)
	s = strings.TrimSpace(s)
	if !multiline && strings.Contains(s, "\n") {
		return "", Invalid("single_line", "must be %s, without line breaks", describe)
	}

	return s, nil
}

// checkFormTextLength refuses text longer than the field's max_length (or
// the default cap), counting characters.
func checkFormTextLength(f Field, s string) *FieldError {
	max := formMaxLength(f)
	if n := utf8.RuneCountInString(s); int64(n) > max {
		return Invalid("max_length", "must be at most %d characters; got %d", max, n).With("max", max)
	}

	return nil
}

// truncateRunes cuts s to at most n characters and trims the space at the
// end.
func truncateRunes(s string, n int64) string {
	if int64(utf8.RuneCountInString(s)) <= n {
		return s
	}

	return strings.TrimSpace(string([]rune(s)[:n]))
}

// displayFormValue words a stored value in the plainest way, for types with
// nothing better: text as it is, true and false as "Yes" and "No", numbers
// without a trailing ".0", lists joined with ", ", nil as "".
func displayFormValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "Yes"
		}

		return "No"
	}
	if items, ok := listItems(v); ok {
		parts := make([]string, len(items))
		for i, it := range items {
			parts[i] = displayFormValue(it)
		}

		return strings.Join(parts, ", ")
	}
	switch s := scalarOf(v).(type) {
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	case string:
		return s
	}

	return fmt.Sprint(v)
}

// The word lists fake values are drawn from. They are never modified.
var (
	fakeFirstNames = []string{"Ada", "Grace", "Alan", "Linus", "Margaret", "Edsger", "Barbara", "Dennis", "Katherine", "Tim"}
	fakeLastNames  = []string{"Lovelace", "Hopper", "Turing", "Torvalds", "Hamilton", "Dijkstra", "Liskov", "Ritchie", "Johnson", "Berners-Lee"}
	fakeDomains    = []string{"example.com", "example.org", "example.net"}
	fakeWords      = []string{"quiet", "river", "lantern", "garden", "signal", "copper", "meadow", "harbour", "paper", "window", "orchard", "compass", "thread", "morning", "pebble", "ember"}
)

// fakeName returns a person's name drawn from r.
func fakeName(r *rand.Rand) string {
	first := fakeFirstNames[r.IntN(len(fakeFirstNames))]
	last := fakeLastNames[r.IntN(len(fakeLastNames))]

	return first + " " + last
}

// fakeSentence returns a short sentence of words drawn from r.
func fakeSentence(r *rand.Rand) string {
	n := 4 + r.IntN(6)
	words := make([]string, n)
	for i := range words {
		words[i] = fakeWords[r.IntN(len(fakeWords))]
	}
	s := strings.Join(words, " ")

	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// --- text and textarea ---

type formTextType struct {
	name      string
	multiline bool
}

func (t formTextType) Name() string { return t.name }

func (t formTextType) Input() bool { return true }

func (t formTextType) Describe(f Field) string {
	d := "a single line of text"
	if t.multiline {
		d = "text, which may span several lines"
	}

	return fmt.Sprintf("%s of at most %d characters", d, formMaxLength(f))
}

func (t formTextType) Normalize(f Field, v any) (any, error) {
	s, err := cleanFormText(v, t.multiline, t.Describe(f))
	if err != nil {
		return nil, err
	}
	if err := checkFormTextLength(f, s); err != nil {
		return nil, err
	}

	return s, nil
}

func (t formTextType) Schema(f Field) map[string]any {
	s := map[string]any{"type": "string", "maxLength": formMaxLength(f)}
	if !t.multiline {
		s["pattern"] = `^[^\r\n]*$`
	}

	return s
}

func (t formTextType) CheckConfig(f Field) error {
	if t.multiline {
		if err := checkFormConfig(f, true, "max_length", "rows"); err != nil {
			return err
		}
		if err := checkConfigInt(f, "rows", true); err != nil {
			return err
		}
	} else if err := checkFormConfig(f, true, "max_length"); err != nil {
		return err
	}

	return checkConfigInt(f, "max_length", true)
}

func (t formTextType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok {
		return nil
	}

	return s
}

func (t formTextType) Display(f Field, v any) string { return displayFormValue(v) }

func (t formTextType) Fake(f Field, r *rand.Rand) any {
	max := formMaxLength(f)
	if !t.multiline {
		n := 2 + r.IntN(3)
		words := make([]string, n)
		for i := range words {
			words[i] = fakeWords[r.IntN(len(fakeWords))]
		}
		s := strings.Join(words, " ")

		return truncateRunes(strings.ToUpper(s[:1])+s[1:], max)
	}
	paragraphs := 1 + r.IntN(2)
	parts := make([]string, paragraphs)
	for i := range parts {
		sentences := 1 + r.IntN(3)
		ss := make([]string, sentences)
		for j := range ss {
			ss[j] = fakeSentence(r)
		}
		parts[i] = strings.Join(ss, " ")
	}

	return truncateRunes(strings.Join(parts, "\n\n"), max)
}

// --- email ---

// formEmailType is a visitor's email address: the content email type's
// rules, with the common input config and a form's coercion.
type formEmailType struct{ emailType }

func (formEmailType) Input() bool { return true }

// Normalize cleans the text as every single-line form field does, then
// checks it as the email type does.
func (t formEmailType) Normalize(f Field, v any) (any, error) {
	if s, ok := v.(string); ok {
		clean, err := cleanFormText(s, false, t.Describe(f))
		if err != nil {
			return nil, err
		}
		v = clean
	}

	return t.emailType.Normalize(f, v)
}

func (formEmailType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formEmailType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok {
		return nil
	}

	return s
}

func (formEmailType) Display(f Field, v any) string { return displayFormValue(v) }

func (formEmailType) Fake(f Field, r *rand.Rand) any {
	first := strings.ToLower(fakeFirstNames[r.IntN(len(fakeFirstNames))])
	last := strings.ToLower(strings.ReplaceAll(fakeLastNames[r.IntN(len(fakeLastNames))], "-", ""))
	domain := fakeDomains[r.IntN(len(fakeDomains))]

	return first + "." + last + "@" + domain
}

// --- layout: heading, paragraph, banner, spacer, group ---

// layoutType is a field that shows something and takes no value: a
// heading, a paragraph, a banner, a spacer, or a group of other fields.
type layoutType struct{ name string }

func (t layoutType) Name() string { return t.name }

func (layoutType) Input() bool { return false }

func (t layoutType) Describe(f Field) string {
	return fmt.Sprintf("nothing: a %s field shows content and takes no value", t.name)
}

func (t layoutType) Normalize(f Field, v any) (any, error) {
	return nil, Invalid("type", "a %s field takes no value; remove it", t.name)
}

func (layoutType) Schema(f Field) map[string]any { return map[string]any{} }

// bannerTones are the tones of a banner, the first being the default.
var bannerTones = []string{"info", "success", "warning"}

func (t layoutType) CheckConfig(f Field) error {
	switch t.name {
	case "heading", "paragraph":
		if err := checkFormConfig(f, false, "text"); err != nil {
			return err
		}

		return checkFormLayoutText(f)
	case "banner":
		if err := checkFormConfig(f, false, "text", "tone"); err != nil {
			return err
		}
		if err := checkFormLayoutText(f); err != nil {
			return err
		}
		if v, ok := f.Config["tone"]; ok && v != nil {
			if s, _ := v.(string); !inList(bannerTones, s) {
				return fmt.Errorf(`config "tone" must be one of %s; got %s`, quoteList(bannerTones), got(v))
			}
		}

		return nil
	}

	return checkFormConfig(f, false)
}

// checkFormLayoutText checks the "text" config of a heading, paragraph, or
// banner: text, which may span lines only in a paragraph or banner.
func checkFormLayoutText(f Field) error {
	v, ok := f.Config["text"]
	if !ok || v == nil {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf(`config "text" must be text; got %s`, got(v))
	}
	if f.Type == "heading" && strings.ContainsAny(s, "\r\n") {
		return fmt.Errorf(`config "text" of a heading must be one line`)
	}
	if utf8.RuneCountInString(s) > defaultFormTextMax {
		return fmt.Errorf(`config "text" must be at most %d characters`, defaultFormTextMax)
	}

	return nil
}

func (layoutType) Coerce(f Field, raw []string) any { return nil }

func (layoutType) Display(f Field, v any) string { return "" }

func (layoutType) Fake(f Field, r *rand.Rand) any { return nil }
