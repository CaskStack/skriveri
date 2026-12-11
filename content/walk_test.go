package content_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func TestWalkFields(t *testing.T) {
	bp := pageBlueprint(t)
	var got []string
	err := content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		var parents []string
		for _, p := range n.Parents {
			parents = append(parents, p.Handle)
		}
		got = append(got, n.Path+" set="+n.Set+" parents="+strings.Join(parents, ","))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"title set= parents=",
		"address set= parents=",
		"address.street set= parents=address",
		"address.city set= parents=address",
		"cast set= parents=",
		"cast.actor set= parents=cast",
		"cast.character set= parents=cast",
		"blocks set= parents=",
		"blocks.text.body set=text parents=blocks",
		"blocks.image.photo set=image parents=blocks",
		"blocks.image.caption set=image parents=blocks",
		"blocks.signup.form set=signup parents=blocks",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("WalkFields:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Every definition path the walk gives resolves with FieldAt.
	content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		if f, ok := bp.FieldAt(n.Path); !ok || f.Handle != n.Field.Handle {
			t.Errorf("FieldAt(%q) = %v, %v", n.Path, f, ok)
		}
		return nil
	})

	// SkipChildren skips one field's children; another error stops.
	got = nil
	content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		got = append(got, n.Path)
		if n.Path == "address" || n.Path == "blocks" {
			return content.SkipChildren
		}
		return nil
	})
	if strings.Join(got, ",") != "title,address,cast,cast.actor,cast.character,blocks" {
		t.Errorf("SkipChildren: %v", got)
	}
	stop := errors.New("stop")
	got = nil
	err = content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		got = append(got, n.Path)
		if n.Path == "cast.actor" {
			return stop
		}
		return nil
	})
	if err != stop || got[len(got)-1] != "cast.actor" {
		t.Errorf("stop: %v %v", err, got)
	}
	// Leaves can stop the walk too.
	if err := content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		if n.Path == "title" {
			return stop
		}
		return nil
	}); err != stop {
		t.Errorf("stop at a leaf: %v", err)
	}

	// Parents are not shared between visits.
	var kept [][]content.Field
	content.WalkFields(bp.Fields, func(n content.FieldNode) error {
		kept = append(kept, n.Parents)
		return nil
	})
	if kept[3][0].Handle != "address" || kept[5][0].Handle != "cast" || kept[8][0].Handle != "blocks" {
		t.Errorf("parents were overwritten: %v", kept)
	}
}

func TestNestsType(t *testing.T) {
	bp := pageBlueprint(t)
	for typ, want := range map[string]bool{"assets": true, "form": true, "markdown": true, "text": true, "terms": false, "replicator": false, "group": false} {
		if got := content.NestsType(bp.Fields, typ); got != want {
			t.Errorf("NestsType(%q) = %v", typ, got)
		}
	}
}

func TestWalkValues(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	data := canonicalPage()
	var got []string
	out := content.WalkValues(types, bp.Fields, data, func(n content.ValueNode) (any, bool) {
		kind := "leaf"
		if n.Compound {
			kind = "compound"
		}
		got = append(got, n.Path+" "+n.DefinitionPath+" "+kind+" "+n.Set)
		return nil, false
	})
	want := []string{
		"title title leaf ",
		"address address compound ",
		"address.street address.street leaf ",
		"address.city address.city leaf ",
		"cast cast compound ",
		"cast.0.actor cast.actor leaf ",
		"cast.0.character cast.character leaf ",
		"blocks blocks compound ",
		"blocks.0.body blocks.text.body leaf text",
		"blocks.1.photo blocks.image.photo leaf image",
		"blocks.1.caption blocks.image.caption leaf image",
		"blocks.2.form blocks.signup.form leaf signup",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("WalkValues:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !sameMap(out, data) {
		t.Error("a walk without replacements returned another map")
	}
	// Each visit's value is the value at its path.
	content.WalkValues(types, bp.Fields, data, func(n content.ValueNode) (any, bool) {
		if v, ok := content.ValueAt(data, n.Path); !ok || !reflect.DeepEqual(v, n.Value) {
			t.Errorf("ValueAt(%q) = %v, want %v", n.Path, v, n.Value)
		}
		if dp, ok := content.DefinitionPath(types, bp.Fields, data, n.Path); !ok || dp != n.DefinitionPath {
			t.Errorf("DefinitionPath(%q) = %q, want %q", n.Path, dp, n.DefinitionPath)
		}
		return nil, false
	})
}

func sameMap(a, b map[string]any) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

func TestWalkValuesReplaces(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	for _, c := range []struct {
		name string
		data map[string]any
	}{
		{"canonical", canonicalPage()},
		// Go callers may hold rows as []map[string]any.
		{"[]map[string]any", func() map[string]any {
			d := canonicalPage()
			d["cast"] = []map[string]any{{"actor": "Mark Hamill", "character": "Luke Skywalker"}}
			var blocks []map[string]any
			for _, b := range d["blocks"].([]any) {
				blocks = append(blocks, b.(map[string]any))
			}
			d["blocks"] = blocks
			return d
		}()},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := content.CloneData(c.data)
			out := content.WalkValues(types, bp.Fields, c.data, func(n content.ValueNode) (any, bool) {
				switch {
				case n.Field.Type == "text" && n.Path == "cast.0.actor":
					return strings.ToUpper(n.Value.(string)), true
				case n.Field.Type == "assets":
					return []string{"renamed.jpg"}, true
				case n.Field.Type == "form":
					return nil, true // removed
				case n.Path == "address":
					return map[string]any{"city": "Bergen"}, true // not walked into
				case n.Path == "address.city":
					t.Error("walked into a replaced value")
				}
				return nil, false
			})
			if !reflect.DeepEqual(c.data, before) {
				t.Fatalf("the input changed:\n%#v", c.data)
			}
			for path, want := range map[string]any{
				"cast.0.actor":     "MARK HAMILL",
				"cast.0.character": "Luke Skywalker",
				"blocks.1.photo":   []string{"renamed.jpg"},
				"address":          map[string]any{"city": "Bergen"},
				"title":            "The show",
			} {
				if v, ok := content.ValueAt(out, path); !ok || !reflect.DeepEqual(v, want) {
					t.Errorf("%s = %#v", path, v)
				}
			}
			if _, ok := content.ValueAt(out, "blocks.2.form"); ok {
				t.Error("the form value was not removed")
			}
			if v, _ := content.ValueAt(out, "blocks.2.enabled"); v != false {
				t.Errorf("the set lost its other keys: %v", v)
			}
			// What held no replacement is shared, not copied.
			if !reflect.DeepEqual(out["title"], c.data["title"]) {
				t.Error("title")
			}
			if a, b := out["blocks"], c.data["blocks"]; c.name == "canonical" && reflect.ValueOf(a).Index(0).Elem().UnsafePointer() != reflect.ValueOf(b).Index(0).Elem().UnsafePointer() {
				t.Error("an unchanged set was copied")
			}
		})
	}
}

func TestWalkValuesMismatchedData(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	data := map[string]any{
		"title":   []any{"not", "text"},
		"address": "Oslo",
		"cast":    []any{"row", 3, nil, map[string]any{"actor": 7, "extra": "x"}, []any{}},
		"blocks": []any{
			map[string]any{"type": "video", "body": "x"},
			map[string]any{"body": "no type"},
			map[string]any{"type": 9},
			map[string]any{"type": "text", "body": map[string]any{"odd": true}},
			"text",
		},
		"stray": map[string]any{"a": 1},
	}
	before := content.CloneData(data)
	var got []string
	out := content.WalkValues(types, bp.Fields, data, func(n content.ValueNode) (any, bool) {
		got = append(got, n.Path)
		return "x", n.Path == "blocks.3.body"
	})
	if strings.Join(got, ",") != "title,address,cast,cast.3.actor,blocks,blocks.3.body" {
		t.Errorf("visited %v", got)
	}
	if !reflect.DeepEqual(data, before) {
		t.Error("the input changed")
	}
	if v, _ := content.ValueAt(out, "blocks.3.body"); v != "x" {
		t.Errorf("replacement in mismatched data: %v", v)
	}
	// Nothing to walk.
	if out := content.WalkValues(types, bp.Fields, nil, func(content.ValueNode) (any, bool) { return 1, true }); out != nil {
		t.Errorf("nil data: %v", out)
	}
	if out := content.WalkValues(nil, nil, data, func(content.ValueNode) (any, bool) { return 1, true }); !sameMap(out, data) {
		t.Error("no fields")
	}
	// Odd list kinds are walked into as well.
	odd := map[string]any{"cast": []map[string]string{{"actor": "A"}}, "address": map[string]string{"city": "B"}}
	got = nil
	content.WalkValues(types, bp.Fields, odd, func(n content.ValueNode) (any, bool) {
		got = append(got, n.Path)
		return nil, false
	})
	if strings.Join(got, ",") != "address,address.city,cast,cast.0.actor" {
		t.Errorf("odd kinds: %v", got)
	}
}

func TestFindValues(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "x", Fields: []content.Field{
		{Handle: "tags", Type: "terms", Config: map[string]any{"taxonomy": "tags"}},
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "a", Fields: []content.Field{{Handle: "tags", Type: "terms", Config: map[string]any{"taxonomy": "tags"}}, {Handle: "cats", Type: "terms", Config: map[string]any{"taxonomy": "cats"}}}},
			{Handle: "b", Fields: []content.Field{{Handle: "rows", Type: "grid", Fields: []content.Field{{Handle: "tags", Type: "terms", Config: map[string]any{"taxonomy": "tags"}}}}}},
		}},
	}}
	data := map[string]any{
		"tags": []string{"go"},
		"blocks": []any{
			map[string]any{"type": "a", "tags": []string{"rust"}, "cats": []string{"news"}},
			map[string]any{"type": "b", "rows": []any{map[string]any{"tags": []string{"zig"}}, map[string]any{}}},
		},
	}
	found := content.FindValues(types, bp.Fields, data, func(f content.Field) bool {
		return f.Type == "terms" && f.Config["taxonomy"] == "tags"
	})
	var got []string
	for _, n := range found {
		got = append(got, n.Path+"="+strings.Join(n.Value.([]string), ","))
	}
	if strings.Join(got, " ") != "tags=go blocks.0.tags=rust blocks.1.rows.0.tags=zig" {
		t.Errorf("FindValues = %v", got)
	}
	if !content.NestsType(bp.Fields, "terms") || content.NestsType(bp.Fields[:1], "terms") {
		t.Error("NestsType")
	}
}

// A value inside a disabled set, at any depth below it, is marked
// Disabled; the walk still visits it.
func TestWalkValuesMarksDisabledSets(t *testing.T) {
	types := content.NewFieldTypes()
	tags := content.Field{Handle: "tags", Type: "terms", Config: map[string]any{"taxonomy": "tags"}}
	inner := content.Field{Handle: "inner", Type: "replicator", Sets: []content.FieldSet{{Handle: "i", Fields: []content.Field{tags}}}}
	fields := []content.Field{
		tags,
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "a", Fields: []content.Field{tags, {Handle: "rows", Type: "grid", Fields: []content.Field{tags}}, inner}},
		}},
	}
	data := map[string]any{
		"tags": []string{"top"},
		"blocks": []any{
			map[string]any{"type": "a", "tags": []string{"on"}, "inner": []any{map[string]any{"type": "i", "enabled": false, "tags": []string{"inner-off"}}}},
			map[string]any{"type": "a", "enabled": false, "tags": []string{"off"}, "rows": []any{map[string]any{"tags": []string{"row-off"}}},
				"inner": []any{map[string]any{"type": "i", "tags": []string{"deep-off"}}}},
			map[string]any{"type": "a", "enabled": true, "tags": []string{"on-again"}},
		},
	}
	var got []string
	for _, n := range content.FindValues(types, fields, data, func(f content.Field) bool { return f.Type == "terms" }) {
		got = append(got, fmt.Sprintf("%s=%v", n.Value.([]string)[0], n.Disabled))
	}
	want := "top=false on=false inner-off=true off=true row-off=true deep-off=true on-again=false"
	if strings.Join(got, " ") != want {
		t.Errorf("Disabled = %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestPruneData(t *testing.T) {
	types := content.NewFieldTypes()
	fields := []content.Field{
		{Handle: "title", Type: "text"},
		{Handle: "seo", Type: "group", Fields: []content.Field{{Handle: "title", Type: "text"}}},
		{Handle: "cast", Type: "grid", Fields: []content.Field{{Handle: "role", Type: "text"}}},
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "markdown"},
				{Handle: "inner", Type: "replicator", Sets: []content.FieldSet{{Handle: "q", Fields: []content.Field{{Handle: "s", Type: "text"}}}}}}},
		}},
	}
	data := map[string]any{
		"title":   "T",
		"summary": "gone",
		"seo":     map[string]any{"title": "S", "canonical": "/x"},
		"cast":    []any{map[string]any{"role": "R"}, map[string]any{"role": "S", "since": "2024"}, "not a row"},
		"blocks": []any{
			map[string]any{"type": "quote", "cite": "Q"},
			map[string]any{"type": "text", "enabled": false, "body": "B", "inner": []any{map[string]any{"type": "q", "s": "x", "z": 1}, map[string]any{"type": "gone"}}},
			map[string]any{"body": "no type"},
		},
	}
	before := content.CloneData(data)
	got, dropped := content.PruneData(types, fields, data)
	want := map[string]any{
		"title": "T",
		"seo":   map[string]any{"title": "S"},
		"cast":  []any{map[string]any{"role": "R"}, map[string]any{"role": "S"}, "not a row"},
		"blocks": []any{
			map[string]any{"type": "text", "enabled": false, "body": "B", "inner": []any{map[string]any{"type": "q", "s": "x"}}},
			map[string]any{"body": "no type"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PruneData = %#v\nwant %#v", got, want)
	}
	if w := []string{"summary", "seo.canonical", "cast.1.since", "blocks.0", "blocks.1.inner.0.z", "blocks.1.inner.1"}; !reflect.DeepEqual(dropped, w) {
		t.Errorf("dropped = %v, want %v", dropped, w)
	}
	if !reflect.DeepEqual(data, before) {
		t.Error("PruneData modified its data")
	}
	// Nothing to prune: data itself.
	clean := map[string]any{"title": "T", "cast": []any{map[string]any{"role": "R"}}}
	if got, dropped := content.PruneData(types, fields, clean); dropped != nil || !sameMap(got, clean) {
		t.Errorf("PruneData of clean data = %#v, %v", got, dropped)
	}
}

func TestValueAt(t *testing.T) {
	data := canonicalPage()
	data["odd"] = []map[string]any{{"a": "b"}}
	data["strs"] = []string{"x", "y"}
	data["ints"] = []int64{4, 5}
	for path, want := range map[string]any{
		"title":            "The show",
		"address.city":     "Oslo",
		"cast.0.actor":     "Mark Hamill",
		"blocks.1.photo.0": "night-manager.jpg",
		"blocks.2.enabled": false,
		"odd.0.a":          "b",
		"strs.1":           "y",
		"ints.1":           int64(5),
	} {
		if v, ok := content.ValueAt(data, path); !ok || !reflect.DeepEqual(v, want) {
			t.Errorf("ValueAt(%q) = %v, %v", path, v, ok)
		}
	}
	for _, path := range []string{"", "nope", "title.x", "cast.1", "cast.x", "cast.-1", "cast.01.actor", "blocks.0.nope", "address.city.x"} {
		if v, ok := content.ValueAt(data, path); ok {
			t.Errorf("ValueAt(%q) = %v", path, v)
		}
	}
	e := &content.Entry{Slug: "home", Date: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), Data: data}
	if v, ok := e.ValueAt("slug"); !ok || v != "home" {
		t.Errorf("slug: %v", v)
	}
	if v, ok := e.ValueAt("blocks.0.type"); !ok || v != "text" {
		t.Errorf("blocks.0.type: %v", v)
	}
	if _, ok := e.ValueAt("slug.x"); ok {
		t.Error("slug.x")
	}
	if _, ok := e.ValueAt(""); ok {
		t.Error("empty path")
	}
}
