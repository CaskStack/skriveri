package content_test

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata")

// pageBlueprintYAML is the plan's example blueprint, as a file holds it.
const pageBlueprintYAML = `title: Page
fields:
  - handle: title
    type: text
    required: true
  - handle: address
    type: group
    display: Address
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text, required: true}
  - handle: cast
    type: grid
    config: {min_rows: 0, max_rows: 20}
    fields:
      - {handle: actor, type: text, required: true}
      - {handle: character, type: text}
  - handle: blocks
    type: replicator
    config: {max_sets: 50}
    sets:
      - handle: text
        display: Text
        fields:
          - {handle: body, type: markdown, required: true}
      - handle: image
        display: Image
        fields:
          - {handle: photo, type: assets, config: {max_items: 1}}
          - {handle: caption, type: text}
      - handle: signup
        display: Sign-up form
        fields:
          - {handle: form, type: form}
`

// pageDataYAML is the plan's example entry's front matter, with a title.
const pageDataYAML = `title: The show
address:
  street: 123 Main Street
  city: Oslo
cast:
  - actor: Mark Hamill
    character: Luke Skywalker
blocks:
  - type: text
    body: |
      Let's talk about the show.
  - type: image
    photo: [night-manager.jpg]
    caption: The Night Manager
  - type: signup
    enabled: false
    form: newsletter
`

func pageBlueprint(t testing.TB) *content.Blueprint {
	t.Helper()
	bp, err := content.ParseBlueprint("page", []byte(pageBlueprintYAML))
	if err != nil {
		t.Fatal(err)
	}
	if err := bp.Check(content.NewFieldTypes()); err != nil {
		t.Fatal(err)
	}
	return bp
}

func pageData(t testing.TB) map[string]any {
	t.Helper()
	var data map[string]any
	if err := yaml.Unmarshal([]byte(pageDataYAML), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// canonicalPage is pageData in canonical form.
func canonicalPage() map[string]any {
	return map[string]any{
		"title":   "The show",
		"address": map[string]any{"street": "123 Main Street", "city": "Oslo"},
		"cast":    []any{map[string]any{"actor": "Mark Hamill", "character": "Luke Skywalker"}},
		"blocks": []any{
			map[string]any{"type": "text", "body": "Let's talk about the show."},
			map[string]any{"type": "image", "photo": []string{"night-manager.jpg"}, "caption": "The Night Manager"},
			map[string]any{"type": "signup", "enabled": false, "form": "newsletter"},
		},
	}
}

func TestCompoundBlueprintYAMLRoundTrip(t *testing.T) {
	bp := pageBlueprint(t)
	blocks, _ := bp.Field("blocks")
	if len(blocks.Sets) != 3 || blocks.Sets[1].Handle != "image" || blocks.Sets[1].Display != "Image" || len(blocks.Sets[1].Fields) != 2 {
		t.Fatalf("sets = %+v", blocks.Sets)
	}
	address, _ := bp.Field("address")
	if len(address.Fields) != 2 || !address.Fields[1].Required || address.Fields[1].Handle != "city" {
		t.Fatalf("address fields = %+v", address.Fields)
	}
	out, err := bp.EncodeYAML()
	if err != nil {
		t.Fatal(err)
	}
	again, err := content.ParseBlueprint("page", out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, bp) {
		t.Fatalf("round trip changed the blueprint:\n%s", out)
	}
	out2, _ := again.EncodeYAML()
	if string(out2) != string(out) {
		t.Errorf("encoding is not stable:\n%s\n---\n%s", out, out2)
	}
	// Keys come in a fixed order: the field's own, then fields, then sets.
	if !regexp.MustCompile(`(?s)- handle: blocks\n    type: replicator\n    config:\n      max_sets: 50\n    sets:\n      - handle: text\n        display: Text\n        fields:\n          - handle: body\n            type: markdown\n            required: true\n`).Match(out) {
		t.Errorf("unexpected layout:\n%s", out)
	}

	// Unknown keys are refused at every depth.
	for _, bad := range []string{
		"fields:\n  - handle: a\n    type: group\n    fields:\n      - {handle: b, type: text, colour: red}\n",
		"fields:\n  - handle: a\n    type: replicator\n    sets:\n      - {handle: b, colour: red, fields: [{handle: c, type: text}]}\n",
	} {
		if _, err := content.ParseBlueprint("x", []byte(bad)); err == nil {
			t.Errorf("unknown key accepted:\n%s", bad)
		}
	}

	// A form field keeps its own "fields".
	f, err := content.ParseForm("contact", []byte("title: Contact\nsections:\n  - fields:\n      - handle: who\n        type: group\n        fields:\n          - {handle: name, type: text}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ff := f.Sections[0].Fields; len(ff) != 1 || len(ff[0].Fields) != 1 || ff[0].Field.Fields != nil {
		t.Errorf("form group = %+v", ff)
	}
}

func TestBlueprintCloneIsDeep(t *testing.T) {
	bp := pageBlueprint(t)
	c := bp.Clone()
	if !reflect.DeepEqual(c, bp) {
		t.Fatal("clone differs")
	}
	c.Fields[1].Fields[0].Handle = "changed"
	c.Fields[3].Sets[0].Fields[0].Required = false
	c.Fields[3].Sets[1].Fields[0].Config["max_items"] = 9
	c.Fields[3].Sets[0].Handle = "changed"
	if !reflect.DeepEqual(bp, pageBlueprint(t)) {
		t.Errorf("changing the clone changed the original")
	}
}

func TestCompoundCheck(t *testing.T) {
	types := content.NewFieldTypes()
	text := func(h string) content.Field { return content.Field{Handle: h, Type: "text"} }
	group := func(h string, fields ...content.Field) content.Field {
		return content.Field{Handle: h, Type: "group", Fields: fields}
	}
	set := func(h string, fields ...content.Field) content.FieldSet {
		return content.FieldSet{Handle: h, Fields: fields}
	}
	for _, c := range []struct {
		name  string
		field content.Field
		want  string // a problem must contain it; "" means valid
	}{
		{"group", group("a", text("b")), ""},
		{"markdown named content inside", group("a", content.Field{Handle: "content", Type: "markdown"}), ""},
		{"entry attribute names are fine inside", group("a", text("slug"), text("id")), ""},
		{"depth 4", group("a", group("b", group("c", group("d", text("e"))))), ""},
		{"depth 5", group("a", group("b", group("c", group("d", group("e", text("f")))))), `field "a.b.c.d.e": compound fields nest at most 4 deep, and this one is at depth 5`},
		{"fields on text", content.Field{Handle: "a", Type: "text", Fields: []content.Field{text("b")}}, `field "a": type "text" does not take "fields"`},
		{"sets on text", content.Field{Handle: "a", Type: "text", Sets: []content.FieldSet{set("b", text("c"))}}, `field "a": type "text" does not take "sets"`},
		{"sets on group", content.Field{Handle: "a", Type: "group", Fields: []content.Field{text("b")}, Sets: []content.FieldSet{set("b", text("c"))}}, `field "a": a group does not take "sets"`},
		{"both", content.Field{Handle: "a", Type: "group", Fields: []content.Field{text("b")}, Sets: []content.FieldSet{set("b", text("c"))}}, `has both "fields" and "sets"`},
		{"group without fields", content.Field{Handle: "a", Type: "group"}, `field "a": a group needs at least one field under "fields"`},
		{"grid without fields", content.Field{Handle: "a", Type: "grid"}, `field "a": a grid needs at least one field under "fields"`},
		{"replicator without sets", content.Field{Handle: "a", Type: "replicator"}, `field "a": a replicator needs at least one set under "sets"`},
		{"replicator with fields", content.Field{Handle: "a", Type: "replicator", Fields: []content.Field{text("b")}, Sets: []content.FieldSet{set("s", text("c"))}}, `field "a": a replicator does not take "fields"`},
		{"set without fields", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s")}}, `field "a", set "s": a set needs at least one field`},
		{"invalid set handle", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("Bad", text("c"))}}, `field "a", set "Bad": handle "Bad" is invalid`},
		{"empty set handle", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("", text("c"))}}, `field "a", set 0: handle "" is invalid`},
		{"digit set handle", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("12", text("c"))}}, `field "a", set "12": handle "12" is all digits`},
		{"duplicate set", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", text("c")), set("s", text("d"))}}, `field "a", set "s": handle is used more than once`},
		{"type in a set", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", text("type"))}}, `field "a.s.type": "type" is reserved in a set`},
		{"enabled in a set", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", content.Field{Handle: "enabled", Type: "toggle"})}}, `field "a.s.enabled": "enabled" is reserved in a set`},
		{"type in a group", group("a", text("type")), ""},
		{"invalid child handle", group("a", text("B")), `field "a.B": handle "B" is invalid`},
		{"empty child handle", group("a", text("")), `field "a", field 0: handle "" is invalid`},
		{"digit child handle", group("a", text("2")), `field "a.2": handle "2" is all digits, which reads as a list position`},
		{"duplicate child", group("a", text("b"), text("b")), `field "a.b": handle is used more than once`},
		{"child without type", group("a", content.Field{Handle: "b"}), `field "a.b": type is required`},
		{"unknown child type", group("a", content.Field{Handle: "b", Type: "nope"}), `field "a.b": unknown type "nope"; use one of assets, date`},
		{"child config", group("a", content.Field{Handle: "b", Type: "integer", Config: map[string]any{"min": "x"}}), `field "a.b": config "min" must be a whole number`},
		{"set child config", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", content.Field{Handle: "n", Type: "select"})}}, `field "a.s.n": config "options" is required`},
		{"min_rows", content.Field{Handle: "a", Type: "grid", Fields: []content.Field{text("b")}, Config: map[string]any{"min_rows": -1}}, `field "a": config "min_rows" must be a whole number, 0 or more; got number -1`},
		{"max_rows zero", content.Field{Handle: "a", Type: "grid", Fields: []content.Field{text("b")}, Config: map[string]any{"max_rows": 0}}, `config "max_rows" must be a positive whole number`},
		{"max_rows string", content.Field{Handle: "a", Type: "grid", Fields: []content.Field{text("b")}, Config: map[string]any{"max_rows": "9"}}, `config "max_rows" must be a positive whole number, such as 20; got string "9"`},
		{"max_rows over cap", content.Field{Handle: "a", Type: "grid", Fields: []content.Field{text("b")}, Config: map[string]any{"max_rows": 501}}, `config "max_rows" is 501, above the limit of 500 items in a list`},
		{"min over max", content.Field{Handle: "a", Type: "grid", Fields: []content.Field{text("b")}, Config: map[string]any{"min_rows": 3, "max_rows": 2}}, `config "min_rows" (3) must not be greater than "max_rows" (2)`},
		{"max_sets", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", text("c"))}, Config: map[string]any{"max_sets": 1.5}}, `config "max_sets" must be a positive whole number`},
		{"max_sets bool", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", text("c"))}, Config: map[string]any{"max_sets": true}}, `config "max_sets" must be a positive whole number`},
		{"max_sets ok", content.Field{Handle: "a", Type: "replicator", Sets: []content.FieldSet{set("s", text("c"))}, Config: map[string]any{"max_sets": 500}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			bp := &content.Blueprint{Handle: "page", Fields: []content.Field{c.field}}
			err := bp.Check(types)
			if c.want == "" {
				if err != nil {
					t.Fatalf("Check: %v", err)
				}
				return
			}
			var cerr *content.ConfigError
			if !errors.As(err, &cerr) {
				t.Fatalf("Check = %v, want a ConfigError containing %q", err, c.want)
			}
			found := false
			for _, p := range cerr.Problems {
				found = found || strings.Contains(p, c.want)
			}
			if !found {
				t.Errorf("problems %q do not contain %q", cerr.Problems, c.want)
			}
		})
	}

	// Without a registry, the structure is still checked.
	bp := &content.Blueprint{Handle: "page", Fields: []content.Field{group("a", text("2"), text("2")), {Handle: "r", Type: "replicator", Sets: []content.FieldSet{set("s", text("type"))}}}}
	var cerr *content.ConfigError
	if err := bp.Check(nil); !errors.As(err, &cerr) || len(cerr.Problems) != 3 {
		t.Errorf("Check(nil) = %v", err)
	}
	// A top-level all-digit handle stays allowed, as it was.
	if err := (&content.Blueprint{Handle: "page", Fields: []content.Field{text("2024")}}).Check(types); err != nil {
		t.Errorf("top-level digits: %v", err)
	}
	// Parsing refuses a reserved set handle from a file too.
	if _, err := content.ParseBlueprint("page", []byte("fields:\n  - handle: a\n    type: replicator\n    sets:\n      - handle: s\n        fields: [{handle: enabled, type: toggle}]\n")); err == nil || !strings.Contains(err.Error(), `"enabled" is reserved in a set`) {
		t.Errorf("ParseBlueprint = %v", err)
	}
}

func TestValidateCompoundExample(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	out, err := bp.Validate(types, pageData(t))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, canonicalPage()) {
		t.Fatalf("Validate =\n%#v\nwant\n%#v", out, canonicalPage())
	}
	// Idempotent.
	again, err := bp.Validate(types, out)
	if err != nil || !reflect.DeepEqual(again, out) {
		t.Fatalf("second Validate = %#v, %v", again, err)
	}
	// Plain form, as a revision or a JSON column holds it, normalises back.
	plain := content.PlainData(out)
	back, err := bp.Validate(types, plain)
	if err != nil || !reflect.DeepEqual(back, out) {
		t.Fatalf("from plain = %#v, %v", back, err)
	}
	// Through JSON, numbers and all.
	raw, _ := json.Marshal(plain)
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if back, err := bp.Validate(types, decoded); err != nil || !reflect.DeepEqual(back, out) {
		t.Fatalf("from JSON = %#v, %v", back, err)
	}
	// The registry's own Normalize gives the same canonical value, and so
	// does the type's Normalize, which has no registry argument.
	blocks, _ := bp.Field("blocks")
	nv, err := types.Normalize(blocks, decoded["blocks"])
	if err != nil || !reflect.DeepEqual(nv, out["blocks"]) {
		t.Fatalf("FieldTypes.Normalize = %#v, %v", nv, err)
	}
	ft, _ := types.Get("replicator")
	nv, err = ft.Normalize(blocks, decoded["blocks"])
	if err != nil || !reflect.DeepEqual(nv, out["blocks"]) {
		t.Fatalf("Normalize = %#v, %v", nv, err)
	}
	if _, err := types.Normalize(content.Field{Handle: "x", Type: "nope"}, 1); err == nil {
		t.Error("unknown type normalised")
	}
}

// nestedBlueprint has a value of every built-in kind inside each compound
// shape, for the normalisation tests.
func nestedBlueprint() *content.Blueprint {
	leaves := []content.Field{
		{Handle: "s", Type: "text"},
		{Handle: "n", Type: "integer"},
		{Handle: "d", Type: "date"},
		{Handle: "at", Type: "date", Config: map[string]any{"time": true}},
		{Handle: "b", Type: "toggle"},
		{Handle: "tags", Type: "select", Config: map[string]any{"options": []any{"x", "y"}, "multiple": true}},
		{Handle: "md", Type: "markdown"},
	}
	return &content.Blueprint{Handle: "nested", Fields: []content.Field{
		{Handle: "g", Type: "group", Fields: append(append([]content.Field{}, leaves...),
			content.Field{Handle: "inner", Type: "group", Fields: []content.Field{{Handle: "s", Type: "text"}}})},
		{Handle: "rows", Type: "grid", Fields: leaves},
		{Handle: "sets", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "one", Fields: leaves},
			{Handle: "two", Fields: []content.Field{{Handle: "list", Type: "grid", Fields: []content.Field{{Handle: "s", Type: "text"}}}}},
		}},
	}}
}

func TestNormalizeCompoundInputShapes(t *testing.T) {
	types := content.NewFieldTypes()
	bp := nestedBlueprint()
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	at := time.Date(2024, 5, 1, 14, 30, 0, 0, time.UTC)
	want := map[string]any{"s": "x", "n": int64(3), "d": day, "at": at, "b": false, "tags": []string{"x"}, "md": "a\nb"}
	withType := func(m map[string]any, t string) map[string]any {
		out := map[string]any{"type": t}
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	for _, c := range []struct {
		name   string
		leaves map[string]any
	}{
		{"Go values", map[string]any{"s": "x", "n": int64(3), "d": day, "at": at, "b": false, "tags": []string{"x"}, "md": "a\nb\n"}},
		{"int", map[string]any{"s": "x", "n": 3, "d": "2024-05-01", "at": "2024-05-01T14:30:00Z", "b": false, "tags": []any{"x"}, "md": "a\r\nb"}},
		{"float64", map[string]any{"s": "x", "n": 3.0, "d": "2024-05-01T00:00:00Z", "at": "2024-05-01T16:30:00+02:00", "b": false, "tags": []any{"x"}, "md": "a\nb"}},
		{"json.Number", map[string]any{"s": "x", "n": json.Number("3"), "d": day.In(time.FixedZone("x", 3600)), "at": at.Add(time.Millisecond), "b": false, "tags": []string{"x"}, "md": "a\nb"}},
		{"empty extras dropped", map[string]any{"s": "x", "n": int64(3), "d": day, "at": at, "b": false, "tags": []string{"x"}, "md": "a\nb", "absent": nil}},
	} {
		t.Run(c.name, func(t *testing.T) {
			leaves := c.leaves
			delete(leaves, "absent")
			for _, shape := range []struct {
				name string
				data map[string]any
				want map[string]any
			}{
				{"map[string]any", map[string]any{
					"g":    mergeMaps(leaves, map[string]any{"inner": map[string]any{"s": "in"}}),
					"rows": []any{leaves, map[string]any{"s": ""}},
					"sets": []any{withType(leaves, "one"), map[string]any{"type": "two", "enabled": true, "list": []any{map[string]any{"s": "r"}}}},
				}, nil},
				{"[]map[string]any", map[string]any{
					"g":    mergeMaps(leaves, map[string]any{"inner": map[string]string{"s": "in"}}),
					"rows": []map[string]any{leaves, {}},
					"sets": []map[string]any{withType(leaves, "one"), {"type": "two", "list": []map[string]any{{"s": "r"}}}},
				}, nil},
				{"map[any]any", map[string]any{
					"g":    mergeMaps(leaves, map[string]any{"inner": map[any]any{"s": "in"}}),
					"rows": []any{leaves},
					"sets": []any{withType(leaves, "one"), map[any]any{"type": "two", "list": []any{map[any]any{"s": "r"}}}},
				}, nil},
			} {
				got, err := bp.Validate(types, shape.data)
				if err != nil {
					t.Fatalf("%s: %v", shape.name, err)
				}
				wantRows := []any{want}
				wantSets := []any{withType(want, "one"), map[string]any{"type": "two", "list": []any{map[string]any{"s": "r"}}}}
				if !reflect.DeepEqual(got["g"], mergeMaps(want, map[string]any{"inner": map[string]any{"s": "in"}})) {
					t.Errorf("%s: group = %#v", shape.name, got["g"])
				}
				if !reflect.DeepEqual(got["rows"], wantRows) {
					t.Errorf("%s: rows = %#v", shape.name, got["rows"])
				}
				if !reflect.DeepEqual(got["sets"], wantSets) {
					t.Errorf("%s: sets = %#v", shape.name, got["sets"])
				}
				again, err := bp.Validate(types, got)
				if err != nil || !reflect.DeepEqual(again, got) {
					t.Errorf("%s: not idempotent: %#v, %v", shape.name, again, err)
				}
				back, err := bp.Validate(types, content.PlainData(got))
				if err != nil || !reflect.DeepEqual(back, got) {
					t.Errorf("%s: plain round trip: %#v, %v", shape.name, back, err)
				}
			}
		})
	}
}

func mergeMaps(ms ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range ms {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func TestNormalizeCompoundEmpty(t *testing.T) {
	types := content.NewFieldTypes()
	bp := nestedBlueprint()
	for _, c := range []struct {
		name string
		in   map[string]any
		want map[string]any
	}{
		// Empty compound values stay as given at the top, where the
		// service layer drops them, but in canonical form.
		{"empty", map[string]any{"g": map[string]any{}, "rows": []string{}, "sets": []any{}},
			map[string]any{"g": map[string]any{}, "rows": []any{}, "sets": []any{}}},
		{"all empty", map[string]any{"g": map[string]any{"s": "", "tags": []any{}, "inner": map[string]any{"s": ""}}, "rows": []any{map[string]any{"s": "", "tags": []string{}}}},
			map[string]any{"g": map[string]any{}, "rows": []any{}}},
		// A set with nothing but its type is kept: choosing a set is a value.
		{"bare set", map[string]any{"sets": []any{map[string]any{"type": "one"}, map[string]any{"type": "two", "enabled": false}}},
			map[string]any{"sets": []any{map[string]any{"type": "one"}, map[string]any{"type": "two", "enabled": false}}}},
		{"empty rows dropped, others kept in order", map[string]any{"rows": []any{map[string]any{}, map[string]any{"s": "a"}, map[string]any{"n": nil}, map[string]any{"b": false}}},
			map[string]any{"rows": []any{map[string]any{"s": "a"}, map[string]any{"b": false}}}},
	} {
		got, err := bp.Validate(types, c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %#v, want %#v", c.name, got, c.want)
		}
		for k, v := range got {
			if v == nil {
				t.Errorf("%s: %s is nil", c.name, k)
			}
		}
	}

	// A required compound field refuses an empty value, at any depth.
	req := &content.Blueprint{Handle: "req", Fields: []content.Field{
		{Handle: "g", Type: "group", Required: true, Fields: []content.Field{{Handle: "s", Type: "text"}}},
		{Handle: "rows", Type: "grid", Required: true, Fields: []content.Field{{Handle: "s", Type: "text"}}},
		{Handle: "sets", Type: "replicator", Required: true, Sets: []content.FieldSet{{Handle: "one", Fields: []content.Field{
			{Handle: "inner", Type: "group", Required: true, Fields: []content.Field{{Handle: "s", Type: "text"}}},
		}}}},
	}}
	_, err := req.Validate(types, map[string]any{
		"g":    map[string]any{"s": ""},
		"rows": []any{map[string]any{}},
		"sets": []any{map[string]any{"type": "one", "inner": map[string]any{}}},
	})
	assertErrors(t, err, []string{
		"g required is required and must not be empty",
		"rows required is required and must not be empty",
		"sets.0.inner required is required and must not be empty",
	})
	_, err = req.Validate(types, map[string]any{"sets": []any{}})
	assertErrors(t, err, []string{
		"g required is required: provide an object with the fields \"s\"",
		"rows required is required: provide a list of rows",
		"sets required is required and must not be empty: provide a list of at most 500 sets",
	})
}

// An empty row, or an empty group that is not required, is dropped before
// its fields' required rules apply; a required group that is empty is
// refused as a whole, and a set is never dropped for being empty.
func TestNormalizeCompoundDropsEmptyBeforeRequired(t *testing.T) {
	types := content.NewFieldTypes()
	city := content.Field{Handle: "city", Type: "text", Required: true}
	address := content.Field{Handle: "address", Type: "group", Fields: []content.Field{{Handle: "street", Type: "text"}, city}}
	bp := &content.Blueprint{Handle: "p", Fields: []content.Field{
		{Handle: "cast", Type: "grid", Fields: []content.Field{
			{Handle: "role", Type: "text", Required: true},
			{Handle: "character", Type: "text"},
		}},
		{Handle: "outer", Type: "group", Fields: []content.Field{{Handle: "name", Type: "text"}, address}},
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{{Handle: "card", Fields: []content.Field{address}}}},
	}}
	got, err := bp.Validate(types, map[string]any{
		"cast":   []any{map[string]any{"role": "R"}, map[string]any{"role": ""}, map[string]any{}, map[string]any{"character": "", "role": nil}},
		"outer":  map[string]any{"name": "N", "address": map[string]any{"street": ""}},
		"blocks": []any{map[string]any{"type": "card", "address": map[string]any{"street": "", "city": ""}}},
	})
	if err != nil {
		t.Fatalf("empty rows and groups: %v", err)
	}
	want := map[string]any{
		"cast":   []any{map[string]any{"role": "R"}},
		"outer":  map[string]any{"name": "N"},
		"blocks": []any{map[string]any{"type": "card"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}

	// A group that holds a value still needs its required fields.
	_, err = bp.Validate(types, map[string]any{"outer": map[string]any{"address": map[string]any{"street": "S"}}})
	assertErrors(t, err, []string{"outer.address.city required is required: provide"})

	// A required group that is empty is refused as a whole.
	address.Required = true
	req := &content.Blueprint{Handle: "r", Fields: []content.Field{
		{Handle: "outer", Type: "group", Fields: []content.Field{{Handle: "name", Type: "text"}, address}},
	}}
	_, err = req.Validate(types, map[string]any{"outer": map[string]any{"name": "N", "address": map[string]any{"street": ""}}})
	assertErrors(t, err, []string{"outer.address required is required and must not be empty"})
}

// NormalizeStored puts what still fits the blueprint in canonical form,
// leaf by leaf, and keeps only what fails as given.
func TestNormalizeStored(t *testing.T) {
	types := content.NewFieldTypes()
	day := time.Date(2024, 2, 3, 0, 0, 0, 0, time.UTC)
	f := content.Field{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
		{Handle: "event", Fields: []content.Field{
			{Handle: "on", Type: "date"},
			{Handle: "seats", Type: "integer"},
			{Handle: "rows", Type: "grid", Fields: []content.Field{{Handle: "n", Type: "integer"}, {Handle: "name", Type: "text", Required: true}}},
		}},
	}}
	in := []any{
		map[string]any{"type": "gone", "on": "2024-02-03"},
		map[string]any{"type": "event", "on": "2024-02-03", "seats": "many", "extra": "x", "rows": []any{map[string]any{"n": 2.0}, "not a row"}},
		map[string]any{"type": "event", "enabled": "no", "on": "2024-02-03"},
	}
	got, err := types.NormalizeStored(f, in)
	want := []any{
		map[string]any{"type": "gone", "on": "2024-02-03"},
		map[string]any{"type": "event", "on": day, "seats": "many", "extra": "x", "rows": []any{map[string]any{"n": int64(2)}, "not a row"}},
		map[string]any{"type": "event", "enabled": "no", "on": "2024-02-03"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NormalizeStored = %#v\nwant %#v", got, want)
	}
	assertErrors(t, err, []string{
		// The set of an unknown type (0) is kept as decoded, with no error.
		`1.seats type must be a whole number`,
		`1.rows.0.name required is required`,
		`1.rows.1 type must be a row`,
		`1.extra unknown is not a field of set "event"`,
		`2.enabled type must be true or false`,
	})

	// A value Normalize accepts comes back as Normalize returns it.
	ok := []any{map[string]any{"type": "event", "on": "2024-02-03", "enabled": true}}
	got, err = types.NormalizeStored(f, ok)
	if err != nil || !reflect.DeepEqual(got, []any{map[string]any{"type": "event", "on": day}}) {
		t.Errorf("NormalizeStored of a valid value = %#v, %v", got, err)
	}
	// A leaf its type refuses is returned as given.
	if got, err := types.NormalizeStored(content.Field{Handle: "n", Type: "integer"}, "many"); got != "many" || err == nil {
		t.Errorf("NormalizeStored of a bad leaf = %#v, %v", got, err)
	}
}

// assertErrors checks a *ValidationError's errors, each written as
// "<field> <rule> <message prefix>", in order.
func assertErrors(t *testing.T, err error, want []string) {
	t.Helper()
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("got %v, want a ValidationError", err)
	}
	var got []string
	for _, fe := range verr.Errors {
		got = append(got, fe.Field+" "+fe.Rule+" "+fe.Message)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d errors, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("error %d:\n got %s\nwant %s...", i, got[i], want[i])
		}
	}
}

func TestValidateCompoundErrors(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	_, err := bp.Validate(types, map[string]any{
		"title":   "x",
		"address": map[string]any{"street": 5, "zip": "0150"},
		"cast": []any{
			map[string]any{"character": "Luke"},
			"Leia",
			map[string]any{"actor": "Carrie\nFisher", "extra": 1, "another": 2},
		},
		"blocks": []any{
			map[string]any{"type": "text"},
			map[string]any{"type": "video", "url": "x"},
			map[string]any{"body": "no type"},
			map[string]any{"type": "image", "photo": []any{"a.jpg", "b.jpg"}, "caption": 7, "enabled": "no"},
			map[string]any{"type": "image", "photo": []any{"/abs.jpg"}, "caption": "ok", "enabled": "no"},
			map[string]any{"type": "signup", "form": "Bad Handle", "type2": 1},
			map[string]any{"type": 3},
			42,
		},
		"stray": 1,
	})
	assertErrors(t, err, []string{
		`address.street type must be a single line of text; got number 5`,
		`address.city required is required: provide a single line of text`,
		`address.zip unknown is not a field of this group; remove it or use one of: street, city`,
		`cast.0.actor required is required: provide a single line of text`,
		`cast.1 type must be a row: an object with the fields "actor" (required), "character"; got string "Leia"`,
		`cast.2.actor single_line must be a single line of text without line breaks`,
		`cast.2.another unknown is not a field of this row; remove it or use one of: actor, character`,
		`cast.2.extra unknown is not a field of this row`,
		`blocks.0.body required is required: provide a Markdown string`,
		`blocks.1.type set_type names no set of this field: use one of "text", "image", "signup"; got "video"`,
		`blocks.2.type required is required: name the set, one of "text", "image", "signup"`,
		`blocks.3.enabled type must be true or false (false hides the set from the site); got string "no"`,
		`blocks.4.enabled type must be true or false`,
		`blocks.5.form `,
		`blocks.5.type2 unknown is not a field of set "signup"; remove it or use one of: form`,
		`blocks.6.type type must be a set handle, one of "text", "image", "signup"; got number 3`,
		`blocks.7 type must be a set: an object whose "type" is one of "text", "image", "signup"; got number 42`,
		`stray unknown is not a field of blueprint "page"`,
	})
	var verr *content.ValidationError
	errors.As(err, &verr)
	if fe := verr.For("blocks.1.type"); fe == nil || !reflect.DeepEqual(fe.Params["sets"], []string{"text", "image", "signup"}) {
		t.Errorf("set_type params = %+v", fe)
	}
	// Leaf rules keep their params, now under the path.
	_, err = bp.Validate(types, map[string]any{"title": "x", "blocks": []any{map[string]any{"type": "image", "photo": []any{"a.jpg", "b.jpg"}, "caption": 7}}})
	assertErrors(t, err, []string{
		`blocks.0.photo max_items must have at most 1 items; got 2`,
		`blocks.0.caption type must be a single line of text; got number 7`,
	})
	errors.As(err, &verr)
	if fe := verr.For("blocks.0.photo"); fe == nil || fe.Params["max"] != int64(1) {
		t.Errorf("max_items params = %+v", fe)
	}
	// The top level is as it was: the first error of the title is its
	// own, with the handle as its field.
	_, err = bp.Validate(types, map[string]any{"title": 1})
	assertErrors(t, err, []string{`title type must be a single line of text; got number 1`})

	// Not the right kind at the top of a compound field.
	_, err = bp.Validate(types, map[string]any{"title": "x", "address": "Oslo", "cast": map[string]any{}, "blocks": "text"})
	assertErrors(t, err, []string{
		`address type must be an object with the fields "street", "city" (required); got string "Oslo"`,
		`cast type must be a list of rows, each an object with the fields "actor" (required), "character", at most 20 rows; got an object`,
		`blocks type must be a list of at most 50 sets, each an object whose "type" is one of "text", "image", "signup"`,
	})
}

func TestValidateCompoundLimits(t *testing.T) {
	types := content.NewFieldTypes()
	row := map[string]any{"s": "x"}
	rows := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = row
		}
		return out
	}
	bp := &content.Blueprint{Handle: "limits", Fields: []content.Field{
		{Handle: "grid", Type: "grid", Config: map[string]any{"min_rows": 2, "max_rows": 3}, Fields: []content.Field{{Handle: "s", Type: "text"}}},
		{Handle: "free", Type: "grid", Fields: []content.Field{{Handle: "s", Type: "text"}}},
		{Handle: "sets", Type: "replicator", Config: map[string]any{"max_sets": 2}, Sets: []content.FieldSet{{Handle: "one", Fields: []content.Field{{Handle: "s", Type: "text"}}}}},
	}}
	one := map[string]any{"type": "one"}
	_, err := bp.Validate(types, map[string]any{"grid": rows(4), "sets": []any{one, one, one}})
	assertErrors(t, err, []string{
		`grid max_rows must have at most 3 rows; got 4: remove some`,
		`sets max_sets must have at most 2 sets; got 3`,
	})
	_, err = bp.Validate(types, map[string]any{"grid": append(rows(1), map[string]any{"s": ""})})
	assertErrors(t, err, []string{`grid min_rows must have at least 2 rows that are not empty; got 1`})
	if _, err := bp.Validate(types, map[string]any{"grid": []any{}, "free": rows(500)}); err != nil {
		t.Errorf("an empty grid and 500 rows: %v", err)
	}

	// The hard cap is checked before any item is read, so a huge list is
	// refused cheaply, with one error.
	huge := make([]any, 2_000_000)
	for i := range huge {
		huge[i] = "x"
	}
	start := time.Now()
	_, err = bp.Validate(types, map[string]any{"free": huge, "sets": huge})
	assertErrors(t, err, []string{
		`free max_items must have at most 500 rows; got 2000000`,
		`sets max_items must have at most 500 sets; got 2000000`,
	})
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("refusing a huge list took %v", d)
	}
}

func TestCompoundDescribe(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	for handle, want := range map[string]string{
		"address": `an object with the fields "street", "city" (required)`,
		"cast":    `a list of rows, each an object with the fields "actor" (required), "character", at most 20 rows`,
		"blocks":  `a list of at most 50 sets, each an object whose "type" is one of "text", "image", "signup", with that set's fields, and "enabled": false to hide it; a set of another type is refused unless the stored entry already holds it unchanged`,
	} {
		f, _ := bp.Field(handle)
		ft, _ := types.Get(f.Type)
		if got := ft.Describe(f); got != want {
			t.Errorf("%s: Describe = %q, want %q", handle, got, want)
		}
	}
	many := content.Field{Type: "group"}
	for i := range 12 {
		many.Fields = append(many.Fields, content.Field{Handle: fmt.Sprintf("f%d", i), Type: "text"})
	}
	ft, _ := types.Get("group")
	if got := ft.Describe(many); !strings.HasSuffix(got, `"f7", and 4 more`) {
		t.Errorf("long Describe = %q", got)
	}
	grid := content.Field{Type: "grid", Fields: []content.Field{{Handle: "a", Type: "text"}}, Config: map[string]any{"min_rows": 2}}
	ft, _ = types.Get("grid")
	if got := ft.Describe(grid); !strings.HasSuffix(got, "at least 2 rows") {
		t.Errorf("min Describe = %q", got)
	}
	grid.Config["max_rows"] = 4
	if got := ft.Describe(grid); !strings.HasSuffix(got, "from 2 to 4 rows") {
		t.Errorf("range Describe = %q", got)
	}
}

func TestCompoundJSONSchema(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	schema := bp.JSONSchema(types)
	got, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "page_schema.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if string(want) != string(got)+"\n" {
		t.Errorf("schema differs from %s (run with -update after checking):\n%s", golden, got)
	}

	// The example entry, in plain JSON form, satisfies the schema; data
	// with each kind of mistake does not.
	var s map[string]any
	if err := json.Unmarshal(got, &s); err != nil {
		t.Fatal(err)
	}
	asJSON := func(v any) any {
		raw, _ := json.Marshal(content.PlainData(v.(map[string]any)))
		var out any
		json.Unmarshal(raw, &out)
		return out
	}
	if problems := schemaCheck(s, asJSON(canonicalPage()), ""); len(problems) > 0 {
		t.Errorf("the example entry fails its schema: %q", problems)
	}
	for _, bad := range []map[string]any{
		{"title": "x", "address": map[string]any{"street": "x"}},
		{"title": "x", "address": map[string]any{"city": "x", "zip": "1"}},
		{"title": "x", "cast": []any{map[string]any{"character": "x"}}},
		{"title": "x", "blocks": []any{map[string]any{"type": "video"}}},
		{"title": "x", "blocks": []any{map[string]any{"type": "image", "body": "x"}}},
		{"title": "x", "blocks": []any{map[string]any{"type": "image", "enabled": "no"}}},
		{"title": "x", "blocks": []any{map[string]any{"type": "text"}}},
	} {
		if problems := schemaCheck(s, asJSON(bad), ""); len(problems) == 0 {
			t.Errorf("schema accepts %v", bad)
		}
		if _, err := bp.Validate(types, bad); err == nil {
			t.Errorf("Validate accepts %v", bad)
		}
	}
	// Nested properties have titles and descriptions as top-level ones do.
	blocks := s["properties"].(map[string]any)["blocks"].(map[string]any)
	image := blocks["items"].(map[string]any)["oneOf"].([]any)[1].(map[string]any)
	if image["title"] != "Image" || image["properties"].(map[string]any)["type"].(map[string]any)["const"] != "image" {
		t.Errorf("image set schema = %v", image)
	}
	caption := image["properties"].(map[string]any)["caption"].(map[string]any)
	if caption["description"] != "Must be a single line of text." {
		t.Errorf("caption = %v", caption)
	}
}

// schemaCheck checks a JSON value against the parts of JSON Schema that
// blueprint schemas use, and returns what fails.
func schemaCheck(s map[string]any, v any, path string) []string {
	var out []string
	fail := func(format string, args ...any) { out = append(out, path+": "+fmt.Sprintf(format, args...)) }
	if c, ok := s["const"]; ok && !reflect.DeepEqual(c, v) {
		fail("not const %v", c)
	}
	if enum, ok := s["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			found = found || reflect.DeepEqual(e, v)
		}
		if !found {
			fail("not in enum")
		}
	}
	if p, ok := s["pattern"].(string); ok {
		if str, ok := v.(string); ok && !regexp.MustCompile(p).MatchString(str) {
			fail("does not match %s", p)
		}
	}
	if oneOf, ok := s["oneOf"].([]any); ok {
		n := 0
		for _, alt := range oneOf {
			if len(schemaCheck(alt.(map[string]any), v, path)) == 0 {
				n++
			}
		}
		if n != 1 {
			fail("matches %d of oneOf", n)
		}
	}
	switch s["type"] {
	case "string":
		if _, ok := v.(string); !ok {
			fail("not a string")
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			fail("not a boolean")
		}
	case "integer":
		if f, ok := v.(float64); !ok || f != float64(int64(f)) {
			fail("not an integer")
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			fail("not an array")
			break
		}
		if m, ok := s["maxItems"].(float64); ok && float64(len(list)) > m {
			fail("too many items")
		}
		if m, ok := s["minItems"].(float64); ok && float64(len(list)) < m {
			fail("too few items")
		}
		if items, ok := s["items"].(map[string]any); ok {
			for i, item := range list {
				out = append(out, schemaCheck(items, item, fmt.Sprintf("%s.%d", path, i))...)
			}
		}
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			fail("not an object")
			break
		}
		props, _ := s["properties"].(map[string]any)
		for _, r := range s["required"].([]any) {
			if _, ok := obj[r.(string)]; !ok {
				fail("missing %s", r)
			}
		}
		for k, item := range obj {
			p, ok := props[k].(map[string]any)
			if !ok {
				if s["additionalProperties"] == false {
					fail("extra %s", k)
				}
				continue
			}
			out = append(out, schemaCheck(p, item, path+"."+k)...)
		}
	}
	return out
}

// headlineType is an application's own compound type: a group whose
// "text" must not repeat its "kicker". It is built on the package's
// helpers, as an application would build it.
type headlineType struct{ types *content.FieldTypes }

func (headlineType) Name() string                 { return "headline" }
func (headlineType) Shape() content.CompoundShape { return content.ShapeGroup }
func (headlineType) Describe(f content.Field) string {
	return content.DescribeCompound(content.ShapeGroup, f) + ", whose text differs from its kicker"
}
func (h headlineType) Normalize(f content.Field, v any) (any, error) {
	return h.NormalizeWith(h.types, f, v)
}
func (headlineType) NormalizeWith(types *content.FieldTypes, f content.Field, v any) (any, error) {
	out, err := content.NormalizeCompound(types, content.ShapeGroup, f, v)
	if err != nil {
		return nil, err
	}
	m := out.(map[string]any)
	if m["text"] != nil && m["text"] == m["kicker"] {
		return nil, &content.FieldError{Field: "text", Rule: "repeats", Message: "must differ from the kicker"}
	}
	return out, nil
}
func (h headlineType) Schema(f content.Field) map[string]any { return h.SchemaWith(h.types, f) }
func (headlineType) SchemaWith(types *content.FieldTypes, f content.Field) map[string]any {
	s := content.CompoundSchema(types, content.ShapeGroup, f)
	s["x-headline"] = true
	return s
}

func TestCustomCompoundType(t *testing.T) {
	types := content.NewFieldTypes()
	types.Register(headlineType{types: types})
	bp := &content.Blueprint{Handle: "story", Fields: []content.Field{
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{{Handle: "hero", Fields: []content.Field{
			{Handle: "head", Type: "headline", Required: true, Fields: []content.Field{
				{Handle: "kicker", Type: "text"},
				{Handle: "text", Type: "text", Required: true},
				{Handle: "on", Type: "date"},
			}},
		}}}},
	}}
	if err := bp.Check(types); err != nil {
		t.Fatal(err)
	}
	if err := (&content.Blueprint{Handle: "x", Fields: []content.Field{{Handle: "h", Type: "headline"}}}).Check(types); err == nil || !strings.Contains(err.Error(), `a headline needs at least one field under "fields"`) {
		t.Errorf("Check without fields = %v", err)
	}
	_, err := bp.Validate(types, map[string]any{"blocks": []any{
		map[string]any{"type": "hero", "head": map[string]any{"kicker": "Hi", "text": "Hi"}},
		map[string]any{"type": "hero", "head": map[string]any{"kicker": "Hi"}},
	}})
	assertErrors(t, err, []string{
		"blocks.0.head.text repeats must differ from the kicker",
		"blocks.1.head.text required is required",
	})
	out, err := bp.Validate(types, map[string]any{"blocks": []any{map[string]any{"type": "hero", "head": map[string]any{"text": "Go", "on": "2024-05-01"}}}})
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	if !reflect.DeepEqual(out["blocks"], []any{map[string]any{"type": "hero", "head": map[string]any{"text": "Go", "on": day}}}) {
		t.Errorf("out = %#v", out)
	}
	// The walkers and the schema see inside it.
	found := content.FindValues(types, bp.Fields, out, func(f content.Field) bool { return f.Type == "date" })
	if len(found) != 1 || found[0].Path != "blocks.0.head.on" || found[0].DefinitionPath != "blocks.hero.head.on" {
		t.Errorf("FindValues = %+v", found)
	}
	head := bp.JSONSchema(types)["properties"].(map[string]any)["blocks"].(map[string]any)["items"].(map[string]any)["oneOf"].([]any)[0].(map[string]any)["properties"].(map[string]any)["head"].(map[string]any)
	if head["x-headline"] != true || head["properties"].(map[string]any)["on"] == nil {
		t.Errorf("schema = %v", head)
	}
	if !content.NestsType(bp.Fields, "date") || content.NestsType(bp.Fields, "replicator") {
		t.Error("NestsType")
	}
}

func TestCompoundTypesAreRegistryLocal(t *testing.T) {
	a, b := content.NewFieldTypes(), content.NewFieldTypes()
	b.Register(upperType{})
	f := content.Field{Handle: "g", Type: "group", Fields: []content.Field{{Handle: "code", Type: "upper"}}}
	ga, _ := a.Get("group")
	gb, _ := b.Get("group")
	if _, err := ga.Normalize(f, map[string]any{"code": "x"}); err == nil {
		t.Error("registry a has no upper type, but its group normalised one")
	}
	if v, err := gb.Normalize(f, map[string]any{"code": "x"}); err != nil || !reflect.DeepEqual(v, map[string]any{"code": "X"}) {
		t.Errorf("registry b: %v, %v", v, err)
	}
}

func TestCloneDataCompound(t *testing.T) {
	data := canonicalPage()
	data["odd"] = []map[string]any{{"a": []any{map[string]any{"b": "c"}}}}
	c := content.CloneData(data)
	if !reflect.DeepEqual(c, data) {
		t.Fatal("clone differs")
	}
	c["address"].(map[string]any)["city"] = "x"
	c["cast"].([]any)[0].(map[string]any)["actor"] = "x"
	c["blocks"].([]any)[1].(map[string]any)["photo"].([]string)[0] = "x"
	c["odd"].([]map[string]any)[0]["a"].([]any)[0].(map[string]any)["b"] = "x"
	if !reflect.DeepEqual(data, mergeMaps(canonicalPage(), map[string]any{"odd": []map[string]any{{"a": []any{map[string]any{"b": "c"}}}}})) {
		t.Errorf("changing the clone changed the original: %#v", data)
	}
}

func TestPlainDataCompound(t *testing.T) {
	types := content.NewFieldTypes()
	bp := nestedBlueprint()
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	canonical, err := bp.Validate(types, map[string]any{
		"g":    map[string]any{"d": day, "n": 4, "inner": map[string]any{"s": "x"}},
		"rows": []any{map[string]any{"tags": []any{"x", "y"}, "b": true}},
		"sets": []any{map[string]any{"type": "two", "list": []any{}}, map[string]any{"type": "one", "enabled": false, "at": "2024-05-01T10:00:00Z"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	plain := content.PlainData(canonical)
	want := map[string]any{
		"g":    map[string]any{"d": "2024-05-01T00:00:00Z", "n": int64(4), "inner": map[string]any{"s": "x"}},
		"rows": []any{map[string]any{"tags": []string{"x", "y"}, "b": true}},
		"sets": []any{map[string]any{"type": "two"}, map[string]any{"type": "one", "enabled": false, "at": "2024-05-01T10:00:00Z"}},
	}
	if !reflect.DeepEqual(plain, want) {
		t.Fatalf("PlainData =\n%#v\nwant\n%#v", plain, want)
	}
	if !content.SameData(plain, canonical) || !content.SameData(canonical, content.CloneData(canonical)) {
		t.Error("SameData: plain and canonical differ")
	}
	back, err := bp.Validate(types, plain)
	if err != nil || !reflect.DeepEqual(back, canonical) {
		t.Errorf("plain round trip = %#v, %v", back, err)
	}
	// The empty list collapses to []string{} in plain form, and back.
	empty := map[string]any{"rows": []any{}, "g": map[string]any{}}
	if p := content.PlainData(empty); !reflect.DeepEqual(p, map[string]any{"rows": []string{}, "g": map[string]any{}}) {
		t.Errorf("plain empty = %#v", p)
	}
	if back, err := bp.Validate(types, content.PlainData(empty)); err != nil || !reflect.DeepEqual(back, map[string]any{"rows": []any{}, "g": map[string]any{}}) {
		t.Errorf("empty round trip = %#v, %v", back, err)
	}
	other := content.CloneData(canonical)
	other["sets"].([]any)[1].(map[string]any)["enabled"] = true
	if content.SameData(other, canonical) {
		t.Error("SameData missed a nested change")
	}
}

// TestQueryOnCompoundFields pins what conditions and orders on a compound
// field do: compound values are not queryable beyond the evaluator's
// rules for maps and lists, and nothing panics.
func TestQueryOnCompoundFields(t *testing.T) {
	data := canonicalPage()
	entries := []*content.Entry{
		{ID: "01HZY3N7Q8V9W0X1Y2Z3A4B5C1", Collection: "p", Slug: "a", Data: data},
		{ID: "01HZY3N7Q8V9W0X1Y2Z3A4B5C2", Collection: "p", Slug: "b", Data: map[string]any{"address": map[string]any{"city": "Bergen"}, "cast": []any{}}},
		{ID: "01HZY3N7Q8V9W0X1Y2Z3A4B5C3", Collection: "p", Slug: "c"},
	}
	slugs := func(q content.EntryQuery) string {
		var out []string
		for _, e := range q.Apply(entries) {
			out = append(out, e.Slug)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		q    content.EntryQuery
		want string
	}{
		{content.NewQuery("p").Where("address", content.Eq, map[string]any{"city": "Bergen"}), "b"},
		{content.NewQuery("p").Where("address", content.Ne, map[string]any{"city": "Bergen"}), "a,c"},
		{content.NewQuery("p").Where("address", content.Eq, "Oslo"), ""},
		{content.NewQuery("p").Where("address.city", content.Eq, "Oslo"), ""},
		{content.NewQuery("p").Where("cast", content.Eq, "Mark Hamill"), ""},
		{content.NewQuery("p").Where("blocks", content.Contains, "text"), ""},
		{content.NewQuery("p").Where("blocks", content.Gt, 1), ""},
		{content.NewQuery("p").OrderBy("address", content.Asc), "a,b,c"},
		{content.NewQuery("p").OrderBy("blocks", content.Desc).OrderBy("cast", content.Asc), "a,b,c"},
	} {
		if got := slugs(c.q); got != c.want {
			t.Errorf("%+v = %q, want %q", c.q, got, c.want)
		}
	}
}

// FuzzCompoundValues feeds arbitrary JSON to every compound shape and
// checks that validation and the walkers never panic, that what validates
// validates again unchanged, and that its plain form normalises back to it.
func FuzzCompoundValues(f *testing.F) {
	for _, seed := range []string{
		`{"city": "Oslo"}`,
		`[{"actor": "A"}, {}]`,
		`[{"type": "text", "body": "x"}, {"type": "image", "photo": ["a.jpg"], "enabled": false}]`,
		`[{"type": "two", "list": [{"s": "x"}]}, {"type": "one", "n": 1.0, "d": "2024-05-01", "tags": ["x"]}]`,
		`{"s": "x", "inner": {"s": ""}, "n": 1e3, "at": "2024-05-01T10:00:00+02:00"}`,
		`[[], {}, null, "x", 1, true]`,
		`[{"type": null}, {"type": "one", "enabled": "no"}]`,
		`null`,
	} {
		f.Add([]byte(seed))
	}
	types := content.NewFieldTypes()
	page := pageBlueprint(f)
	nested := nestedBlueprint()
	f.Fuzz(func(t *testing.T, raw []byte) {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return
		}
		for _, bp := range []*content.Blueprint{page, nested} {
			for _, f := range bp.Fields {
				data := map[string]any{f.Handle: v}
				before := content.CloneData(data)
				out, err := bp.Validate(types, data)
				content.WalkValues(types, bp.Fields, data, func(n content.ValueNode) (any, bool) { return "x", !n.Compound })
				content.FindValues(types, bp.Fields, data, func(content.Field) bool { return true })
				content.DiffFields(data, out, bp.Fields, func(content.Field, string) bool { return true })
				content.IsEmpty(v)
				content.ValueAt(data, f.Handle+".0.type")
				if !reflect.DeepEqual(data, before) {
					t.Fatalf("Validate or a walk changed its input")
				}
				if err != nil {
					continue
				}
				again, err := bp.Validate(types, out)
				if err != nil || !reflect.DeepEqual(again, out) {
					t.Fatalf("%s: not idempotent: %#v -> %#v, %v", f.Handle, out, again, err)
				}
				back, err := bp.Validate(types, content.PlainData(out))
				if err != nil || !reflect.DeepEqual(back, out) {
					t.Fatalf("%s: plain round trip: %#v -> %#v, %v", f.Handle, out, back, err)
				}
				if len(content.DiffFields(out, back, bp.Fields, nil)) != 0 || !content.SameData(out, back) {
					t.Fatalf("%s: a round trip shows as a change", f.Handle)
				}
			}
		}
	})
}

func TestValidateGridMaxRowsIgnoresEmptyRows(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "limits", Fields: []content.Field{
		{Handle: "grid", Type: "grid", Config: map[string]any{"max_rows": 2}, Fields: []content.Field{{Handle: "s", Type: "text"}}},
	}}
	full, empty := map[string]any{"s": "x"}, map[string]any{"s": ""}
	out, err := bp.Validate(types, map[string]any{"grid": []any{full, empty, full, empty}})
	if err != nil {
		t.Fatalf("two rows and two empty rows under max_rows 2: %v", err)
	}
	if got := out["grid"].([]any); len(got) != 2 {
		t.Errorf("kept %d rows, want 2", len(got))
	}
	_, err = bp.Validate(types, map[string]any{"grid": []any{full, full, full, empty}})
	assertErrors(t, err, []string{`grid max_rows must have at most 2 rows; got 3: remove some`})
}

func TestValidateRequiredTextRejectsWhitespace(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "req", Fields: []content.Field{
		{Handle: "title", Type: "text", Required: true},
		{Handle: "grp", Type: "group", Fields: []content.Field{{Handle: "s", Type: "textarea", Required: true}}},
	}}
	_, err := bp.Validate(types, map[string]any{"title": "  \t", "grp": map[string]any{"s": " \n "}})
	if err == nil {
		t.Fatal("whitespace-only required text was accepted")
	}
	for _, p := range []string{"title", "grp.s"} {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error does not name %q: %v", p, err)
		}
	}
	if _, err := bp.Validate(types, map[string]any{"title": " a ", "grp": map[string]any{"s": "b"}}); err != nil {
		t.Errorf("real text: %v", err)
	}
}
