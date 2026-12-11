package content

import (
	"fmt"
	"slices"
)

// --- form field type ---

// FormReferenceFieldType is the name of the form field type: a field of an entry or
// global set that holds the handle of one form, which the public site
// draws. It is not one of a form's own field types (see [FormReferenceFieldTypes]).
const FormReferenceFieldType = "form"

type formType struct{}

func (formType) Name() string { return FormReferenceFieldType }

// FieldForms returns the form handles a form field's config lists, in the
// order written, or nil when the field offers every form. Items that are not
// strings are left out; [CheckConfig] reports them.
func FieldForms(f Field) []string {
	list, _ := toStringList(f.Config["forms"])

	return list
}

func (formType) Describe(f Field) string {
	d := `the handle of one form (` + HandleRule + `), such as "contact"`
	if forms := FieldForms(f); len(forms) > 0 {
		d = "the handle of one form, one of " + quoteList(forms)
	}

	return d + `; leave it empty to show no form (the list_forms tool lists the forms)`
}

func (t formType) Normalize(f Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	if s == "" {
		// No value, as for the other text types: a required field refuses it.
		return s, nil
	}
	if !ValidHandle(s) {
		return nil, Invalid("handle", "must be %s; got %q", t.Describe(f), s)
	}
	if forms := FieldForms(f); len(forms) > 0 && !slices.Contains(forms, s) {
		return nil, Invalid("forms", "must be %s; got %q", t.Describe(f), s).With("forms", forms)
	}

	return s, nil
}

func (formType) Schema(f Field) map[string]any {
	s := map[string]any{"type": "string", "pattern": handlePattern.String()}
	if forms := FieldForms(f); len(forms) > 0 {
		enum := make([]any, len(forms))
		for i, h := range forms {
			enum[i] = h
		}
		s["enum"] = enum
	}

	return s
}

func (formType) CheckConfig(f Field) error {
	v, ok := f.Config["forms"]
	if !ok || v == nil {
		return nil
	}
	list, bad := toStringList(v)
	if bad != 0 {
		if bad < 0 {
			return fmt.Errorf(`config "forms" must be a list of form handles, such as [contact, survey]; got %s`, got(v))
		}
		return fmt.Errorf(`config "forms" item %d must be a string form handle (%s)`, bad, HandleRule)
	}
	seen := map[string]bool{}
	for i, h := range list {
		if !ValidHandle(h) {
			return fmt.Errorf(`config "forms" item %d (%q) is not a form handle: %s`, i, h, HandleRule)
		}
		if seen[h] {
			return fmt.Errorf(`config "forms" lists %q more than once`, h)
		}
		seen[h] = true
	}

	return nil
}
