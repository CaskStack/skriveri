package content

import (
	"fmt"
	"math/rand/v2"
	"net/url"
	"strings"
	"unicode/utf8"
)

// formNameMax is the longest name a name field takes, in characters.
const formNameMax = 200

// formNameType is a person's name: one line of text of at most 200
// characters, with the "name" autocomplete hint in the HTML.
type formNameType struct{}

func (formNameType) Name() string { return "name" }

func (formNameType) Input() bool { return true }

func (formNameType) Describe(f Field) string {
	return fmt.Sprintf("a person's name, a single line of at most %d characters", formNameMax)
}

func (t formNameType) Normalize(f Field, v any) (any, error) {
	s, err := cleanFormText(v, false, t.Describe(f))
	if err != nil {
		return nil, err
	}
	if n := utf8.RuneCountInString(s); n > formNameMax {
		return nil, Invalid("max_length", "must be at most %d characters; got %d", formNameMax, n).With("max", int64(formNameMax))
	}

	return s, nil
}

func (formNameType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "maxLength": int64(formNameMax), "pattern": `^[^\r\n]*$`}
}

func (formNameType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formNameType) Coerce(f Field, raw []string) any { return firstPosted(raw) }

func (formNameType) Display(f Field, v any) string { return displayFormValue(v) }

func (formNameType) Fake(f Field, r *rand.Rand) any { return fakeName(r) }

// firstPosted returns the first posted value as the value of a text-like
// field, or nil when none was posted.
func firstPosted(raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok {
		return nil
	}

	return s
}

// --- url ---

// formURLMax is the longest address a url field takes, in characters.
const formURLMax = 2048

// formURLType is a web address: an http or https URL with a host, without
// a user name or password, of at most 2048 characters.
type formURLType struct{}

func (formURLType) Name() string { return "url" }

func (formURLType) Input() bool { return true }

func (formURLType) Describe(f Field) string {
	return fmt.Sprintf(`a web address of at most %d characters that starts with http:// or https://, such as "https://example.com/page"`, formURLMax)
}

func (t formURLType) Normalize(f Field, v any) (any, error) {
	s, err := cleanFormText(v, false, t.Describe(f))
	if err != nil {
		return nil, err
	}
	if s == "" {
		return s, nil
	}
	if n := utf8.RuneCountInString(s); n > formURLMax {
		return nil, Invalid("max_length", "must be at most %d characters; got %d", formURLMax, n).With("max", int64(formURLMax))
	}
	bad := Invalid("url", "must be %s; got %s", t.Describe(f), got(s))
	if strings.ContainsAny(s, " \t") {
		return nil, bad
	}
	u, perr := url.Parse(s)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return nil, bad
	}

	return s, nil
}

func (formURLType) Schema(f Field) map[string]any {
	return map[string]any{"type": "string", "format": "uri", "maxLength": int64(formURLMax), "pattern": `^https?://`}
}

func (formURLType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formURLType) Coerce(f Field, raw []string) any { return firstPosted(raw) }

func (formURLType) Display(f Field, v any) string { return displayFormValue(v) }

func (formURLType) Fake(f Field, r *rand.Rand) any {
	return "https://www." + fakeDomains[r.IntN(len(fakeDomains))] + "/" + fakeWords[r.IntN(len(fakeWords))]
}

// --- phone ---

// Phone numbers are 5 to 30 characters.
const (
	formPhoneMin = 5
	formPhoneMax = 30
)

// formPhoneType is a telephone number: digits, spaces, and the characters
// + - ( ) . only, 5 to 30 characters, with at least three digits. It is
// not checked against any country's numbering plan.
type formPhoneType struct{}

func (formPhoneType) Name() string { return "phone" }

func (formPhoneType) Input() bool { return true }

func (formPhoneType) Describe(f Field) string {
	return fmt.Sprintf(`a phone number of %d to %d characters made of digits, spaces, and + - ( ) . only, such as "+47 22 33 44 55"`, formPhoneMin, formPhoneMax)
}

func (t formPhoneType) Normalize(f Field, v any) (any, error) {
	s, err := cleanFormText(v, false, t.Describe(f))
	if err != nil {
		return nil, err
	}
	if s == "" {
		return s, nil
	}
	digits := 0
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == ' ' || c == '+' || c == '-' || c == '(' || c == ')' || c == '.':
		default:
			return nil, Invalid("phone", "must be %s; got %s", t.Describe(f), got(s))
		}
	}
	if n := len(s); n < formPhoneMin || n > formPhoneMax || digits < 3 {
		return nil, Invalid("phone", "must be %s; got %s", t.Describe(f), got(s))
	}

	return s, nil
}

func (formPhoneType) Schema(f Field) map[string]any {
	return map[string]any{
		"type":      "string",
		"minLength": int64(formPhoneMin),
		"maxLength": int64(formPhoneMax),
		"pattern":   `^[0-9 +().-]+$`,
	}
}

func (formPhoneType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formPhoneType) Coerce(f Field, raw []string) any { return firstPosted(raw) }

func (formPhoneType) Display(f Field, v any) string { return displayFormValue(v) }

func (formPhoneType) Fake(f Field, r *rand.Rand) any {
	return fmt.Sprintf("+47 %02d %02d %02d %02d", r.IntN(100), r.IntN(100), r.IntN(100), r.IntN(100))
}
