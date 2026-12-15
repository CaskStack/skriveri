package content_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestResolveBlueprintImports(t *testing.T) {
	source, err := content.ParseBlueprint("page", []byte("title: Page\nimports: [seo, author]\nfields: [{handle: title, type: text}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := source.EncodeYAML()
	if err != nil {
		t.Fatal(err)
	}
	again, err := content.ParseBlueprint("page", data)
	if err != nil || !reflect.DeepEqual(source, again) {
		t.Fatalf("round trip %s: %v", data, err)
	}
	sets := map[string]*content.Blueprint{
		"seo":    {Handle: "seo", Fields: []content.Field{{Handle: "meta", Type: "group", Fields: []content.Field{{Handle: "summary", Type: "text", Config: map[string]any{"max_length": 80}}}}}},
		"author": {Handle: "author", Fields: []content.Field{{Handle: "author", Type: "text"}}},
	}
	got, err := content.ResolveBlueprint(source, sets)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Imports) != 0 || len(got.Fields) != 3 || got.Fields[0].Handle != "meta" || got.Fields[1].Handle != "author" || got.Fields[2].Handle != "title" {
		t.Fatalf("wrong expansion: %#v", got)
	}
	got.Fields[0].Fields[0].Config["max_length"] = 200
	got.Fields[2].Handle = "edited"
	source.Clone().Imports[0] = "edited"
	if source.Imports[0] != "seo" || source.Fields[0].Handle != "title" || sets["seo"].Fields[0].Fields[0].Config["max_length"] != 80 {
		t.Fatal("a copy changed a source")
	}
	for _, imports := range [][]string{{"missing"}, {"../bad"}, {"seo", "seo"}, {"author", "seo", "author"}} {
		source.Imports = imports
		var invalid *content.ConfigError
		if _, err := content.ResolveBlueprint(source, sets); !errors.As(err, &invalid) {
			t.Errorf("imports %v: %v", imports, err)
		}
	}
}
