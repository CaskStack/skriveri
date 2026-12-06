package content

import (
	"regexp"

	"github.com/oklog/ulid/v2"
)

// NewID returns a new entry ID: a ULID in its canonical 26-character,
// upper-case form. IDs created by one process sort in creation order.
func NewID() string {
	return ulid.Make().String()
}

// ValidID reports whether id is a ULID in canonical (upper-case) form.
func ValidID(id string) bool {
	parsed, err := ulid.ParseStrict(id)
	return err == nil && parsed.String() == id
}

// handlePattern and slugPattern are compiled once and never modified.
var (
	handlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	slugPattern   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
)

// HandleRule describes a valid handle, for use in error messages.
const HandleRule = `use 1-64 lowercase letters, digits, "_" and "-", starting with a letter or digit, such as "blog_posts"`

// SlugRule describes a valid slug, for use in error messages.
const SlugRule = `use lowercase letters and digits separated by single hyphens, such as "my-first-post"`

// ValidHandle reports whether s is a valid handle for a collection,
// blueprint, or field: 1-64 lowercase letters, digits, "_" and "-",
// starting with a letter or digit.
func ValidHandle(s string) bool {
	return handlePattern.MatchString(s)
}

// ValidSlug reports whether s is a valid entry slug: lowercase letters and
// digits separated by single hyphens, at most 200 characters.
func ValidSlug(s string) bool {
	return len(s) <= 200 && slugPattern.MatchString(s)
}
