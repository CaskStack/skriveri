package content

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Conditions decide whether a form's field, a section, or a connection
// applies, from the values of fields above it. They are written under `if:`:
//
//	if: {match: all, rules: [{field: topic, is: equals, value: sales}]}

// The values of Conditions.Match.
const (
	conditionMatchAll = "all"
	conditionMatchAny = "any"
)

// The operators of ConditionRule.Is.
const (
	opEquals      = "equals"
	opNot         = "not"
	opContains    = "contains"
	opNotContains = "not_contains"
	opEmpty       = "empty"
	opNotEmpty    = "not_empty"
	opGreaterThan = "greater_than"
	opLessThan    = "less_than"
	opOneOf       = "one_of"
)

// ConditionOperators returns the operators a rule's Is may be, in the order
// they are listed to people: equals, not, contains, not_contains, empty,
// not_empty, greater_than, less_than, one_of.
func ConditionOperators() []string {
	return []string{opEquals, opNot, opContains, opNotContains, opEmpty, opNotEmpty, opGreaterThan, opLessThan, opOneOf}
}

// maxConditionRules bounds one condition's rules, so a hand-written or
// generated form cannot make the visitor's script or Met slow.
const maxConditionRules = 50

// Conditions is a list of rules that must hold for something to apply: a
// field is asked, a section is shown, a connection runs.
//
// A field whose condition is not met is not validated, not stored, and
// absent from emails.
type Conditions struct {
	// Match is "all" (every rule must hold; the default when empty) or
	// "any" (one rule is enough).
	Match string `yaml:"match,omitempty" json:"match,omitempty"`
	// Rules lists the rules. A condition needs at least one; [Form.Check]
	// refuses an empty list, and [Conditions.Met] treats one as met.
	Rules []ConditionRule `yaml:"rules" json:"rules"`
}

// ConditionRule compares one field's value with a value written in the
// form file.
//
// The operators, over a field's value (the field's data) and the rule's
// Value. A value is a string, a number, a boolean, or a list; a missing
// value (no key, or nil) counts as the empty string for every operator but
// "empty" and "not_empty". Numbers of any Go type are compared as numbers
// (float64: whole numbers beyond 2^53 lose precision). A string that reads
// as a number (such as "5" or " 2.50 ", as a form post gives them) equals
// that number, so `value: 5` matches a select option posted as "5".
// Strings are compared exactly, byte for byte: case matters. A boolean
// equals a boolean, or the text "true" or "false"; it never equals a
// number. Across any other kinds the values are not equal.
//
//   - equals: the values are equal. A list equals a list when each holds
//     every item of the other (order and repeats do not matter); a list
//     equals a single value when it has exactly that one item.
//   - not: the opposite of equals.
//   - contains: with a string value, the rule's value is a substring of it
//     (a number or boolean is read as its text; "" is in every string);
//     with a list value, the rule's value equals one of its items. A rule
//     value that is a list must have every one of its items contained.
//   - not_contains: the opposite of contains.
//   - empty: the value is missing, nil, "" or an empty list. false and 0
//     are values, not empty. The rule's Value is not used.
//   - not_empty: the opposite of empty. Not used with a Value either.
//   - greater_than, less_than: both sides are numbers (or strings that read
//     as numbers) and the field's is larger or smaller; or both are other
//     strings, which compare byte by byte, so ISO dates ("2027-01-31") and
//     times ("09:30") order as they should. A missing or empty value, a
//     boolean, or a list is never greater or less: the rule is not met.
//   - one_of: the rule's Value is a list (a single value counts as a list
//     of one) and the field's value equals one of its items; for a list
//     value, any item equals any item of the rule.
//
// An unknown operator is never met; [Form.Check] refuses it.
type ConditionRule struct {
	// Field is the handle of the field whose value is compared. It must be
	// an input field defined earlier in the form.
	Field string `yaml:"field" json:"field"`
	// Is is the operator: see [ConditionOperators].
	Is string `yaml:"is" json:"is"`
	// Value is what the field's value is compared with. Unused by "empty"
	// and "not_empty".
	Value any `yaml:"value,omitempty" json:"value,omitempty"`
}

// Clone returns a deep copy of c.
func (c *Conditions) Clone() *Conditions {
	if c == nil {
		return nil
	}
	out := &Conditions{Match: c.Match}
	if c.Rules != nil {
		out.Rules = make([]ConditionRule, len(c.Rules))
		for i, r := range c.Rules {
			r.Value = cloneValue(r.Value)
			out.Rules[i] = r
		}
	}

	return out
}

// Met reports whether the conditions hold for data, the values of the
// form's fields by handle (a field that is missing from data has no value;
// see [ConditionRule]). Nil conditions, and conditions without rules, are
// met. With Match "any" one met rule is enough; otherwise every rule must
// be met.
func (c *Conditions) Met(data map[string]any) bool {
	if c == nil || len(c.Rules) == 0 {
		return true
	}
	if c.Match == conditionMatchAny {
		for _, r := range c.Rules {
			if r.met(data) {
				return true
			}
		}

		return false
	}
	for _, r := range c.Rules {
		if !r.met(data) {
			return false
		}
	}

	return true
}

func (r ConditionRule) met(data map[string]any) bool {
	v := data[r.Field]
	switch r.Is {
	case opEmpty:
		return IsEmpty(v)
	case opNotEmpty:
		return !IsEmpty(v)
	case opEquals:
		return valuesEqual(v, r.Value)
	case opNot:
		return !valuesEqual(v, r.Value)
	case opContains:
		return valueContains(v, r.Value)
	case opNotContains:
		return !valueContains(v, r.Value)
	case opGreaterThan:
		c, ok := compareValues(v, r.Value)
		return ok && c > 0
	case opLessThan:
		c, ok := compareValues(v, r.Value)
		return ok && c < 0
	case opOneOf:
		return valueOneOf(v, r.Value)
	}

	return false
}

// listItems returns v's items when v is a slice or array (not a string),
// and whether it is one.
func listItems(v any) ([]any, bool) {
	switch x := v.(type) {
	case nil, string:
		return nil, false
	case []any:
		return x, true
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}

		return out, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}

	return out, true
}

// scalarOf reduces a non-list value to a string, a bool, or a float64:
// nil becomes "", numbers become float64, and anything else its text.
func scalarOf(v any) any {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return x
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}

		return x.String()
	case fmt.Stringer:
		return x.String()
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint())
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return rv.Bool()
	}

	return fmt.Sprint(v)
}

// numberText parses a string as a finite number.
func numberText(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.Trim(s, "0123456789+-.eE") != "" {
		// Only plain decimal text: not "1_000", "0x1p4", "inf", or "nan".
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}

	return f, true
}

// numeric returns a scalar's numeric value: a number, or a string that
// reads as one.
func numeric(s any) (float64, bool) {
	switch x := s.(type) {
	case float64:
		return x, true
	case string:
		return numberText(x)
	}

	return 0, false
}

// scalarText is a scalar as text, for "contains".
func scalarText(s any) string {
	switch x := s.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}

	return fmt.Sprint(s)
}

// scalarsEqual compares two scalars as [ConditionRule] describes.
func scalarsEqual(a, b any) bool {
	switch x := a.(type) {
	case string:
		switch y := b.(type) {
		case string:
			return x == y
		case bool:
			return x == strconv.FormatBool(y)
		case float64:
			n, ok := numberText(x)

			return ok && n == y
		}
	case bool:
		switch y := b.(type) {
		case bool:
			return x == y
		case string:
			return y == strconv.FormatBool(x)
		}
	case float64:
		switch y := b.(type) {
		case float64:
			return x == y
		case string:
			n, ok := numberText(y)

			return ok && n == x
		}
	}

	return false
}

func valuesEqual(a, b any) bool {
	al, aList := listItems(a)
	bl, bList := listItems(b)
	switch {
	case aList && bList:
		return everyItemIn(al, bl) && everyItemIn(bl, al)
	case aList:
		return len(al) == 1 && scalarsEqual(scalarOf(al[0]), scalarOf(b))
	case bList:
		return len(bl) == 1 && scalarsEqual(scalarOf(a), scalarOf(bl[0]))
	}

	return scalarsEqual(scalarOf(a), scalarOf(b))
}

// everyItemIn reports whether every item of xs equals some item of ys.
func everyItemIn(xs, ys []any) bool {
	for _, x := range xs {
		if !anyItemEquals(ys, x) {
			return false
		}
	}

	return true
}

func anyItemEquals(items []any, v any) bool {
	sv := scalarOf(v)
	for _, it := range items {
		if scalarsEqual(scalarOf(it), sv) {
			return true
		}
	}

	return false
}

func valueContains(v, needle any) bool {
	needles := []any{needle}
	if nl, ok := listItems(needle); ok {
		needles = nl
	}
	items, isList := listItems(v)
	for _, n := range needles {
		if _, nested := listItems(n); nested {
			return false
		}
		if isList {
			if !anyItemEquals(items, n) {
				return false
			}

			continue
		}
		if !strings.Contains(scalarText(scalarOf(v)), scalarText(scalarOf(n))) {
			return false
		}
	}

	return true
}

func valueOneOf(v, choices any) bool {
	options, ok := listItems(choices)
	if !ok {
		options = []any{choices}
	}
	if items, isList := listItems(v); isList {
		for _, it := range items {
			if anyItemEquals(options, it) {
				return true
			}
		}

		return false
	}

	return anyItemEquals(options, v)
}

// compareValues orders a field's value against a rule's value, and reports
// whether they can be ordered.
func compareValues(v, rule any) (int, bool) {
	if _, ok := listItems(v); ok {
		return 0, false
	}
	if _, ok := listItems(rule); ok {
		return 0, false
	}
	a, b := scalarOf(v), scalarOf(rule)
	if s, ok := a.(string); ok && s == "" {
		return 0, false
	}
	if _, ok := a.(bool); ok {
		return 0, false
	}
	if _, ok := b.(bool); ok {
		return 0, false
	}
	x, xok := numeric(a)
	y, yok := numeric(b)
	if xok && yok {
		switch {
		case x < y:
			return -1, true
		case x > y:
			return 1, true
		}

		return 0, true
	}
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return strings.Compare(as, bs), true
	}

	return 0, false
}

// conditionScope says which fields a condition may name.
type conditionScope struct {
	// earlier lists, in order, the input fields a condition may name.
	earlier []string
	// later holds handles of fields that exist but come later (or are the
	// field the condition is on).
	later map[string]bool
	// layout holds handles of fields that take no value.
	layout map[string]bool
}

// conditionProblems returns what is wrong with conditions c, worded for
// whoever wrote the form file; where says what they are on, such as
// `field "company"`.
func conditionProblems(c *Conditions, where string, sc conditionScope) []string {
	if c == nil {
		return nil
	}
	var out []string
	add := func(format string, args ...any) {
		out = append(out, fmt.Sprintf("%s: if: %s", where, fmt.Sprintf(format, args...)))
	}
	switch c.Match {
	case "", conditionMatchAll, conditionMatchAny:
	default:
		add(`match is %q: use "all" (every rule must hold, the default) or "any" (one rule is enough)`, c.Match)
	}
	if len(c.Rules) == 0 {
		add(`rules is empty: list at least one rule, such as {field: topic, is: equals, value: sales}`)
	}
	if len(c.Rules) > maxConditionRules {
		add("has %d rules: use at most %d", len(c.Rules), maxConditionRules)
	}
	for i, r := range c.Rules {
		rule := func(format string, args ...any) {
			add("rule %d: %s", i+1, fmt.Sprintf(format, args...))
		}
		switch {
		case r.Field == "":
			rule("field is required: name an input field above this one, such as %s", exampleField(sc.earlier))
		case sc.layout[r.Field]:
			rule("field %q takes no value (it is a heading, text, or other layout field): name an input field", r.Field)
		case sc.later[r.Field]:
			rule("field %q comes later in the form, or is the field itself: a condition can only use fields above it%s", r.Field, availableFields(sc.earlier))
		case !inList(sc.earlier, r.Field):
			rule("field %q is not an input field of the form: name a field above it%s", r.Field, availableFields(sc.earlier))
		}
		problem := conditionValueProblem(r)
		if problem != "" {
			rule("%s", problem)
		}
	}

	return out
}

// conditionValueProblem checks a rule's operator and value.
func conditionValueProblem(r ConditionRule) string {
	_, isList := listItems(r.Value)
	switch r.Is {
	case "":
		return fmt.Sprintf("is is required: use one of %s", strings.Join(ConditionOperators(), ", "))
	case opEmpty, opNotEmpty:
		return ""
	case opEquals, opNot:
		if r.Value == nil {
			return fmt.Sprintf(`operator %q needs a value: write value: followed by what to compare with, such as "sales"`, r.Is)
		}
	case opContains, opNotContains:
		if r.Value == nil || (isList && len(mustItems(r.Value)) == 0) {
			return fmt.Sprintf(`operator %q needs a value: write value: followed by the text or option to look for, such as "sales"`, r.Is)
		}
	case opGreaterThan, opLessThan:
		switch x := r.Value.(type) {
		case nil:
			return fmt.Sprintf(`operator %q needs a value: write a number such as 10, or text such as a date like "2027-01-31"`, r.Is)
		case bool:
			return fmt.Sprintf("operator %q compares numbers or text, not true or false", r.Is)
		case string:
			if x == "" {
				return fmt.Sprintf(`operator %q needs a value that is not empty: a number such as 10, or text such as a date like "2027-01-31"`, r.Is)
			}
		default:
			if isList {
				return fmt.Sprintf("operator %q compares one number or one piece of text, not a list", r.Is)
			}
		}
	case opOneOf:
		if !isList || len(mustItems(r.Value)) == 0 {
			return `operator "one_of" needs a list of values: write value: [sales, support]`
		}
	default:
		return fmt.Sprintf("operator %q is unknown: use one of %s", r.Is, strings.Join(ConditionOperators(), ", "))
	}

	return ""
}

func mustItems(v any) []any {
	items, _ := listItems(v)

	return items
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}

	return false
}

func exampleField(earlier []string) string {
	if len(earlier) > 0 {
		return strconv.Quote(earlier[0])
	}

	return `"topic"`
}

func availableFields(earlier []string) string {
	if len(earlier) == 0 {
		return " (there is no input field above it)"
	}

	return "; use one of " + strings.Join(earlier, ", ")
}

// ConnectionConditions reads the `if:` of a connection, as it is stored in
// [Form.Connections] (a map of the YAML's keys), and returns nil when it has
// none. It returns an error saying what is wrong when the condition is
// malformed (unknown keys, a rule that is not a map). It does not check the
// rules; [Form.Check] does.
func ConnectionConditions(connection map[string]any) (*Conditions, error) {
	raw, ok := connection["if"]
	if !ok || raw == nil {
		return nil, nil
	}

	return conditionsFromAny(raw)
}

func conditionsFromAny(raw any) (*Conditions, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("if: must be an object like {match: all, rules: [{field: topic, is: equals, value: sales}]}; got %s", got(raw))
	}
	c := &Conditions{}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch k {
		case "match":
			s, ok := m[k].(string)
			if !ok {
				return nil, fmt.Errorf(`if: match must be "all" or "any"; got %s`, got(m[k]))
			}
			c.Match = s
		case "rules":
			items, ok := listItems(m[k])
			if !ok {
				return nil, fmt.Errorf("if: rules must be a list of {field, is, value} objects; got %s", got(m[k]))
			}
			for i, item := range items {
				rm, ok := item.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("if: rule %d must be an object like {field: topic, is: equals, value: sales}; got %s", i+1, got(item))
				}
				var r ConditionRule
				for rk, rv := range rm {
					switch rk {
					case "field", "is":
						s, ok := rv.(string)
						if !ok {
							return nil, fmt.Errorf("if: rule %d: %s must be text; got %s", i+1, rk, got(rv))
						}
						if rk == "field" {
							r.Field = s
						} else {
							r.Is = s
						}
					case "value":
						r.Value = rv
					default:
						return nil, fmt.Errorf("if: rule %d has an unknown key %q: use field, is, and value", i+1, rk)
					}
				}
				c.Rules = append(c.Rules, r)
			}
		default:
			return nil, fmt.Errorf("if: unknown key %q: use match and rules", k)
		}
	}

	return c, nil
}
