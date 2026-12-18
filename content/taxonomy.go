package content

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Taxonomy is a named set of terms that entries are labelled with, such as
// "tags" or "categories". Its definition is configuration, a YAML file;
// its terms are content.
//
// An entry holds terms in a field of type "terms" whose config names the
// taxonomy, as a list of the terms' slugs. A term exists as soon as an
// entry uses it; data about a term (its title, and the fields of the
// taxonomy's blueprint) is optional and stored as a [Term].
type Taxonomy struct {
	// Handle identifies the taxonomy. It is the file name, not a YAML key.
	Handle string `yaml:"-"`
	// Title is the taxonomy's human-readable name.
	Title string `yaml:"title,omitempty"`
	// Route is an optional URL pattern for term pages, such as
	// "/tags/{slug}".
	Route string `yaml:"route,omitempty"`
	// Blueprint is the handle of a blueprint whose fields terms may have
	// besides their title, or "" for none.
	Blueprint string `yaml:"blueprint,omitempty"`
}

// Clone returns a copy of t.
func (t *Taxonomy) Clone() *Taxonomy {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// TaxonomyTitle returns the taxonomy's title, or its handle made readable
// when it has none.
func (t *Taxonomy) TaxonomyTitle() string {
	if t.Title != "" {
		return t.Title
	}
	return TermTitle(strings.ReplaceAll(t.Handle, "_", "-"))
}

// Check validates the taxonomy's definition: its handle, blueprint handle,
// and route. It returns a *ConfigError.
func (t *Taxonomy) Check() error {
	cerr := &ConfigError{Kind: "taxonomy", Handle: t.Handle}
	if !ValidHandle(t.Handle) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("handle %q is invalid: %s", t.Handle, HandleRule))
	}
	if t.Blueprint != "" && !ValidHandle(t.Blueprint) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("blueprint %q is not a valid handle: %s", t.Blueprint, HandleRule))
	}
	if t.Route != "" && !strings.HasPrefix(t.Route, "/") {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("route %q must start with \"/\", such as \"/tags/{slug}\"", t.Route))
	}
	if len(cerr.Problems) > 0 {
		return cerr
	}
	return nil
}

// ParseTaxonomy parses a taxonomy definition. The handle comes from the
// caller (the file name), not the YAML. Unknown keys are an error. It
// returns a *ConfigError.
func ParseTaxonomy(handle string, data []byte) (*Taxonomy, error) {
	t := &Taxonomy{}
	if err := DecodeStrict(data, t); err != nil {
		return nil, &ConfigError{Kind: "taxonomy", Handle: handle, Err: err}
	}
	t.Handle = handle
	if err := t.Check(); err != nil {
		return nil, err
	}
	return t, nil
}

// EncodeYAML returns the taxonomy's YAML definition, with its keys in a
// fixed order (title, route, blueprint), so parsing and re-encoding a file
// reproduces it. A taxonomy with no keys set is "{}".
func (t *Taxonomy) EncodeYAML() ([]byte, error) {
	if err := t.Check(); err != nil {
		return nil, err
	}
	return EncodeYAML(t)
}

// LoadTaxonomy reads a taxonomy definition from a YAML file, taking the
// handle from the file name. It returns a *ConfigError naming the file.
func LoadTaxonomy(path string) (*Taxonomy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{Kind: "taxonomy", Handle: handleFromPath(path), File: path, Err: err}
	}
	t, err := ParseTaxonomy(handleFromPath(path), data)
	return t, withFile(err, path)
}

// SaveTaxonomy writes a taxonomy definition to a YAML file atomically.
func SaveTaxonomy(path string, t *Taxonomy) error {
	data, err := t.EncodeYAML()
	if err != nil {
		return withFile(err, path)
	}
	if err := WriteFileAtomic(path, data); err != nil {
		return &ConfigError{Kind: "taxonomy", Handle: t.Handle, File: path, Err: err}
	}
	return nil
}

// Term is the stored data of one term of a taxonomy: its title and the
// values of the taxonomy blueprint's fields. Terms are identified by their
// slug, which is what an entry's terms field holds. A term that entries
// use but that has no stored data still exists; its title is its slug made
// readable (see [TermTitle]).
type Term struct {
	// Taxonomy is the handle of the term's taxonomy.
	Taxonomy string
	// Slug identifies the term in its taxonomy, in entries, and in URLs.
	Slug string
	// Title is the term's name for people. When it is empty, the term is
	// shown as [TermTitle] of its slug.
	Title string
	// Data holds the values of the taxonomy blueprint's fields, keyed by
	// field handle.
	Data map[string]any
	// CreatedAt is when the term's data was first saved, and UpdatedAt
	// when it last changed. Both are zero for a term without stored data.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Clone returns a deep copy of t.
func (t *Term) Clone() *Term {
	if t == nil {
		return nil
	}
	c := *t
	c.Data = CloneData(t.Data)
	return &c
}

// DisplayTitle returns the term's title, or its slug made readable when it
// has none.
func (t *Term) DisplayTitle() string {
	if s := strings.TrimSpace(t.Title); s != "" {
		return s
	}
	return TermTitle(t.Slug)
}

// The keys a term's data may not use: its own attributes.
const (
	TermAttrSlug     = "slug"
	TermAttrTitle    = "title"
	TermAttrTaxonomy = "taxonomy"
)

// IsTermReserved reports whether name is a term attribute that cannot be a
// field of a term's blueprint: slug, title, taxonomy, created_at, or
// updated_at.
func IsTermReserved(name string) bool {
	switch name {
	case TermAttrSlug, TermAttrTitle, TermAttrTaxonomy, AttrCreatedAt, AttrUpdatedAt:
		return true
	}
	return false
}

// maxTermTitle is the most characters a term's title may have.
const maxTermTitle = 200

// Check validates the term's own attributes (not its field values; see
// [Blueprint.Validate]): the taxonomy handle, the slug, the title (one line
// of at most 200 characters, without U+0000), and the data keys. It returns a
// *ValidationError.
func (t *Term) Check() error {
	verr := &ValidationError{Taxonomy: t.Taxonomy, Term: t.Slug}
	if !ValidHandle(t.Taxonomy) {
		verr.add(TermAttrTaxonomy, "handle", fmt.Sprintf("taxonomy handle %q is invalid: %s", t.Taxonomy, HandleRule))
	}
	if !ValidSlug(t.Slug) {
		verr.add(TermAttrSlug, "slug", fmt.Sprintf("slug %q is invalid: %s", t.Slug, SlugRule))
	}
	if fe := nulCharacter(TermAttrTitle, t.Title); fe != nil {
		verr.Errors = append(verr.Errors, *fe)
	} else if strings.ContainsAny(t.Title, "\r\n") {
		verr.add(TermAttrTitle, "single_line", "must be a single line of text without line breaks")
	} else if n := utf8.RuneCountInString(t.Title); n > maxTermTitle {
		verr.Errors = append(verr.Errors, *Invalid("max_length", "must be at most %d characters; got %d", maxTermTitle, n).With("max", maxTermTitle))
		verr.Errors[len(verr.Errors)-1].Field = TermAttrTitle
	}
	for _, k := range sortedKeys(t.Data) {
		switch {
		case IsTermReserved(k):
			verr.add(k, "reserved", fmt.Sprintf("%q is a term attribute and cannot be a data field; set it on the term itself", k))
		case !ValidHandle(k):
			verr.add(k, "handle", fmt.Sprintf("data key %q is not a valid field handle: %s", k, HandleRule))
		}
	}
	if len(verr.Errors) > 0 {
		return verr
	}
	return nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TermTitle makes a slug readable, as the title of a term without one:
// hyphens become spaces and each word starts with a capital letter, so
// "laravel-go" is "Laravel Go".
func TermTitle(slug string) string {
	words := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' || unicode.IsSpace(r) })
	for i, w := range words {
		r, size := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[size:]
	}
	return strings.Join(words, " ")
}

// SlugRuleText describes how [Slugify] turns text into a slug.
const SlugRuleText = `lower-case the text, write common accented Latin letters without their accents (é becomes e, æ ae, ø o, å a, ß ss), turn every run of other characters into one hyphen, trim hyphens from both ends, and cut it to 200 characters at a hyphen: "Hello, World!" becomes "hello-world"`

// slugFolds writes letters with diacritics, and ligatures, as plain ASCII.
var slugFolds = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a", 'ą': "a",
	'æ': "ae", 'ç': "c", 'ć': "c", 'č': "c", 'ď': "d", 'đ': "d", 'ð': "d",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ę': "e", 'ě': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ī': "i", 'ł': "l", 'ñ': "n", 'ń': "n", 'ň': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'ō': "o", 'ő': "o", 'œ': "oe",
	'ř': "r", 'ś': "s", 'š': "s", 'ß': "ss", 'ť': "t", 'þ': "th",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ū': "u", 'ů': "u", 'ű': "u",
	'ý': "y", 'ÿ': "y", 'ź': "z", 'ż': "z", 'ž': "z",
}

// Slugify turns text into a slug by [SlugRuleText]: "Laravel Go" becomes
// "laravel-go". A valid slug is returned as it is. It returns "" when the
// text has no letters or digits it can use.
func Slugify(text string) string {
	var b strings.Builder
	hyphen := false
	write := func(s string) {
		if hyphen && b.Len() > 0 {
			b.WriteByte('-')
		}
		hyphen = false
		b.WriteString(s)
	}
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			write(string(r))
		case slugFolds[r] != "":
			write(slugFolds[r])
		case unicode.Is(unicode.Mn, r):
			// A combining accent belongs to the letter before it.
		default:
			hyphen = true
		}
	}
	slug := b.String()
	const maxSlug = 200
	if len(slug) <= maxSlug {
		return slug
	}
	cut := slug[:maxSlug]
	if slug[maxSlug] != '-' {
		// The cut splits a word: drop the part of it that remains.
		if i := strings.LastIndexByte(cut, '-'); i > 0 {
			cut = cut[:i]
		}
	}
	return strings.Trim(cut, "-")
}

// CountItems is the reference for counting the values of a list field:
// for each distinct string among the items of field's list value, how many
// of entries hold it. An entry counts once per string, however often its
// list repeats it; values that are not lists, and items that are not
// strings, are not counted. The CountItems method of every storage
// driver's entry repository must agree with it.
func CountItems(entries []*Entry, field string) map[string]int {
	out := map[string]int{}
	for _, e := range entries {
		v, ok := e.Value(field)
		if !ok {
			continue
		}
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			continue
		}
		seen := map[string]bool{}
		for i := range rv.Len() {
			s, ok := rv.Index(i).Interface().(string)
			if ok && !seen[s] {
				seen[s] = true
				out[s]++
			}
		}
	}
	return out
}

// --- terms field type ---

// TermsFieldType is the name of the terms field type.
const TermsFieldType = "terms"

type termsType struct{}

func (termsType) Name() string { return TermsFieldType }

// TermsTaxonomy returns the taxonomy a terms field's config names, or "".
func TermsTaxonomy(f Field) string {
	s, _ := f.Config["taxonomy"].(string)
	return s
}

func (termsType) Describe(f Field) string {
	d := `a list of distinct term slugs (lowercase letters and digits separated by single hyphens, such as "laravel-go")`
	if tax := TermsTaxonomy(f); tax != "" {
		d += fmt.Sprintf(" from taxonomy %q", tax)
	}
	if max, ok := configInt(f, "max_items"); ok {
		d += fmt.Sprintf(", at most %d", max)
	}
	return d + `; other text becomes a slug ("Laravel Go" is stored as "laravel-go"), and a slug no entry used before creates the term, so reuse the existing terms where they fit (the list_terms tool lists them)`
}

func (t termsType) Normalize(f Field, v any) (any, error) {
	var items []string
	if s, ok := v.(string); ok {
		items = []string{s}
	} else {
		list, bad := toStringList(v)
		if bad != 0 {
			if bad < 0 {
				return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
			}
			return nil, Invalid("type", "item %d must be a string; must be %s", bad, t.Describe(f)).With("item", bad)
		}
		items = list
	}
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for i, item := range items {
		slug := Slugify(item)
		if slug == "" {
			return nil, Invalid("term", "item %d (%q) has no letters or digits to make a term slug of; use a slug such as \"laravel-go\"", i, item).With("item", i)
		}
		if !seen[slug] {
			seen[slug] = true
			out = append(out, slug)
		}
	}
	if max, ok := configInt(f, "max_items"); ok && int64(len(out)) > max {
		return nil, Invalid("max_items", "must have at most %d items; got %d", max, len(out)).With("max", max)
	}
	return out, nil
}

func (termsType) Schema(f Field) map[string]any {
	s := map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string", "pattern": `^[a-z0-9]+(?:-[a-z0-9]+)*$`, "maxLength": 200},
		"uniqueItems": true,
	}
	if max, ok := configInt(f, "max_items"); ok {
		s["maxItems"] = max
	}
	return s
}

func (termsType) CheckConfig(f Field) error {
	v, ok := f.Config["taxonomy"]
	if !ok || v == nil {
		return fmt.Errorf(`config "taxonomy" is required: name the taxonomy whose terms the field holds, such as taxonomy: tags`)
	}
	if s, isString := v.(string); !isString || !ValidHandle(s) {
		return fmt.Errorf(`config "taxonomy" must be a taxonomy handle: %s; got %s`, HandleRule, got(v))
	}
	return checkConfigInt(f, "max_items", true)
}
