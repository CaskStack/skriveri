package content_test

import (
	"reflect"
	"strings"
	"testing"
)

var abcOptions = []any{
	map[string]any{"value": "a", "label": "Alpha"},
	map[string]any{"value": "b", "label": "Beta"},
	"c",
}

func TestFormSelectAndRadioTypes(t *testing.T) {
	for _, name := range []string{"select", "radio"} {
		ft := formType(t, name)
		f := fieldOf(name, map[string]any{"options": abcOptions})
		if ft.Name() != name || !ft.Input() {
			t.Errorf("%s: Name/Input", name)
		}
		runNormalize(t, ft, f, []normCase{
			{in: "a", want: "a"},
			{in: "c", want: "c"},
			{in: "d", rule: "options"},
			{in: "A", rule: "options"},
			{in: " a", rule: "options"},
			{in: "", rule: "options"},
			{in: []string{"a"}, rule: "type"},
			{in: nil, rule: "type"},
			{in: 1.5, rule: "type"},
		})
		_, err := ft.Normalize(f, "zzz")
		fe := fieldError(t, err)
		if !strings.Contains(fe.Message, `"a", "b", "c"`) || !reflect.DeepEqual(fe.Params["options"], []string{"a", "b", "c"}) {
			t.Errorf("%s: message %q params %v", name, fe.Message, fe.Params)
		}
		if got := ft.Describe(f); got != `one of "a", "b", "c"` {
			t.Errorf("%s: Describe %s", name, got)
		}
		if ft.Display(f, "a") != "Alpha" || ft.Display(f, "c") != "c" || ft.Display(f, "gone") != "gone" || ft.Display(f, nil) != "" {
			t.Errorf("%s: Display", name)
		}
		if ft.Coerce(f, []string{"b", "c"}) != "b" || ft.Coerce(f, nil) != nil {
			t.Errorf("%s: Coerce", name)
		}
		if s := ft.Schema(f); s["type"] != "string" || !reflect.DeepEqual(s["enum"], []string{"a", "b", "c"}) {
			t.Errorf("%s: Schema %v", name, s)
		}
		if !checkFake(t, ft, f) {
			t.Errorf("%s: Fake returned nothing", name)
		}
		seen := map[any]bool{}
		for seed := uint64(0); seed < 100; seed++ {
			seen[ft.Fake(f, rng(seed))] = true
		}
		if len(seen) != 3 {
			t.Errorf("%s: Fake reaches %v", name, seen)
		}
	}
	// Numbers and booleans as option values are their text; a map is sorted.
	ft := formType(t, "select")
	nums := fieldOf("select", map[string]any{"options": []any{1, 2, 3}})
	runNormalize(t, ft, nums, []normCase{{in: "2", want: "2"}, {in: 2, want: "2"}, {in: 4, rule: "options"}})
	mapped := fieldOf("select", map[string]any{"options": map[string]any{"sales": "Sales", "support": "Support"}})
	if ft.Display(mapped, "support") != "Support" || ft.Describe(mapped) != `one of "sales", "support"` {
		t.Errorf("map options")
	}

	checkConfigCases(t, ft, map[string]configCase{
		"options":       {map[string]any{"options": abcOptions}, ""},
		"placeholder":   {map[string]any{"options": []any{"a"}, "placeholder": "Choose"}, ""},
		"missing":       {nil, `config "options" is required`},
		"empty":         {map[string]any{"options": []any{}}, "at least one value"},
		"duplicate":     {map[string]any{"options": []any{"a", "a"}}, `lists "a" more than once`},
		"empty value":   {map[string]any{"options": []any{""}}, "empty value"},
		"not a list":    {map[string]any{"options": "a,b"}, "must be a list of values"},
		"image":         {map[string]any{"options": []any{map[string]any{"value": "a", "image": "x/a.jpg"}}}, "only an image_choice field uses"},
		"unknown":       {map[string]any{"options": []any{"a"}, "multiple": true}, "not used by"},
		"bad item":      {map[string]any{"options": []any{[]any{"a"}}}, "item 0"},
		"unknown key":   {map[string]any{"options": []any{map[string]any{"value": "a", "colour": "red"}}}, `unknown key "colour"`},
		"autocomplete":  {map[string]any{"options": []any{"a"}, "autocomplete": "country"}, ""},
		"bad autocompl": {map[string]any{"options": []any{"a"}, "autocomplete": 5}, "must be text"},
	})
}

func TestFormCheckboxesType(t *testing.T) {
	ft := formType(t, "checkboxes")
	f := fieldOf("checkboxes", map[string]any{"options": abcOptions})
	runNormalize(t, ft, f, []normCase{
		{in: []string{"b", "a"}, want: []string{"a", "b"}}, // the options' order
		{in: []any{"c", "a", "c", "a"}, want: []string{"a", "c"}},
		{in: []string{"b"}, want: []string{"b"}},
		{in: []string{}, want: []string{}},
		{in: []string{"a", "z"}, rule: "options"},
		{in: []any{"a", 5}, rule: "options"},
		{in: []any{"a", nil}, rule: "type"},
		{in: []any{"a", []any{"b"}}, rule: "type"},
		{in: "a", rule: "type"},
		{in: nil, rule: "type"},
		{in: 1, rule: "type"},
	})
	counted := fieldOf("checkboxes", map[string]any{"options": abcOptions, "min_items": 2, "max_items": 2})
	runNormalize(t, ft, counted, []normCase{
		{in: []string{"a", "b"}, want: []string{"a", "b"}},
		{in: []string{"a"}, rule: "min_items"},
		{in: []string{"a", "b", "c"}, rule: "max_items"},
		{in: []string{"a", "a"}, rule: "min_items"}, // repeats count once
		{in: []string{}, rule: "min_items"},
	})
	_, err := ft.Normalize(counted, []string{"a"})
	if fe := fieldError(t, err); fe.Params["min"] != int64(2) {
		t.Errorf("params %v", fe.Params)
	}
	if got := ft.Describe(counted); got != `a list of any of "a", "b", "c", from 2 to 2 of them` {
		t.Errorf("Describe: %s", got)
	}
	if got := ft.Describe(fieldOf("checkboxes", map[string]any{"options": abcOptions, "max_items": 2})); got != `a list of any of "a", "b", "c", at most 2 of them` {
		t.Errorf("Describe: %s", got)
	}
	// Coerce takes every posted value, leaving the empty ones out.
	if got := ft.Coerce(f, []string{"b", "", "a"}); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Errorf("Coerce: %#v", got)
	}
	if ft.Coerce(f, nil) != nil || ft.Coerce(f, []string{""}) != nil {
		t.Errorf("Coerce of nothing")
	}
	if ft.Display(f, []string{"a", "c"}) != "Alpha, c" || ft.Display(f, []any{"b"}) != "Beta" || ft.Display(f, nil) != "" {
		t.Errorf("Display: %q", ft.Display(f, []string{"a", "c"}))
	}
	s := ft.Schema(counted)
	if s["type"] != "array" || s["uniqueItems"] != true || s["minItems"] != int64(2) || s["maxItems"] != int64(2) {
		t.Errorf("Schema: %v", s)
	}
	if items := s["items"].(map[string]any); !reflect.DeepEqual(items["enum"], []string{"a", "b", "c"}) {
		t.Errorf("Schema items: %v", items)
	}
	checkConfigCases(t, ft, map[string]configCase{
		"options":         {map[string]any{"options": abcOptions, "min_items": 1, "max_items": 3}, ""},
		"missing options": {map[string]any{"min_items": 1}, `config "options" is required`},
		"min over max":    {map[string]any{"options": abcOptions, "min_items": 3, "max_items": 2}, `"min_items" (3) must not be more than "max_items" (2)`},
		"min over count":  {map[string]any{"options": abcOptions, "min_items": 4}, "only 3 options"},
		"max over count":  {map[string]any{"options": abcOptions, "max_items": 4}, "only 3 options"},
		"zero min":        {map[string]any{"options": abcOptions, "min_items": 0}, `"min_items" must be a positive whole number`},
		"text max":        {map[string]any{"options": abcOptions, "max_items": "two"}, `"max_items" must be a positive whole number`},
		"unknown":         {map[string]any{"options": abcOptions, "multiple": true}, "not used by"},
	})
	for _, fld := range []map[string]any{
		{"options": abcOptions},
		{"options": abcOptions, "min_items": 2, "max_items": 2},
		{"options": abcOptions, "min_items": 3},
		{"options": abcOptions, "max_items": 1},
	} {
		if !checkFake(t, ft, fieldOf("checkboxes", fld)) {
			t.Errorf("Fake returned nothing for %v", fld)
		}
	}
	sizes := map[int]bool{}
	for seed := uint64(0); seed < 100; seed++ {
		sizes[len(ft.Fake(f, rng(seed)).([]string))] = true
	}
	if len(sizes) != 3 || sizes[0] {
		t.Errorf("Fake sizes: %v", sizes)
	}
}

var imageOptions = []any{
	map[string]any{"value": "red", "label": "Red", "image": "choices/red.jpg"},
	map[string]any{"value": "green", "label": "Green", "image": "choices/green.jpg"},
	map[string]any{"value": "blue", "image": "choices/blue.png"},
}

func TestFormImageChoiceType(t *testing.T) {
	ft := formType(t, "image_choice")
	one := fieldOf("image_choice", map[string]any{"options": imageOptions})
	many := fieldOf("image_choice", map[string]any{"options": imageOptions, "multiple": true})
	runNormalize(t, ft, one, []normCase{
		{in: "red", want: "red"},
		{in: "pink", rule: "options"},
		{in: []string{"red"}, rule: "type"},
		{in: nil, rule: "type"},
	})
	runNormalize(t, ft, many, []normCase{
		{in: []string{"blue", "red", "blue"}, want: []string{"red", "blue"}},
		{in: []any{"green"}, want: []string{"green"}},
		{in: []string{"red", "pink"}, rule: "options"},
		{in: "red", rule: "type"},
		{in: nil, rule: "type"},
	})
	if ft.Describe(one) != `one of "red", "green", "blue"` || ft.Describe(many) != `a list of any of "red", "green", "blue"` {
		t.Errorf("Describe: %s | %s", ft.Describe(one), ft.Describe(many))
	}
	if ft.Display(one, "red") != "Red" || ft.Display(many, []string{"red", "blue"}) != "Red, blue" {
		t.Errorf("Display")
	}
	if ft.Coerce(one, []string{"green", "red"}) != "green" || ft.Coerce(one, nil) != nil {
		t.Errorf("Coerce single")
	}
	if got := ft.Coerce(many, []string{"green", "red"}); !reflect.DeepEqual(got, []string{"green", "red"}) || ft.Coerce(many, nil) != nil {
		t.Errorf("Coerce multiple: %#v", got)
	}
	if s := ft.Schema(one); s["type"] != "string" || !reflect.DeepEqual(s["enum"], []string{"red", "green", "blue"}) {
		t.Errorf("Schema one: %v", s)
	}
	if s := ft.Schema(many); s["type"] != "array" || s["uniqueItems"] != true {
		t.Errorf("Schema many: %v", s)
	}
	img := func(path any) map[string]any {
		return map[string]any{"options": []any{map[string]any{"value": "a", "image": path}}}
	}
	checkConfigCases(t, ft, map[string]configCase{
		"one":           {map[string]any{"options": imageOptions}, ""},
		"multiple":      {map[string]any{"options": imageOptions, "multiple": true}, ""},
		"bad multiple":  {map[string]any{"options": imageOptions, "multiple": "yes"}, `"multiple" must be true or false`},
		"no image":      {map[string]any{"options": []any{"a", "b"}}, `item 0 ("a") needs an image`},
		"some no image": {map[string]any{"options": []any{map[string]any{"value": "a", "image": "x/a.jpg"}, "b"}}, `item 1 ("b") needs an image`},
		"absolute":      {img("/images/a.jpg"), "not a valid asset path"},
		"dotdot":        {img("../a.jpg"), "not a valid asset path"},
		"hidden":        {img("x/.secret.jpg"), "starts with a dot"},
		"backslash":     {img(`x\a.jpg`), "backslash"},
		"image not str": {img(5), "image must be an asset path"},
		"no options":    {nil, `config "options" is required`},
		"unknown":       {map[string]any{"options": imageOptions, "min_items": 1}, "not used by"},
	})
	for _, f := range []string{"one", "many"} {
		field := one
		if f == "many" {
			field = many
		}
		if !checkFake(t, ft, field) {
			t.Errorf("Fake returned nothing for %s", f)
		}
	}
}

func TestFormRankingType(t *testing.T) {
	ft := formType(t, "ranking")
	f := fieldOf("ranking", map[string]any{"options": abcOptions})
	runNormalize(t, ft, f, []normCase{
		{in: []string{"b", "c", "a"}, want: []string{"b", "c", "a"}},
		{in: []any{"a", "b", "c"}, want: []string{"a", "b", "c"}},
		{in: []string{"a", "b"}, rule: "ranking"},
		{in: []string{}, rule: "ranking"},
		{in: []string{"a", "b", "b"}, rule: "ranking"},
		{in: []string{"a", "b", "c", "a"}, rule: "ranking"},
		{in: []string{"a", "b", "z"}, rule: "ranking"},
		{in: []string{"a", "b", "c", "d"}, rule: "ranking"},
		{in: []any{"a", "b", nil}, rule: "ranking"},
		{in: "a", rule: "type"},
		{in: nil, rule: "type"},
	})
	_, err := ft.Normalize(f, []string{"a", "c"})
	fe := fieldError(t, err)
	if !strings.Contains(fe.Message, `"b" was not ranked`) || !reflect.DeepEqual(fe.Params["missing"], []string{"b"}) {
		t.Errorf("missing: %q %v", fe.Message, fe.Params)
	}
	if _, err := ft.Normalize(f, []string{"a"}); err == nil || !strings.Contains(err.Error(), `"b", "c" were not ranked`) {
		t.Errorf("two missing: %v", err)
	}
	if _, err := ft.Normalize(f, []string{"a", "b", "b"}); err == nil || !strings.Contains(err.Error(), `"b" is ranked more than once`) {
		t.Errorf("repeat: %v", err)
	}

	// Coerce: in order, or by position ("POSITION:VALUE").
	for _, tc := range []struct {
		name string
		raw  []string
		want any
	}{
		{"nothing", nil, nil},
		{"blank", []string{"", ""}, nil},
		{"in order", []string{"c", "a", "b"}, []string{"c", "a", "b"}},
		{"in order is not sorted", []string{"b", "a", "c"}, []string{"b", "a", "c"}},
		{"by position", []string{"2:a", "3:b", "1:c"}, []string{"c", "a", "b"}},
		{"by position, DOM order", []string{"1:a", "2:b", "3:c"}, []string{"a", "b", "c"}},
		{"positions need not be dense", []string{"10:a", "2:b", "5:c"}, []string{"b", "c", "a"}},
		{"a tie is left for Normalize", []string{"1:a", "1:b", "2:c"}, []string{"1:a", "1:b", "2:c"}},
		{"a blank select is left out", []string{"1:a", "", "3:c"}, []string{"a", "c"}},
		{"position zero", []string{"0:a", "1:b"}, []string{"0:a", "1:b"}},
		{"not a number", []string{"x:a", "1:b"}, []string{"x:a", "1:b"}},
		{"mixed shapes", []string{"a", "1:b"}, []string{"a", "1:b"}},
		{"unknown value passes through", []string{"z", "a"}, []string{"z", "a"}},
	} {
		if got := ft.Coerce(f, tc.raw); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Coerce %s: got %#v, want %#v", tc.name, got, tc.want)
		}
	}
	// Whatever Coerce makes of a complete positional post, Normalize accepts;
	// of a tie or a gap, it refuses.
	good := ft.Coerce(f, []string{"3:a", "1:b", "2:c"})
	if out, err := ft.Normalize(f, good); err != nil || !reflect.DeepEqual(out, []string{"b", "c", "a"}) {
		t.Errorf("positional post: %v, %v", out, err)
	}
	for _, raw := range [][]string{{"1:a", "1:b", "2:c"}, {"1:a", "", "3:c"}} {
		if _, err := ft.Normalize(f, ft.Coerce(f, raw)); err == nil || fieldError(t, err).Rule != "ranking" {
			t.Errorf("incomplete post %q: %v", raw, err)
		}
	}
	// An option value that looks like a position is read as itself first.
	odd := fieldOf("ranking", map[string]any{"options": []any{"1:x", "2:y"}})
	if got := ft.Coerce(odd, []string{"2:y", "1:x"}); !reflect.DeepEqual(got, []string{"2:y", "1:x"}) {
		t.Errorf("odd values: %#v", got)
	}

	if got := ft.Display(f, []string{"c", "a", "b"}); got != "1. c, 2. Alpha, 3. Beta" {
		t.Errorf("Display: %q", got)
	}
	if ft.Display(f, nil) != "" {
		t.Errorf("Display(nil)")
	}
	s := ft.Schema(f)
	if s["type"] != "array" || s["minItems"] != 3 || s["maxItems"] != 3 || s["uniqueItems"] != true {
		t.Errorf("Schema: %v", s)
	}
	if got := ft.Describe(f); got != `a list holding each of "a", "b", "c" exactly once, in order of preference` {
		t.Errorf("Describe: %s", got)
	}
	checkConfigCases(t, ft, map[string]configCase{
		"options":      {map[string]any{"options": abcOptions}, ""},
		"two":          {map[string]any{"options": []any{"a", "b"}}, ""},
		"one":          {map[string]any{"options": []any{"a"}}, "at least 2 values"},
		"missing":      {nil, `config "options" is required`},
		"min_items":    {map[string]any{"options": abcOptions, "min_items": 1}, "not used by"},
		"image option": {map[string]any{"options": []any{map[string]any{"value": "a", "image": "x.jpg"}, "b"}}, "only an image_choice"},
	})
	if !checkFake(t, ft, f) {
		t.Errorf("Fake returned nothing")
	}
	orders := map[string]bool{}
	for seed := uint64(0); seed < 100; seed++ {
		orders[strings.Join(ft.Fake(f, rng(seed)).([]string), "")] = true
	}
	if len(orders) != 6 {
		t.Errorf("Fake reaches %d of 6 orders", len(orders))
	}
}
