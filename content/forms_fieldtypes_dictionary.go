package content

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// DictionaryEntry is one entry of a dictionary: the code a dictionary field
// stores and the English label it is shown under.
type DictionaryEntry struct {
	// Code is the stored value: an ISO 3166-1 alpha-2 country code such as
	// "NO", an ISO 4217 currency code such as "NOK", or an IANA time zone
	// name such as "Europe/Oslo".
	Code string
	// Label is the entry in words: "Norway", "Norwegian Krone", "Europe/Oslo".
	Label string
}

// dictionary is a named list a dictionary field chooses from.
type dictionary struct {
	// name is the value of the field's "dictionary" config.
	name string
	// what says what a code is, for messages.
	what string
	// example is a valid code, for messages.
	example string
	// entries are sorted by label. They are never modified.
	entries []DictionaryEntry
	// upper reports whether codes are upper case, so that a lower case
	// code is read as its upper case form.
	upper bool
}

// dictionaries are the built-in dictionaries, in the order they are listed.
var dictionaries = []dictionary{
	{name: "countries", what: "an ISO 3166-1 alpha-2 country code", example: "NO", entries: countryEntries, upper: true},
	{name: "currencies", what: "an ISO 4217 currency code", example: "NOK", entries: currencyEntries, upper: true},
	{name: "timezones", what: "an IANA time zone name", example: "Europe/Oslo", entries: timezoneEntries},
}

func findDictionary(name string) (dictionary, bool) {
	for _, d := range dictionaries {
		if d.name == name {
			return d, true
		}
	}

	return dictionary{}, false
}

// DictionaryNames returns the names of the dictionaries a dictionary field
// may use ("countries", "currencies", "timezones"), in that order.
func DictionaryNames() []string {
	names := make([]string, len(dictionaries))
	for i, d := range dictionaries {
		names[i] = d.name
	}

	return names
}

// DictionaryEntries returns the entries of the named dictionary, sorted by
// label (English collation, so "Åland Islands" follows "Afghanistan"), and
// whether there is such a dictionary. The countries are the ISO 3166-1
// alpha-2 codes with English names, the currencies the ISO 4217 codes with
// English names (without funds, precious metals, and test codes), and the
// time zones the IANA names a person can choose, with UTC. The caller may
// modify the returned slice.
func DictionaryEntries(name string) ([]DictionaryEntry, bool) {
	d, ok := findDictionary(name)
	if !ok {
		return nil, false
	}

	return slices.Clone(d.entries), true
}

// DictionaryLabel returns the label of a code in the named dictionary, and
// whether the dictionary has the code. The code is matched as a dictionary
// field matches it: a country or currency code in any case.
func DictionaryLabel(name, code string) (string, bool) {
	d, ok := findDictionary(name)
	if !ok {
		return "", false
	}
	e, ok := d.find(code)

	return e.Label, ok
}

// find returns the entry with the given code. A dictionary of upper case
// codes reads a code in any case.
func (d dictionary) find(code string) (DictionaryEntry, bool) {
	if d.upper {
		code = strings.ToUpper(code)
	}
	for _, e := range d.entries {
		if e.Code == code {
			return e, true
		}
	}

	return DictionaryEntry{}, false
}

// --- the dictionary field type ---

// formDictionaryType is a choice from a built-in dictionary (countries,
// currencies, or time zones), named in the field's "dictionary" config. The
// stored value is the entry's code.
type formDictionaryType struct{}

func (formDictionaryType) Name() string { return "dictionary" }

func (formDictionaryType) Input() bool { return true }

// formDictionaryOf returns the field's dictionary, or an error saying what to write.
func formDictionaryOf(f Field) (dictionary, error) {
	v, ok := f.Config["dictionary"]
	if !ok || v == nil {
		return dictionary{}, fmt.Errorf(`config "dictionary" is required: use one of %s`, quoteList(DictionaryNames()))
	}
	s, _ := v.(string)
	d, ok := findDictionary(s)
	if !ok {
		return dictionary{}, fmt.Errorf(`config "dictionary" must be one of %s; got %s`, quoteList(DictionaryNames()), got(v))
	}

	return d, nil
}

func (formDictionaryType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "dictionary"); err != nil {
		return err
	}
	_, err := formDictionaryOf(f)

	return err
}

func (formDictionaryType) Describe(f Field) string {
	d, err := formDictionaryOf(f)
	if err != nil {
		return "a code from the field's dictionary"
	}

	return fmt.Sprintf("%s, such as %q", d.what, d.example)
}

func (t formDictionaryType) Normalize(f Field, v any) (any, error) {
	d, err := formDictionaryOf(f)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	e, ok := d.find(strings.TrimSpace(s))
	if !ok {
		return nil, Invalid("options", "must be %s from the %s dictionary; got %s", d.what, d.name, got(v)).With("dictionary", d.name)
	}

	return e.Code, nil
}

func (formDictionaryType) Schema(f Field) map[string]any {
	d, err := formDictionaryOf(f)
	if err != nil {
		return map[string]any{"type": "string"}
	}
	codes := make([]string, len(d.entries))
	for i, e := range d.entries {
		codes[i] = e.Code
	}

	return map[string]any{"type": "string", "enum": codes}
}

func (formDictionaryType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok {
		return nil
	}

	return s
}

func (formDictionaryType) Display(f Field, v any) string {
	s, ok := v.(string)
	if !ok {
		return displayFormValue(v)
	}
	if d, err := formDictionaryOf(f); err == nil {
		if e, ok := d.find(s); ok {
			return e.Label
		}
	}

	return s
}

func (formDictionaryType) Fake(f Field, r *rand.Rand) any {
	d, err := formDictionaryOf(f)
	if err != nil {
		return nil
	}

	return d.entries[r.IntN(len(d.entries))].Code
}
