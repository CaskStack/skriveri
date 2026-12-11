package content

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

// Tests of the helpers form field types share. They are unexported, so these
// tests live in the package.

func TestFormOptions(t *testing.T) {
	f := func(v any) Field { return Field{Handle: "x", Type: "select", Config: map[string]any{"options": v}} }
	ok := map[string]struct {
		in   any
		want []formOption
	}{
		"strings":  {[]any{"a", "b"}, []formOption{{"a", "a", ""}, {"b", "b", ""}}},
		"[]string": {[]string{"b", "a"}, []formOption{{"b", "b", ""}, {"a", "a", ""}}},
		"objects": {[]any{
			map[string]any{"value": "a", "label": "Alpha"},
			map[string]any{"value": "b"},
			map[string]any{"value": "c", "label": "", "image": "img/c.png"},
		}, []formOption{{"a", "Alpha", ""}, {"b", "b", ""}, {"c", "c", "img/c.png"}}},
		"mixed":      {[]any{"a", map[string]any{"value": "b", "label": "B"}}, []formOption{{"a", "a", ""}, {"b", "B", ""}}},
		"numbers":    {[]any{1, 2.0, int64(3), true}, []formOption{{"1", "1", ""}, {"2", "2", ""}, {"3", "3", ""}, {"true", "true", ""}}},
		"map":        {map[string]any{"support": "Support", "sales": "Sales"}, []formOption{{"sales", "Sales", ""}, {"support", "Support", ""}}},
		"string map": {map[string]string{"b": "B", "a": "A"}, []formOption{{"a", "A", ""}, {"b", "B", ""}}},
	}
	for name, tc := range ok {
		got, err := formOptions(f(tc.in))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, %v; want %v", name, got, err, tc.want)
		}
	}
	bad := map[string]struct {
		field Field
		want  string
	}{
		"missing":     {Field{Config: map[string]any{}}, `config "options" is required`},
		"nil config":  {Field{}, `config "options" is required`},
		"nil":         {f(nil), `config "options" is required`},
		"string":      {f("a,b"), "must be a list of values"},
		"empty":       {f([]any{}), "at least one value"},
		"empty map":   {f(map[string]any{}), "at least one value"},
		"duplicate":   {f([]any{"a", "a"}), `lists "a" more than once`},
		"dup objects": {f([]any{"a", map[string]any{"value": "a"}}), `lists "a" more than once`},
		"empty value": {f([]any{""}), "empty value"},
		"no value":    {f([]any{map[string]any{"label": "A"}}), "needs a value"},
		"bad key":     {f([]any{map[string]any{"value": "a", "colour": "red"}}), `unknown key "colour"`},
		"bad item":    {f([]any{[]any{"a"}}), "item 0 must be a value"},
		"nil item":    {f([]any{nil}), "item 0 must be a value"},
		"bad label":   {f([]any{map[string]any{"value": "a", "label": []any{}}}), "label must be text"},
		"bad image":   {f([]any{map[string]any{"value": "a", "image": 5}}), "image must be an asset path"},
		"map label":   {f(map[string]any{"a": []any{}}), "label of \"a\" must be text"},
		"empty key":   {f(map[string]any{"": "x"}), "empty value"},
	}
	for name, tc := range bad {
		_, err := formOptions(tc.field)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	opts, _ := formOptions(f([]any{"a", map[string]any{"value": "b", "label": "B"}}))
	if got := formOptionValues(opts); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("values: %v", got)
	}
	if formOptionLabel(opts, "b") != "B" || formOptionLabel(opts, "zzz") != "zzz" {
		t.Errorf("labels")
	}
}

func TestFormMaxLength(t *testing.T) {
	for cfg, want := range map[any]int64{nil: 10000, 5: 5, int64(7): 7, 20000: 20000, 0: 10000, -2: 10000, "x": 10000} {
		f := Field{Config: map[string]any{}}
		if cfg != nil {
			f.Config["max_length"] = cfg
		}
		if got := formMaxLength(f); got != want {
			t.Errorf("%v: got %d, want %d", cfg, got, want)
		}
	}
}

func TestCleanFormText(t *testing.T) {
	for _, tc := range []struct {
		in        any
		multiline bool
		want      string
		rule      string
	}{
		{"  a  ", false, "a", ""},
		{"a\r\nb", true, "a\nb", ""},
		{"a\rb", true, "a\nb", ""},
		{"a\nb", false, "", "single_line"},
		{"\n a \n", false, "a", ""},
		{"a\x00", true, "", "type"},
		{"\xff", true, "", "type"},
		{3, true, "", "type"},
	} {
		got, err := cleanFormText(tc.in, tc.multiline, "text")
		switch {
		case tc.rule == "" && (err != nil || got != tc.want):
			t.Errorf("%q: got %q, %v", tc.in, got, err)
		case tc.rule != "" && (err == nil || err.Rule != tc.rule):
			t.Errorf("%q: got %q, %v; want rule %s", tc.in, got, err, tc.rule)
		}
	}
}

func TestDisplayFormValue(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"x", "x"},
		{true, "Yes"},
		{false, "No"},
		{5, "5"},
		{2.5, "2.5"},
		{float64(3), "3"},
		{[]string{"a", "b"}, "a, b"},
		{[]any{1, true, "two"}, "1, Yes, two"},
		{[]string{}, ""},
	} {
		if got := displayFormValue(tc.in); got != tc.want {
			t.Errorf("%#v: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("héllo wörld", 6); got != "héllo" {
		t.Errorf("got %q", got)
	}
	if got := truncateRunes("short", 10); got != "short" {
		t.Errorf("got %q", got)
	}
}

func TestCheckFormConfigKeys(t *testing.T) {
	f := Field{Type: "thing", Config: map[string]any{"b": 1, "a": 2, "placeholder": "p"}}
	err := checkFormConfig(f, true, "own")
	if err == nil || err.Error() != `config "a", "b" is not used by the "thing" field type; use one of "autocomplete", "own", "placeholder", "width"` {
		t.Errorf("got %v", err)
	}
	if err := checkFormConfig(Field{Type: "thing", Config: map[string]any{"own": 1}}, true, "own"); err != nil {
		t.Errorf("own key: %v", err)
	}
	if err := checkFormConfig(Field{Type: "thing", Config: map[string]any{"placeholder": "p"}}, false, "own"); err == nil {
		t.Errorf("layout types take no common keys")
	}
}

func TestFakeName(t *testing.T) {
	a, b := rand.New(rand.NewPCG(1, 2)), rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 20; i++ {
		x, y := fakeName(a), fakeName(b)
		if x != y || !strings.Contains(x, " ") {
			t.Fatalf("%q %q", x, y)
		}
	}
}
