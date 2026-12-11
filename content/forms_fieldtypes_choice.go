package content

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// formChoiceOptions reads and checks the options of a choice field. When
// images is set every option needs an image, an asset path; otherwise an
// option may not have one.
func formChoiceOptions(f Field, images bool, atLeast int) ([]formOption, error) {
	opts, err := formOptions(f)
	if err != nil {
		return nil, err
	}
	for i, o := range opts {
		switch {
		case images && o.image == "":
			return nil, fmt.Errorf(`config "options" item %d (%q) needs an image: an asset path such as "images/red.jpg"`, i, o.value)
		case images:
			if err := CheckAssetPath(o.image, "image", false); err != nil {
				return nil, fmt.Errorf(`config "options" item %d (%q): %v`, i, o.value, err)
			}
		case o.image != "":
			return nil, fmt.Errorf(`config "options" item %d (%q) has an image, which only an image_choice field uses; remove it`, i, o.value)
		}
	}
	if len(opts) < atLeast {
		return nil, fmt.Errorf(`config "options" must list at least %d values; got %d`, atLeast, len(opts))
	}

	return opts, nil
}

// optionsOrNil returns the field's options, or nil when they are invalid
// (CheckConfig reports that; the other methods then do what they can).
func optionsOrNil(f Field) []formOption {
	opts, _ := formOptions(f)

	return opts
}

// describeOptions lists the option values for a message.
func describeOptions(opts []formOption) string {
	return quoteList(formOptionValues(opts))
}

// optionValue reads a posted or supplied value as an option value: text, or
// a whole number or boolean as its text.
func optionValue(v any) (string, bool) {
	if v == nil {
		return "", false
	}

	return optionText(v)
}

// choiceOne checks that v is one of the options' values.
func choiceOne(opts []formOption, v any, what string) (string, error) {
	s, ok := optionValue(v)
	if !ok {
		return "", Invalid("type", "must be %s; got %s", what, got(v))
	}
	for _, o := range opts {
		if o.value == s {
			return s, nil
		}
	}

	return "", Invalid("options", "must be %s; got %s", what, got(v)).With("options", formOptionValues(opts))
}

// choiceMany reads v as a list of option values and returns them
// de-duplicated, in the options' order.
func choiceMany(opts []formOption, v any, what string) ([]string, error) {
	items, ok := listItems(v)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", what, got(v))
	}
	chosen := make(map[string]bool, len(items))
	for i, it := range items {
		s, ok := optionValue(it)
		if !ok {
			return nil, Invalid("type", "item %d must be one of the option values; got %s", i, got(it)).With("item", i)
		}
		known := false
		for _, o := range opts {
			if o.value == s {
				known = true

				break
			}
		}
		if !known {
			return nil, Invalid("options", "item %d must be one of %s; got %s", i, describeOptions(opts), got(it)).With("item", i).With("options", formOptionValues(opts))
		}
		chosen[s] = true
	}
	out := make([]string, 0, len(chosen))
	for _, o := range opts {
		if chosen[o.value] {
			out = append(out, o.value)
		}
	}

	return out, nil
}

// formPostedList returns the non-empty values posted under a field's name.
func formPostedList(raw []string) []string {
	var out []string
	for _, s := range raw {
		if s != "" {
			out = append(out, s)
		}
	}

	return out
}

// displayOptions words chosen values as their labels, joined with ", ".
func displayOptions(opts []formOption, v any) string {
	if items, ok := listItems(v); ok {
		parts := make([]string, 0, len(items))
		for _, it := range items {
			if s, ok := optionValue(it); ok {
				parts = append(parts, formOptionLabel(opts, s))
			}
		}

		return strings.Join(parts, ", ")
	}
	if s, ok := optionValue(v); ok {
		return formOptionLabel(opts, s)
	}

	return displayFormValue(v)
}

// fakeOne returns one of the options' values.
func fakeOne(opts []formOption, r *rand.Rand) any {
	if len(opts) == 0 {
		return nil
	}

	return opts[r.IntN(len(opts))].value
}

// checkItemsConfig checks min_items and max_items against the options.
func checkItemsConfig(f Field, n int) error {
	for _, k := range []string{"min_items", "max_items"} {
		if err := checkConfigInt(f, k, true); err != nil {
			return err
		}
	}
	lo, hasLo := configInt(f, "min_items")
	hi, hasHi := configInt(f, "max_items")
	if hasLo && lo > int64(n) {
		return fmt.Errorf(`config "min_items" is %d but there are only %d options; use at most %d`, lo, n, n)
	}
	if hasHi && hi > int64(n) {
		return fmt.Errorf(`config "max_items" is %d but there are only %d options; use at most %d`, hi, n, n)
	}
	if hasLo && hasHi && lo > hi {
		return fmt.Errorf(`config "min_items" (%d) must not be more than "max_items" (%d)`, lo, hi)
	}

	return nil
}

// checkItemCount applies a field's min_items and max_items to n chosen values.
func checkItemCount(f Field, n int) *FieldError {
	if lo, ok := configInt(f, "min_items"); ok && int64(n) < lo {
		return Invalid("min_items", "must have at least %d choices; got %d", lo, n).With("min", lo)
	}
	if hi, ok := configInt(f, "max_items"); ok && int64(n) > hi {
		return Invalid("max_items", "must have at most %d choices; got %d", hi, n).With("max", hi)
	}

	return nil
}

// fakeMany returns a random subset of the options' values, in the options'
// order, of a size within min_items and max_items (and at least one).
func fakeMany(f Field, opts []formOption, r *rand.Rand) any {
	n := len(opts)
	if n == 0 {
		return nil
	}
	lo, hi := 1, n
	if v, ok := configInt(f, "min_items"); ok && int(v) > lo {
		lo = int(v)
	}
	if v, ok := configInt(f, "max_items"); ok && int(v) < hi {
		hi = int(v)
	}
	if lo > hi {
		lo = hi
	}
	k := lo + r.IntN(hi-lo+1)
	pick := make(map[int]bool, k)
	for _, i := range r.Perm(n)[:k] {
		pick[i] = true
	}
	out := make([]string, 0, k)
	for i, o := range opts {
		if pick[i] {
			out = append(out, o.value)
		}
	}

	return out
}

// --- select and radio ---

// formSelectType is one choice from a list: a dropdown (select) or a group
// of radio buttons (radio). The stored value is the option's value.
type formSelectType struct{ name string }

func (t formSelectType) Name() string { return t.name }

func (formSelectType) Input() bool { return true }

func (t formSelectType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "options"); err != nil {
		return err
	}
	_, err := formChoiceOptions(f, false, 1)

	return err
}

func (t formSelectType) Describe(f Field) string {
	opts := optionsOrNil(f)
	if len(opts) == 0 {
		return "one of the field's option values"
	}

	return "one of " + describeOptions(opts)
}

func (t formSelectType) Normalize(f Field, v any) (any, error) {
	opts, err := formChoiceOptions(f, false, 1)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}

	return choiceOne(opts, v, t.Describe(f))
}

func (t formSelectType) Schema(f Field) map[string]any {
	s := map[string]any{"type": "string"}
	if opts := optionsOrNil(f); len(opts) > 0 {
		s["enum"] = formOptionValues(opts)
	}

	return s
}

func (formSelectType) Coerce(f Field, raw []string) any {
	s, ok := firstFormValue(raw)
	if !ok {
		return nil
	}

	return s
}

func (formSelectType) Display(f Field, v any) string { return displayOptions(optionsOrNil(f), v) }

func (formSelectType) Fake(f Field, r *rand.Rand) any { return fakeOne(optionsOrNil(f), r) }

// --- checkboxes ---

// formCheckboxesType is any number of choices from a list. The stored value
// is a list of option values, without repeats, in the options' order.
type formCheckboxesType struct{}

func (formCheckboxesType) Name() string { return "checkboxes" }

func (formCheckboxesType) Input() bool { return true }

func (formCheckboxesType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "options", "min_items", "max_items"); err != nil {
		return err
	}
	opts, err := formChoiceOptions(f, false, 1)
	if err != nil {
		return err
	}

	return checkItemsConfig(f, len(opts))
}

func (formCheckboxesType) Describe(f Field) string {
	opts := optionsOrNil(f)
	if len(opts) == 0 {
		return "a list of the field's option values"
	}
	d := "a list of any of " + describeOptions(opts)
	lo, hasLo := configInt(f, "min_items")
	hi, hasHi := configInt(f, "max_items")
	switch {
	case hasLo && hasHi:
		d += fmt.Sprintf(", from %d to %d of them", lo, hi)
	case hasLo:
		d += fmt.Sprintf(", at least %d of them", lo)
	case hasHi:
		d += fmt.Sprintf(", at most %d of them", hi)
	}

	return d
}

func (t formCheckboxesType) Normalize(f Field, v any) (any, error) {
	opts, err := formChoiceOptions(f, false, 1)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	out, err := choiceMany(opts, v, t.Describe(f))
	if err != nil {
		return nil, err
	}
	if fe := checkItemCount(f, len(out)); fe != nil {
		return nil, fe
	}

	return out, nil
}

func (formCheckboxesType) Schema(f Field) map[string]any {
	items := map[string]any{"type": "string"}
	opts := optionsOrNil(f)
	if len(opts) > 0 {
		items["enum"] = formOptionValues(opts)
	}
	s := map[string]any{"type": "array", "items": items, "uniqueItems": true}
	if lo, ok := configInt(f, "min_items"); ok {
		s["minItems"] = lo
	}
	if hi, ok := configInt(f, "max_items"); ok {
		s["maxItems"] = hi
	}

	return s
}

func (formCheckboxesType) Coerce(f Field, raw []string) any {
	list := formPostedList(raw)
	if len(list) == 0 {
		return nil
	}

	return list
}

func (formCheckboxesType) Display(f Field, v any) string { return displayOptions(optionsOrNil(f), v) }

func (formCheckboxesType) Fake(f Field, r *rand.Rand) any { return fakeMany(f, optionsOrNil(f), r) }

// --- image_choice ---

// formImageChoiceType is a choice among pictures: one option's value, or a
// list of them (without repeats, in the options' order) with the "multiple"
// config. Each option has an image, an asset path.
type formImageChoiceType struct{}

func (formImageChoiceType) Name() string { return "image_choice" }

func (formImageChoiceType) Input() bool { return true }

func (formImageChoiceType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "options", "multiple"); err != nil {
		return err
	}
	if err := checkConfigBool(f, "multiple"); err != nil {
		return err
	}
	_, err := formChoiceOptions(f, true, 1)

	return err
}

func (formImageChoiceType) Describe(f Field) string {
	opts := optionsOrNil(f)
	if len(opts) == 0 {
		return "the value of one of the field's options"
	}
	if configBool(f, "multiple") {
		return "a list of any of " + describeOptions(opts)
	}

	return "one of " + describeOptions(opts)
}

func (t formImageChoiceType) Normalize(f Field, v any) (any, error) {
	opts, err := formChoiceOptions(f, true, 1)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	if configBool(f, "multiple") {
		return choiceMany(opts, v, t.Describe(f))
	}

	return choiceOne(opts, v, t.Describe(f))
}

func (formImageChoiceType) Schema(f Field) map[string]any {
	enum := []string{}
	if opts := optionsOrNil(f); len(opts) > 0 {
		enum = formOptionValues(opts)
	}
	one := map[string]any{"type": "string"}
	if len(enum) > 0 {
		one["enum"] = enum
	}
	if configBool(f, "multiple") {
		return map[string]any{"type": "array", "items": one, "uniqueItems": true}
	}

	return one
}

func (formImageChoiceType) Coerce(f Field, raw []string) any {
	if configBool(f, "multiple") {
		list := formPostedList(raw)
		if len(list) == 0 {
			return nil
		}

		return list
	}
	s, ok := firstFormValue(raw)
	if !ok {
		return nil
	}

	return s
}

func (formImageChoiceType) Display(f Field, v any) string { return displayOptions(optionsOrNil(f), v) }

func (formImageChoiceType) Fake(f Field, r *rand.Rand) any {
	opts := optionsOrNil(f)
	if configBool(f, "multiple") {
		return fakeMany(f, opts, r)
	}

	return fakeOne(opts, r)
}

// --- ranking ---

// formRankingType puts every option in the visitor's order. The stored value
// is the list of all the options' values, most preferred first; a value
// that leaves one out, repeats one, or adds one is refused (rule "ranking").
//
// An HTML form posts a ranking under the field's one name in either of two
// shapes, which Coerce reads:
//
//   - In order: the option values, repeated under the name, in the visitor's
//     order. This is what the script's move buttons produce, with one hidden
//     input per option, in the order shown.
//   - By position, for a form without JavaScript: one <select> per option,
//     all named like the field, each offering the positions 1 to n as
//     <option value="POSITION:VALUE"> (for instance value="2:sales" in the
//     "sales" select), the one chosen being the option's position. Coerce
//     sorts the posted items by position. Two options given one position, or
//     a select left blank, leave the ranking incomplete, and Normalize
//     refuses it.
//
// A posted list in which every item is exactly an option value is read as
// the first shape, so an option value that looks like "2:sales" still works.
type formRankingType struct{}

func (formRankingType) Name() string { return "ranking" }

func (formRankingType) Input() bool { return true }

func (formRankingType) CheckConfig(f Field) error {
	if err := checkFormConfig(f, true, "options"); err != nil {
		return err
	}
	_, err := formChoiceOptions(f, false, 2)

	return err
}

func (formRankingType) Describe(f Field) string {
	opts := optionsOrNil(f)
	if len(opts) == 0 {
		return "a list holding each of the field's option values once, in order of preference"
	}

	return "a list holding each of " + describeOptions(opts) + " exactly once, in order of preference"
}

func (t formRankingType) Normalize(f Field, v any) (any, error) {
	opts, err := formChoiceOptions(f, false, 2)
	if err != nil {
		return nil, Invalid("config", "%v", err)
	}
	items, ok := listItems(v)
	if !ok {
		return nil, Invalid("type", "must be %s; got %s", t.Describe(f), got(v))
	}
	known := map[string]bool{}
	for _, o := range opts {
		known[o.value] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for i, it := range items {
		s, ok := optionValue(it)
		switch {
		case !ok || !known[s]:
			return nil, Invalid("ranking", "item %d must be one of %s; got %s", i, describeOptions(opts), got(it)).With("item", i)
		case seen[s]:
			return nil, Invalid("ranking", "%q is ranked more than once; rank each option once", s).With("item", i)
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) != len(opts) {
		var missing []string
		for _, o := range opts {
			if !seen[o.value] {
				missing = append(missing, o.value)
			}
		}

		return nil, Invalid("ranking", "must rank all %d options; %s %s not ranked", len(opts), quoteList(missing), pluralWas(len(missing))).With("missing", missing)
	}

	return out, nil
}

// pluralWas returns "was" or "were" for n items.
func pluralWas(n int) string {
	if n == 1 {
		return "was"
	}

	return "were"
}

func (formRankingType) Schema(f Field) map[string]any {
	items := map[string]any{"type": "string"}
	s := map[string]any{"type": "array", "items": items, "uniqueItems": true}
	if opts := optionsOrNil(f); len(opts) > 0 {
		items["enum"] = formOptionValues(opts)
		s["minItems"] = len(opts)
		s["maxItems"] = len(opts)
	}

	return s
}

func (formRankingType) Coerce(f Field, raw []string) any {
	list := formPostedList(raw)
	if len(list) == 0 {
		return nil
	}
	opts := optionsOrNil(f)
	plain := true
	for _, s := range list {
		found := false
		for _, o := range opts {
			if o.value == s {
				found = true

				break
			}
		}
		if !found {
			plain = false

			break
		}
	}
	if plain {
		return list
	}
	type ranked struct {
		pos   int
		value string
	}
	items := make([]ranked, 0, len(list))
	positions := map[int]bool{}
	for _, s := range list {
		pos, value, ok := strings.Cut(s, ":")
		n, valid := parseRank(pos)
		if !ok || !valid || positions[n] {
			// Not the positional shape, or two options share a
			// position: leave the items as posted, for Normalize
			// to refuse.
			return list
		}
		positions[n] = true
		items = append(items, ranked{n, value})
	}
	slices.SortFunc(items, func(a, b ranked) int { return a.pos - b.pos })
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.value
	}

	return out
}

// parseRank reads a ranking position: one to four digits, at least 1.
func parseRank(s string) (int, bool) {
	if s == "" || len(s) > 4 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}

	return n, n >= 1
}

func (formRankingType) Display(f Field, v any) string {
	opts := optionsOrNil(f)
	items, ok := listItems(v)
	if !ok {
		return displayFormValue(v)
	}
	parts := make([]string, 0, len(items))
	for i, it := range items {
		if s, ok := optionValue(it); ok {
			parts = append(parts, fmt.Sprintf("%d. %s", i+1, formOptionLabel(opts, s)))
		}
	}

	return strings.Join(parts, ", ")
}

func (formRankingType) Fake(f Field, r *rand.Rand) any {
	opts := optionsOrNil(f)
	if len(opts) == 0 {
		return nil
	}
	out := make([]string, len(opts))
	for i, j := range r.Perm(len(opts)) {
		out[i] = opts[j].value
	}

	return out
}
