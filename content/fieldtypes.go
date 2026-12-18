package content

import (
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// FieldType validates, normalises, and describes one kind of field value.
//
// Normalised values use a small set of Go types so every storage driver can
// round-trip them: string, bool, int64, time.Time, and []string, and, for
// compound types (see [CompoundType]), map[string]any and []any of
// map[string]any holding values of those types.
type FieldType interface {
	// Name is the type's name as used in blueprints, such as "text".
	Name() string
	// Describe says what a valid value looks like for the field, such as
	// `one of "news", "tips"`. It is used in error messages and schemas.
	Describe(f Field) string
	// Normalize checks a non-nil value and returns it in normalised form.
	// It returns a *FieldError (see [Invalid]) when the value is invalid.
	Normalize(f Field, value any) (any, error)
	// Schema returns a JSON Schema fragment for the field's value.
	Schema(f Field) map[string]any
}

// ConfigChecker is implemented by field types whose fields take options in
// [Field.Config]. CheckConfig reports invalid or missing options.
type ConfigChecker interface {
	CheckConfig(f Field) error
}

// FieldTypes is a registry of field types, keyed by name. It is safe for
// concurrent use.
type FieldTypes struct {
	mu    sync.RWMutex
	types map[string]FieldType

	// parent and keep make a short-lived view of a registry, used while
	// normalising one value: the view reads and registers types through
	// parent, and keep says which replicator sets of a type the blueprint
	// no longer defines are kept (see keepScope). Nil for a registry.
	parent *FieldTypes
	keep   *keepScope
}

// NewFieldTypes returns a registry holding the built-in field types: text,
// textarea, email, markdown, toggle, select, date, integer, slug, entries,
// assets, terms, and form, and the compound types group, grid, and
// replicator. The compound types normalise their children with the
// registry they were made for, so a type registered later is used inside
// them too.
func NewFieldTypes() *FieldTypes {
	r := &FieldTypes{types: map[string]FieldType{}}
	for _, t := range []FieldType{
		textType{name: "text"},
		textType{name: "textarea", multiline: true},
		textType{name: "markdown", multiline: true, markdown: true},
		emailType{},
		toggleType{},
		selectType{},
		dateType{},
		integerType{},
		slugType{},
		entriesType{},
		assetsType{},
		termsType{},
		formType{},
		compoundType{name: GroupFieldType, shape: ShapeGroup, types: r},
		compoundType{name: GridFieldType, shape: ShapeGrid, types: r},
		compoundType{name: ReplicatorFieldType, shape: ShapeReplicator, types: r},
	} {
		r.Register(t)
	}
	return r
}

// Register adds a field type, replacing any type with the same name.
func (r *FieldTypes) Register(t FieldType) {
	if r.parent != nil {
		r.parent.Register(t)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.types == nil {
		r.types = map[string]FieldType{}
	}
	r.types[t.Name()] = t
}

// Get returns the field type with the given name.
func (r *FieldTypes) Get(name string) (FieldType, bool) {
	if r == nil {
		return nil, false
	}
	if r.parent != nil {
		return r.parent.Get(name)
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.types[name]
	return t, ok
}

// Names returns the registered type names in sorted order.
func (r *FieldTypes) Names() []string {
	if r.parent != nil {
		return r.parent.Names()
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

// --- helpers ---

// got summarises a value for an error message.
func got(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		if utf8.RuneCountInString(x) > 40 {
			x = string([]rune(x)[:40]) + "..."
		}
		return "string " + strconv.Quote(x)
	case bool:
		return fmt.Sprintf("boolean %v", x)
	case time.Time:
		return "time " + x.Format(time.RFC3339)
	case json.Number:
		return "number " + x.String()
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprintf("number %v", v)
	case reflect.Slice, reflect.Array:
		return fmt.Sprintf("a list of %d items", rv.Len())
	case reflect.Map, reflect.Struct:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

// toInt64 converts any integer-valued number to int64.
func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		f, err := x.Float64()
		if err != nil {
			return 0, false
		}
		return toInt64(f)
	case float64:
		if x != math.Trunc(x) || x < math.MinInt64 || x >= math.MaxInt64 {
			return 0, false
		}
		return int64(x), true
	case float32:
		return toInt64(float64(x))
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if rv.Uint() > math.MaxInt64 {
			return 0, false
		}
		return int64(rv.Uint()), true
	}
	return 0, false
}

// toStringList converts []string or a list of strings to []string. On
// failure it returns the index of the first non-string item, or -1 when v
// is not a list at all.
func toStringList(v any) ([]string, int) {
	switch x := v.(type) {
	case []string:
		return append([]string{}, x...), 0
	case string, nil:
		return nil, -1
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, -1
	}
	out := make([]string, rv.Len())
	for i := range out {
		s, ok := rv.Index(i).Interface().(string)
		if !ok {
			return nil, i
		}
		out[i] = s
	}
	return out, 0
}

func configInt(f Field, key string) (int64, bool) {
	v, ok := f.Config[key]
	if !ok || v == nil {
		return 0, false
	}
	return toInt64(v)
}

func configBool(f Field, key string) bool {
	b, _ := f.Config[key].(bool)
	return b
}

func checkConfigInt(f Field, key string, positive bool) error {
	v, ok := f.Config[key]
	if !ok || v == nil {
		return nil
	}
	i, ok := toInt64(v)
	if !ok || (positive && i <= 0) {
		return fmt.Errorf("config %q must be a positive whole number; got %s", key, got(v))
	}
	return nil
}

func checkConfigBool(f Field, key string) error {
	v, ok := f.Config[key]
	if !ok || v == nil {
		return nil
	}
	if _, ok := v.(bool); !ok {
		return fmt.Errorf("config %q must be true or false; got %s", key, got(v))
	}
	return nil
}

func quoteList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}

// listRules checks uniqueness and max_items for a normalised list.
func listRules(f Field, items []string) error {
	seen := make(map[string]bool, len(items))
	for i, s := range items {
		if seen[s] {
			return Invalid("unique", "item %d (%q) appears more than once; list each value once", i, s).With("item", i)
		}
		seen[s] = true
	}
	if max, ok := configInt(f, "max_items"); ok && int64(len(items)) > max {
		return Invalid("max_items", "must have at most %d items; got %d", max, len(items)).With("max", max)
	}
	return nil
}

// --- text, textarea, markdown ---

type textType struct {
	name      string
	multiline bool
	markdown  bool
}

func (t textType) Name() string { return t.name }

func (t textType) Describe(f Field) string {
	var d string
	switch {
	case t.markdown:
		d = "a Markdown string"
	case t.multiline:
		d = "a string, which may span several lines"
	default:
		d = "a single line of text"
	}
	if max, ok := configInt(f, "max_length"); ok {
		d += fmt.Sprintf(" of at most %d characters", max)
	}
	return d
}

func (t textType) Normalize(f Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if t.markdown {
		s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	}
	if !t.multiline && strings.ContainsAny(s, "\r\n") {
		return nil, Invalid("single_line", "must be a single line of text without line breaks")
	}
	if max, ok := configInt(f, "max_length"); ok {
		if n := utf8.RuneCountInString(s); int64(n) > max {
			return nil, Invalid("max_length", "must be at most %d characters; got %d", max, n).With("max", max)
		}
	}
	return s, nil
}

func (t textType) Schema(f Field) map[string]any {
	s := map[string]any{"type": "string"}
	if !t.multiline {
		s["pattern"] = `^[^\r\n]*$`
	}
	if t.markdown {
		s["contentMediaType"] = "text/markdown"
	}
	if max, ok := configInt(f, "max_length"); ok {
		s["maxLength"] = max
	}
	return s
}

func (t textType) CheckConfig(f Field) error { return checkConfigInt(f, "max_length", true) }

// --- email ---

// maxEmailLength is the longest email address an email field accepts: the
// limit of an address in a mail path (RFC 5321).
const maxEmailLength = 254

// ValidEmailAddress reports whether s is a single email address as an email
// field accepts it: at most 254 characters on one line, a bare address (no
// display name, angle brackets, or comment) that net/mail parses, with a
// dot in its domain, whose labels are well formed (see validEmailDomain: no
// domain literals, no IP addresses), and no "%" or "!" in its local part. It
// does not trim s.
func ValidEmailAddress(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > maxEmailLength || strings.ContainsAny(s, "\r\n") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return false
	}
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || strings.ContainsAny(s[:at], "%!") {
		// "%" and "!" in the local part are the source-routing forms of
		// old mail systems: a@b%c.com is mailed to a@b by way of c.com.
		return false
	}

	return validEmailDomain(s[at+1:])
}

// validEmailDomain reports whether domain is a host name an address may
// have: dotted, each label of 1 to 63 characters that does not start or end
// with a hyphen, and a last label that is not all digits (so an IP address
// is not a domain). A domain literal such as [127.0.0.1] is not a domain, and ASCII
// characters other than letters, digits, and hyphens are not allowed.
// Internationalised labels (é, ä, and so on) are allowed.
func validEmailDomain(domain string) bool {
	if !strings.Contains(domain, ".") || strings.ContainsAny(domain, "[]") {
		return false
	}
	for _, r := range domain {
		if r < utf8.RuneSelf && r != '.' && r != '-' && !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9') {
			return false
		}
	}
	labels := strings.Split(domain, ".")
	for _, l := range labels {
		if l == "" || utf8.RuneCountInString(l) > 63 || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return false
		}
	}
	last := labels[len(labels)-1]

	return strings.Trim(last, "0123456789") != ""
}

type emailType struct{}

func (emailType) Name() string { return "email" }

func (emailType) Describe(f Field) string {
	return `a single email address of at most 254 characters, such as "ada@example.com"`
}

func (t emailType) Normalize(f Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	s = strings.TrimSpace(s)
	if strings.ContainsAny(s, "\r\n") {
		return nil, Invalid("single_line", "must be a single line without line breaks: %s", t.Describe(f))
	}
	if n := utf8.RuneCountInString(s); n > maxEmailLength {
		return nil, Invalid("max_length", "must be at most %d characters; got %d", maxEmailLength, n).With("max", maxEmailLength)
	}
	if s == "" {
		// No value, as for the other text types: a required field refuses it.
		return s, nil
	}
	if !ValidEmailAddress(s) {
		return nil, Invalid("email", "must be %s; got %q", t.Describe(f), s)
	}

	return s, nil
}

func (emailType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "format": "email"}
}

// --- toggle ---

type toggleType struct{}

func (toggleType) Name() string            { return "toggle" }
func (toggleType) Describe(f Field) string { return "true or false" }

func (t toggleType) Normalize(f Field, v any) (any, error) {
	b, ok := v.(bool)
	if !ok {
		return nil, Invalid("type", "must be true or false (a boolean, not a string); got %s", got(v))
	}
	return b, nil
}

func (toggleType) Schema(f Field) map[string]any { return map[string]any{"type": "boolean"} }

// --- select ---

type selectType struct{}

type selectOption struct{ value, label string }

func selectOptions(f Field) ([]selectOption, error) {
	raw, ok := f.Config["options"]
	if !ok || raw == nil {
		return nil, fmt.Errorf(`config "options" is required: list the allowed values, such as ["news", "tips"]`)
	}
	rv := reflect.ValueOf(raw)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, fmt.Errorf(`config "options" must be a list of values or of {value, label} objects; got %s`, got(raw))
	}
	var opts []selectOption
	seen := map[string]bool{}
	for i := 0; i < rv.Len(); i++ {
		var o selectOption
		switch item := rv.Index(i).Interface().(type) {
		case string:
			o = selectOption{item, item}
		case map[string]any:
			v, _ := item["value"].(string)
			l, _ := item["label"].(string)
			o = selectOption{v, l}
			if o.label == "" {
				o.label = o.value
			}
		default:
			return nil, fmt.Errorf(`config "options" item %d must be a string or a {value, label} object; got %s`, i, got(item))
		}
		if o.value == "" {
			return nil, fmt.Errorf(`config "options" item %d has an empty value`, i)
		}
		if seen[o.value] {
			return nil, fmt.Errorf(`config "options" lists %q more than once`, o.value)
		}
		seen[o.value] = true
		opts = append(opts, o)
	}
	if len(opts) == 0 {
		return nil, fmt.Errorf(`config "options" must list at least one value`)
	}
	return opts, nil
}

func optionValues(opts []selectOption) []string {
	vals := make([]string, len(opts))
	for i, o := range opts {
		vals[i] = o.value
	}
	return vals
}

func (selectType) Name() string { return "select" }

func (selectType) Describe(f Field) string {
	opts, err := selectOptions(f)
	if err != nil {
		return "one of the field's options (the field has no valid options)"
	}
	if configBool(f, "multiple") {
		return "a list of distinct values, each one of " + quoteList(optionValues(opts))
	}
	return "one of " + quoteList(optionValues(opts))
}

func (t selectType) Normalize(f Field, v any) (any, error) {
	opts, err := selectOptions(f)
	if err != nil {
		return nil, Invalid("config", "cannot be validated: %v", err)
	}
	allowed := map[string]bool{}
	for _, o := range opts {
		allowed[o.value] = true
	}
	if configBool(f, "multiple") {
		items, bad := toStringList(v)
		if bad != 0 {
			if bad < 0 {
				return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
			}
			return nil, Invalid("type", "item %d must be a string; must be %s", bad, t.Describe(f))
		}
		for i, s := range items {
			if !allowed[s] {
				return nil, Invalid("options", "item %d (%q) is not an option; use one of %s", i, s, quoteList(optionValues(opts))).With("item", i).With("options", optionValues(opts))
			}
		}
		if err := listRules(f, items); err != nil {
			return nil, err
		}
		return items, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if !allowed[s] {
		return nil, Invalid("options", "must be %s; got %q", t.Describe(f), s).With("options", optionValues(opts))
	}
	return s, nil
}

func (selectType) Schema(f Field) map[string]any {
	opts, _ := selectOptions(f)
	enum := make([]any, len(opts))
	for i, o := range opts {
		enum[i] = o.value
	}
	item := map[string]any{"type": "string", "enum": enum}
	if configBool(f, "multiple") {
		s := map[string]any{"type": "array", "items": item, "uniqueItems": true}
		if max, ok := configInt(f, "max_items"); ok {
			s["maxItems"] = max
		}
		return s
	}
	return item
}

func (selectType) CheckConfig(f Field) error {
	if _, err := selectOptions(f); err != nil {
		return err
	}
	if err := checkConfigBool(f, "multiple"); err != nil {
		return err
	}
	return checkConfigInt(f, "max_items", true)
}

// --- date ---

type dateType struct{}

func (dateType) Name() string { return "date" }

func (dateType) Describe(f Field) string {
	if configBool(f, "time") {
		return `a date and time in RFC 3339 form, such as "2024-05-01T14:30:00Z"`
	}
	return `a date in YYYY-MM-DD form, such as "2024-05-01"`
}

func midnight(t time.Time) bool {
	h, m, s := t.Clock()
	return h == 0 && m == 0 && s == 0 && t.Nanosecond() == 0
}

func (d dateType) Normalize(f Field, v any) (any, error) {
	withTime := configBool(f, "time")
	var t time.Time
	switch x := v.(type) {
	case time.Time:
		t = x
	case string:
		var err error
		if t, err = time.Parse("2006-01-02", x); err != nil {
			if t, err = time.Parse(time.RFC3339, x); err != nil {
				return nil, Invalid("date", "must be %s; got %q", d.Describe(f), x).With("time", withTime)
			}
		}
	default:
		return nil, Invalid("type", "must be %s, written as a string; got %s", d.Describe(f), got(v))
	}
	t = t.UTC().Truncate(time.Second)
	if !withTime && !midnight(t) {
		return nil, Invalid("date", "must be %s, without a time of day; got %s", d.Describe(f), t.Format(time.RFC3339)).With("time", withTime)
	}
	return t, nil
}

func (dateType) Schema(f Field) map[string]any {
	if configBool(f, "time") {
		return map[string]any{"type": "string", "format": "date-time"}
	}
	return map[string]any{"type": "string", "format": "date"}
}

func (dateType) CheckConfig(f Field) error { return checkConfigBool(f, "time") }

// --- integer ---

type integerType struct{}

func (integerType) Name() string { return "integer" }

func (integerType) Describe(f Field) string {
	d := "a whole number, such as 42"
	min, hasMin := configInt(f, "min")
	max, hasMax := configInt(f, "max")
	switch {
	case hasMin && hasMax:
		d += fmt.Sprintf(", from %d to %d", min, max)
	case hasMin:
		d += fmt.Sprintf(", at least %d", min)
	case hasMax:
		d += fmt.Sprintf(", at most %d", max)
	}
	return d
}

func (t integerType) Normalize(f Field, v any) (any, error) {
	if _, isBool := v.(bool); isBool {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	i, ok := toInt64(v)
	if !ok {
		return nil, Invalid("type", "must be %s (a number, not a string); got %s", t.Describe(f), got(v))
	}
	if min, ok := configInt(f, "min"); ok && i < min {
		return nil, Invalid("min", "must be at least %d; got %d", min, i).With("min", min)
	}
	if max, ok := configInt(f, "max"); ok && i > max {
		return nil, Invalid("max", "must be at most %d; got %d", max, i).With("max", max)
	}
	return i, nil
}

func (integerType) Schema(f Field) map[string]any {
	s := map[string]any{"type": "integer"}
	if min, ok := configInt(f, "min"); ok {
		s["minimum"] = min
	}
	if max, ok := configInt(f, "max"); ok {
		s["maximum"] = max
	}
	return s
}

func (integerType) CheckConfig(f Field) error {
	for _, k := range []string{"min", "max"} {
		if v, ok := f.Config[k]; ok && v != nil {
			if _, ok := toInt64(v); !ok {
				return fmt.Errorf("config %q must be a whole number; got %s", k, got(v))
			}
		}
	}
	min, hasMin := configInt(f, "min")
	max, hasMax := configInt(f, "max")
	if hasMin && hasMax && min > max {
		return fmt.Errorf(`config "min" (%d) must not be greater than "max" (%d)`, min, max)
	}
	return nil
}

// --- slug ---

type slugType struct{}

func (slugType) Name() string { return "slug" }

func (slugType) Describe(f Field) string {
	return `a slug of lowercase letters and digits separated by single hyphens, such as "my-first-post"`
}

func (t slugType) Normalize(f Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if !ValidSlug(s) {
		return nil, Invalid("slug", "must be %s; got %q", t.Describe(f), s)
	}
	return s, nil
}

func (slugType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "pattern": `^[a-z0-9]+(?:-[a-z0-9]+)*$`, "maxLength": 200}
}

// --- entries ---

type entriesType struct{}

func (entriesType) Name() string { return "entries" }

func (entriesType) Describe(f Field) string {
	d := `a list of distinct entry IDs (26-character ULIDs such as "01HZY3N7Q8V9W0X1Y2Z3A4B5C6")`
	if c, _ := f.Config["collection"].(string); c != "" {
		d += fmt.Sprintf(" from collection %q", c)
	}
	return d
}

func (t entriesType) Normalize(f Field, v any) (any, error) {
	items, bad := toStringList(v)
	if bad != 0 {
		if bad < 0 {
			return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
		}
		return nil, Invalid("type", "item %d must be a string entry ID; must be %s", bad, t.Describe(f))
	}
	for i, id := range items {
		if !ValidID(id) {
			return nil, Invalid("entry_id", "item %d (%q) is not an entry ID; must be %s", i, id, t.Describe(f))
		}
	}
	if err := listRules(f, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (entriesType) Schema(f Field) map[string]any {
	s := map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string", "pattern": "^[0-9A-HJKMNP-TV-Z]{26}$"},
		"uniqueItems": true,
	}
	if max, ok := configInt(f, "max_items"); ok {
		s["maxItems"] = max
	}
	return s
}

func (entriesType) CheckConfig(f Field) error {
	if v, ok := f.Config["collection"]; ok && v != nil {
		c, isString := v.(string)
		if !isString || !ValidHandle(c) {
			return fmt.Errorf(`config "collection" must be a collection handle: %s; got %s`, HandleRule, got(v))
		}
	}
	return checkConfigInt(f, "max_items", true)
}

// --- assets ---

type assetsType struct{}

func (assetsType) Name() string { return "assets" }

func (assetsType) Describe(f Field) string {
	return `a list of distinct asset paths relative to the assets directory, such as ["images/cover.jpg"]`
}

func (t assetsType) Normalize(f Field, v any) (any, error) {
	items, bad := toStringList(v)
	if bad != 0 {
		if bad < 0 {
			return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
		}
		return nil, Invalid("type", "item %d must be a string path; must be %s", bad, t.Describe(f))
	}
	for i, p := range items {
		if !ValidAssetPath(p) {
			return nil, Invalid("path", `item %d (%q) is not a clean relative path: use forward slashes, no leading "/", no "." or ".." segments, such as "images/cover.jpg"`, i, p)
		}
	}
	if err := listRules(f, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (assetsType) Schema(f Field) map[string]any {
	s := map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string", "minLength": 1, "pattern": assetPathPattern},
		"uniqueItems": true,
	}
	if max, ok := configInt(f, "max_items"); ok {
		s["maxItems"] = max
	}
	return s
}

// assetPathPattern is [ValidAssetPath] as a regular expression: "/"-separated
// segments that are not empty, ".", or "..", with no backslash.
const assetPathPattern = `^(?:(?:[^./\\][^/\\]*|\.[^./\\][^/\\]*|\.\.[^/\\]+)/)*(?:[^./\\][^/\\]*|\.[^./\\][^/\\]*|\.\.[^/\\]+)$`

func (assetsType) CheckConfig(f Field) error { return checkConfigInt(f, "max_items", true) }
