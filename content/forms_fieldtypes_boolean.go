package content

import (
	"math/rand/v2"
	"strings"
)

// formYesNoType is a question answered yes or no. The stored value is a
// boolean. "No" is an answer: a required yes/no field accepts false, and
// refuses only an unanswered question.
//
// An HTML form posts "yes", "true", or "1" for yes and "no", "false", or
// "0" for no (in any case); a field posted without one of them has no value.
type formYesNoType struct{}

func (formYesNoType) Name() string { return "yes_no" }

func (formYesNoType) Input() bool { return true }

func (formYesNoType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formYesNoType) Describe(f Field) string { return "true for yes or false for no" }

func (t formYesNoType) Normalize(f Field, v any) (any, error) {
	b, ok := v.(bool)
	if !ok {
		return nil, Invalid("type", "must be %s (a boolean, not a string); got %s", t.Describe(f), got(v))
	}

	return b, nil
}

func (formYesNoType) Schema(f Field) map[string]any { return map[string]any{"type": "boolean"} }

// Coerce reads yes, true, and 1 as true, and no, false, and 0 as false.
// Another posted value is returned as text, for Normalize to refuse; nothing
// posted (or an empty value) is no value.
func (formYesNoType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "1":
		return true
	case "no", "false", "0":
		return false
	}

	return s
}

func (formYesNoType) Display(f Field, v any) string { return displayFormValue(v) }

func (formYesNoType) Fake(f Field, r *rand.Rand) any { return r.IntN(2) == 0 }

// formToggleType is a switch: a checkbox that is on or off. The stored
// value is a boolean, and a toggle that was not posted is off. A required
// toggle must be on (such as "I accept the terms"): it refuses false, with
// the rule "required".
type formToggleType struct{}

func (formToggleType) Name() string { return "toggle" }

func (formToggleType) Input() bool { return true }

func (formToggleType) CheckConfig(f Field) error { return checkFormConfig(f, true) }

func (formToggleType) Describe(f Field) string {
	if f.Required {
		return "true: the toggle must be on"
	}

	return "true or false"
}

func (t formToggleType) Normalize(f Field, v any) (any, error) {
	b, ok := v.(bool)
	if !ok {
		return nil, Invalid("type", "must be %s (a boolean, not a string); got %s", t.Describe(f), got(v))
	}
	if f.Required && !b {
		return nil, Invalid("required", "is required: turn it on")
	}

	return b, nil
}

func (formToggleType) Schema(f Field) map[string]any {
	if f.Required {
		return map[string]any{"type": "boolean", "const": true}
	}

	return map[string]any{"type": "boolean"}
}

// Coerce reads "on", "1", "true", and "yes" (in any case) as true, and
// anything else, including nothing posted, as false.
func (formToggleType) Coerce(f Field, raw []string) any {
	for _, s := range raw {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "on", "1", "true", "yes":
			return true
		}
	}

	return false
}

func (formToggleType) Display(f Field, v any) string { return displayFormValue(v) }

func (formToggleType) Fake(f Field, r *rand.Rand) any {
	if f.Required {
		return true
	}

	return r.IntN(2) == 0
}
