package content_test

import (
	"reflect"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestPathHelpers(t *testing.T) {
	for _, c := range []struct {
		segs []string
		want string
	}{
		{nil, ""},
		{[]string{"title"}, "title"},
		{[]string{"", "title"}, "title"},
		{[]string{"blocks", "2", "caption"}, "blocks.2.caption"},
		{[]string{"blocks", "", "caption", ""}, "blocks.caption"},
	} {
		if got := content.JoinPath(c.segs...); got != c.want {
			t.Errorf("JoinPath(%q) = %q, want %q", c.segs, got, c.want)
		}
	}
	if got := content.SplitPath("blocks.2.caption"); !reflect.DeepEqual(got, []string{"blocks", "2", "caption"}) {
		t.Errorf("SplitPath = %q", got)
	}
	if got := content.SplitPath(""); got != nil {
		t.Errorf("SplitPath(\"\") = %q", got)
	}
	for path, want := range map[string][3]string{
		"title":            {"title", "", "title"},
		"blocks.2.caption": {"blocks", "blocks.2", "caption"},
		"address.city":     {"address", "address", "city"},
	} {
		if got := [3]string{content.PathHandle(path), content.PathParent(path), content.PathBase(path)}; got != want {
			t.Errorf("%q: handle, parent, base = %q, want %q", path, got, want)
		}
	}
	for seg, want := range map[string]int{"0": 0, "2": 2, "499": 499} {
		if got, ok := content.PathIndex(seg); !ok || got != want {
			t.Errorf("PathIndex(%q) = %d, %v", seg, got, ok)
		}
	}
	for _, seg := range []string{"", "01", "-1", "a", "1a", "9999999999"} {
		if _, ok := content.PathIndex(seg); ok {
			t.Errorf("PathIndex(%q) is an index", seg)
		}
	}
}

func TestDefinitionPath(t *testing.T) {
	types := content.NewFieldTypes()
	bp := pageBlueprint(t)
	data := pageData(t)
	for valuePath, want := range map[string]string{
		"title":            "title",
		"address":          "address",
		"address.city":     "address.city",
		"cast":             "cast",
		"cast.0":           "cast",
		"cast.0.actor":     "cast.actor",
		"cast.7.actor":     "cast.actor", // past the end: the grid's definition is still known
		"blocks.0":         "blocks.text",
		"blocks.0.body":    "blocks.text.body",
		"blocks.1.caption": "blocks.image.caption",
		"blocks.2.form":    "blocks.signup.form",
	} {
		got, ok := content.DefinitionPath(types, bp.Fields, data, valuePath)
		if !ok || got != want {
			t.Errorf("DefinitionPath(%q) = %q, %v; want %q", valuePath, got, ok, want)
		}
		// Without a registry, the value's kind tells a grid from a group.
		if got, ok := content.DefinitionPath(nil, bp.Fields, data, valuePath); !ok || got != want {
			t.Errorf("DefinitionPath(nil, %q) = %q, %v; want %q", valuePath, got, ok, want)
		}
		_, isSet := bp.SetAt(want)
		if _, ok := bp.FieldAt(want); !ok && !isSet {
			t.Errorf("FieldAt(%q) found nothing", want)
		}
	}
	for _, valuePath := range []string{"", "nope", "title.x", "address.nope", "cast.x", "cast.0.nope", "blocks.9", "blocks.9.body", "blocks.0.caption", "blocks.x"} {
		if got, ok := content.DefinitionPath(types, bp.Fields, data, valuePath); ok {
			t.Errorf("DefinitionPath(%q) = %q, want none", valuePath, got)
		}
	}
}

func TestFieldAt(t *testing.T) {
	bp := pageBlueprint(t)
	for path, want := range map[string]string{
		"title":                "text",
		"address.city":         "text",
		"cast.actor":           "text",
		"blocks":               "replicator",
		"blocks.image.photo":   "assets",
		"blocks.signup.form":   "form",
		"blocks.text.body":     "markdown",
		"address":              "group",
		"cast":                 "grid",
		"blocks.image.caption": "text",
	} {
		f, ok := bp.FieldAt(path)
		if !ok || f.Type != want {
			t.Errorf("FieldAt(%q) = %v, %v; want type %q", path, f.Type, ok, want)
		}
	}
	for _, path := range []string{"", "nope", "blocks.image", "blocks.nope.photo", "address.city.x", "cast.0.actor", "title.x"} {
		if f, ok := bp.FieldAt(path); ok {
			t.Errorf("FieldAt(%q) = %v, want none", path, f)
		}
	}
	if s, ok := bp.SetAt("blocks.image"); !ok || s.Display != "Image" {
		t.Errorf("SetAt = %v, %v", s, ok)
	}
	for _, path := range []string{"blocks", "blocks.nope", "address.city", "image"} {
		if _, ok := bp.SetAt(path); ok {
			t.Errorf("SetAt(%q) found a set", path)
		}
	}
}
