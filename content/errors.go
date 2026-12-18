package content

import (
	"fmt"
	"strings"
)

// FieldError describes one failed rule for one field or attribute.
type FieldError struct {
	// Field is the attribute name or the path of the value that failed:
	// a top-level field's handle, such as "title", or a nested value's
	// path, such as "address.city" or "blocks.2.caption" (see
	// [JoinPath]). Its first segment is always a top-level handle.
	Field string
	// Rule names the rule that failed, such as "required", "type",
	// "options", "max_length", or "unknown"; for compound values also
	// "min_rows", "max_rows", "max_sets", "max_items" (the hard cap of
	// [MaxListItems]), "set_type" (a set's "type" names no set; its
	// Params "sets" lists the handles that do), and "set_copy" (a set of
	// a type the blueprint no longer has is a copy beyond what the stored
	// entry holds; see [HeldSets]). Any value, of any field type, fails
	// "nul_character" when a string in it holds U+0000, which PostgreSQL
	// cannot store.
	Rule string
	// Message says what is wrong and what a valid value looks like. It is
	// written for agents and scripts: precise, and naming stored values
	// rather than labels.
	Message string
	// Params holds the rule's particulars, such as "max" for max_length
	// and max_items, "min" and "max" for an integer's range, or "item"
	// for the position of a failing list item, so that an interface can
	// word the problem its own way without parsing Message. It is nil
	// when the rule has none.
	Params map[string]any
}

// Invalid returns a *FieldError with the given rule and message. Field types
// return it from [FieldType.Normalize]; [Blueprint.Validate] fills in the
// field's path.
func Invalid(rule, format string, args ...any) *FieldError {
	return &FieldError{Rule: rule, Message: fmt.Sprintf(format, args...)}
}

// With sets one of the error's Params and returns the error, so a field
// type can write Invalid("max", "must be at most %d", max).With("max", max).
func (e *FieldError) With(key string, value any) *FieldError {
	if e.Params == nil {
		e.Params = map[string]any{}
	}
	e.Params[key] = value
	return e
}

// Error implements error.
func (e *FieldError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("%s (rule %s)", e.Message, e.Rule)
	}
	return fmt.Sprintf("%s: %s (rule %s)", e.Field, e.Message, e.Rule)
}

// ValidationError lists every field that failed validation. It names the
// collection, entry, and blueprint when they are known.
type ValidationError struct {
	// Collection is the collection handle, when known.
	Collection string
	// Entry is the entry's ID or slug, when known.
	Entry string
	// Blueprint is the blueprint handle, when known.
	Blueprint string
	// Taxonomy and Term name the taxonomy and the term's slug when the
	// error is about a term rather than an entry.
	Taxonomy string
	Term     string
	// Global is the handle of the global set whose values failed, when
	// the values are a global set's rather than an entry's data.
	Global string
	// Form is the handle of the form whose submission failed, when the
	// data is a form submission's rather than an entry's.
	Form string
	// Errors holds one item per failed rule, in field order.
	Errors []FieldError
}

func (e *ValidationError) add(field, rule, message string) {
	e.Errors = append(e.Errors, FieldError{Field: field, Rule: rule, Message: message})
}

// For returns the first error for the given field, or nil.
func (e *ValidationError) For(field string) *FieldError {
	for i := range e.Errors {
		if e.Errors[i].Field == field {
			return &e.Errors[i]
		}
	}
	return nil
}

// Error implements error. It lists every failure on one line.
func (e *ValidationError) Error() string {
	var b strings.Builder
	b.WriteString("skriveri: ")
	var subject []string
	if e.Term != "" {
		subject = append(subject, fmt.Sprintf("term %q", e.Term))
	}
	if e.Taxonomy != "" {
		subject = append(subject, fmt.Sprintf("in taxonomy %q", e.Taxonomy))
	}
	if e.Global != "" {
		subject = append(subject, fmt.Sprintf("global set %q", e.Global))
	}
	if e.Form != "" {
		subject = append(subject, fmt.Sprintf("form %q", e.Form))
	}
	if e.Entry != "" {
		subject = append(subject, fmt.Sprintf("entry %q", e.Entry))
	}
	if e.Collection != "" {
		subject = append(subject, fmt.Sprintf("in collection %q", e.Collection))
	}
	if e.Blueprint != "" {
		subject = append(subject, fmt.Sprintf("(blueprint %q)", e.Blueprint))
	}
	if len(subject) == 0 {
		b.WriteString("validation failed")
	} else {
		b.WriteString(strings.Join(subject, " "))
		b.WriteString(" is invalid")
	}
	fmt.Fprintf(&b, ": %d problem", len(e.Errors))
	if len(e.Errors) != 1 {
		b.WriteString("s")
	}
	for i, fe := range e.Errors {
		if i == 0 {
			b.WriteString(": ")
		} else {
			b.WriteString("; ")
		}
		b.WriteString(fe.Error())
	}
	return b.String()
}

// ConfigError reports a problem with a collection or blueprint definition:
// a malformed YAML file, an invalid handle, or invalid fields.
type ConfigError struct {
	// Kind is "collection", "blueprint", "fieldset", "global set", or "form".
	Kind string
	// Handle is the collection or blueprint handle.
	Handle string
	// File is the file the definition was read from or written to, if any.
	File string
	// Problems lists each problem found.
	Problems []string
	// Err is the underlying error, such as a YAML syntax error, if any.
	Err error
}

// Error implements error.
func (e *ConfigError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "skriveri: %s %q", e.Kind, e.Handle)
	if e.File != "" {
		fmt.Fprintf(&b, " (%s)", e.File)
	}
	b.WriteString(" is invalid: ")
	parts := append([]string{}, e.Problems...)
	if e.Err != nil {
		parts = append(parts, e.Err.Error())
	}
	b.WriteString(strings.Join(parts, "; "))
	return b.String()
}

// Unwrap returns the underlying error.
func (e *ConfigError) Unwrap() error { return e.Err }

// QueryError reports an invalid [EntryQuery].
type QueryError struct {
	// Collection is the query's collection handle.
	Collection string
	// Message says what is wrong and how to fix it.
	Message string
}

// Error implements error.
func (e *QueryError) Error() string {
	return fmt.Sprintf("skriveri: invalid query on collection %q: %s", e.Collection, e.Message)
}
