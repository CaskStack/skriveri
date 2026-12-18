package content_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func termsField(config map[string]any) content.Field {
	return content.Field{Handle: "tags", Type: content.TermsFieldType, Config: config}
}

func TestTermsFieldNormalize(t *testing.T) {
	types := content.NewFieldTypes()
	ft, ok := types.Get("terms")
	if !ok {
		t.Fatal("the terms field type is not registered")
	}
	f := termsField(map[string]any{"taxonomy": "tags"})
	for _, tc := range []struct {
		in   any
		want []string
	}{
		{[]string{"go", "laravel-go"}, []string{"go", "laravel-go"}},
		{[]any{"Laravel Go", "go", "GO", "Go!"}, []string{"laravel-go", "go"}},
		{"Øl & Brød", []string{"ol-brod"}},
		{[]string{}, []string{}},
	} {
		got, err := ft.Normalize(f, tc.in)
		if err != nil {
			t.Errorf("Normalize(%#v): %v", tc.in, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Normalize(%#v) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   any
		rule string
	}{
		{42, "type"},
		{[]any{"go", 7}, "type"},
		{[]string{"go", "!!!"}, "term"},
	} {
		_, err := ft.Normalize(f, tc.in)
		var fe *content.FieldError
		if !errors.As(err, &fe) || fe.Rule != tc.rule {
			t.Errorf("Normalize(%#v) = %v, want a field error with rule %q", tc.in, err, tc.rule)
		}
	}
	limited := termsField(map[string]any{"taxonomy": "tags", "max_items": 2})
	if _, err := ft.Normalize(limited, []string{"a", "b", "c"}); err == nil || !strings.Contains(err.Error(), "at most 2") {
		t.Errorf("three terms with max_items 2: %v", err)
	}
	if got, err := ft.Normalize(limited, []string{"a", "A", "b"}); err != nil || len(got.([]string)) != 2 {
		t.Errorf("duplicates count once against max_items: %v, %v", got, err)
	}
}

func TestTermsFieldSchemaAndConfig(t *testing.T) {
	ft, _ := content.NewFieldTypes().Get("terms")
	f := termsField(map[string]any{"taxonomy": "tags", "max_items": 3})
	s := ft.Schema(f)
	items, _ := s["items"].(map[string]any)
	if s["type"] != "array" || items["type"] != "string" || items["pattern"] != nil || s["uniqueItems"] != true || s["maxItems"] != int64(3) {
		t.Errorf("Schema = %#v", s)
	}
	d := ft.Describe(f)
	for _, want := range []string{`taxonomy "tags"`, "at most 3", "becomes a slug", "list_terms"} {
		if !strings.Contains(d, want) {
			t.Errorf("Describe = %q, want it to mention %q", d, want)
		}
	}
	for _, tc := range []struct {
		config map[string]any
		ok     bool
	}{
		{map[string]any{"taxonomy": "tags"}, true},
		{map[string]any{"taxonomy": "tags", "max_items": 1}, true},
		{nil, false},
		{map[string]any{"taxonomy": "Bad Tags"}, false},
		{map[string]any{"taxonomy": 3}, false},
		{map[string]any{"taxonomy": "tags", "max_items": 0}, false},
	} {
		err := ft.(content.ConfigChecker).CheckConfig(termsField(tc.config))
		if (err == nil) != tc.ok {
			t.Errorf("CheckConfig(%v) = %v, want ok %v", tc.config, err, tc.ok)
		}
	}
	bp := &content.Blueprint{Handle: "post", Fields: []content.Field{termsField(nil)}}
	if err := bp.Check(content.NewFieldTypes()); err == nil || !strings.Contains(err.Error(), "taxonomy") {
		t.Errorf("a blueprint with a terms field without a taxonomy: %v", err)
	}
}

func TestSlugifyAndTermTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Hello, World!":            "hello-world",
		"laravel-go":               "laravel-go",
		"  Æble--Grød  ":           "aeble-grod",
		"Straße":                   "strasse",
		"!!!":                      "",
		strings.Repeat("ab ", 100): strings.TrimSuffix(strings.Repeat("ab-", 67), "-"),
	} {
		if got := content.Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"laravel-go": "Laravel Go", "go": "Go", "web-3": "Web 3"} {
		if got := content.TermTitle(in); got != want {
			t.Errorf("TermTitle(%q) = %q, want %q", in, got, want)
		}
	}
	term := &content.Term{Slug: "laravel-go"}
	if term.DisplayTitle() != "Laravel Go" {
		t.Errorf("DisplayTitle without a title = %q", term.DisplayTitle())
	}
	term.Title = "Laravel Go!"
	if term.DisplayTitle() != "Laravel Go!" {
		t.Errorf("DisplayTitle = %q", term.DisplayTitle())
	}
}

func TestTaxonomyDefinition(t *testing.T) {
	tax, err := content.ParseTaxonomy("tags", []byte("title: Tags\nroute: /tags/{slug}\nblueprint: tag\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (&content.Taxonomy{Handle: "tags", Title: "Tags", Route: "/tags/{slug}", Blueprint: "tag"}); !reflect.DeepEqual(tax, want) {
		t.Errorf("ParseTaxonomy = %+v, want %+v", tax, want)
	}
	out, err := tax.EncodeYAML()
	if err != nil || string(out) != "title: Tags\nroute: /tags/{slug}\nblueprint: tag\n" {
		t.Errorf("EncodeYAML = %q, %v", out, err)
	}
	var cerr *content.ConfigError
	for _, bad := range []string{"title: Tags\nunknown: 1\n", "route: tags\n", "blueprint: Not Valid\n"} {
		if _, err := content.ParseTaxonomy("tags", []byte(bad)); !errors.As(err, &cerr) || cerr.Kind != "taxonomy" {
			t.Errorf("ParseTaxonomy(%q) = %v, want a taxonomy *content.ConfigError", bad, err)
		}
	}
	if got := (&content.Taxonomy{Handle: "blog_tags"}).TaxonomyTitle(); got != "Blog Tags" {
		t.Errorf("TaxonomyTitle without a title = %q", got)
	}
	path := filepath.Join(t.TempDir(), "tags.yaml")
	if err := content.SaveTaxonomy(path, tax); err != nil {
		t.Fatal(err)
	}
	loaded, err := content.LoadTaxonomy(path)
	if err != nil || !reflect.DeepEqual(loaded, tax) {
		t.Errorf("LoadTaxonomy = %+v, %v; want %+v", loaded, err, tax)
	}
}

func TestTermCheck(t *testing.T) {
	ok := &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go", Data: map[string]any{"summary": "x"}}
	if err := ok.Check(); err != nil {
		t.Errorf("Check(valid) = %v", err)
	}
	for _, tc := range []struct {
		term  *content.Term
		field string
	}{
		{&content.Term{Taxonomy: "Tags", Slug: "go"}, "taxonomy"},
		{&content.Term{Taxonomy: "tags", Slug: "Go"}, "slug"},
		{&content.Term{Taxonomy: "tags", Slug: "go", Title: "a\nb"}, "title"},
		{&content.Term{Taxonomy: "tags", Slug: "go", Title: "a\x00b"}, "title"},
		{&content.Term{Taxonomy: "tags", Slug: "go", Title: strings.Repeat("x", 201)}, "title"},
		{&content.Term{Taxonomy: "tags", Slug: "go", Data: map[string]any{"slug": "x"}}, "slug"},
		{&content.Term{Taxonomy: "tags", Slug: "go", Data: map[string]any{"Bad Key": "x"}}, "Bad Key"},
	} {
		err := tc.term.Check()
		var verr *content.ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) == 0 || verr.Errors[0].Field != tc.field {
			t.Errorf("Check(%+v) = %v, want an error on %q", tc.term, err, tc.field)
			continue
		}
		if verr.Taxonomy != "tags" && tc.field != "taxonomy" {
			t.Errorf("the error does not name the taxonomy: %+v", verr)
		}
		if !strings.Contains(err.Error(), "skriveri:") {
			t.Errorf("error %q lacks the skriveri: prefix", err)
		}
	}
}

func TestTermCheckRefusesANulCharacterInTheTitle(t *testing.T) {
	err := (&content.Term{Taxonomy: "tags", Slug: "go", Title: "a\x00b"}).Check()
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("Check = %v, want a *content.ValidationError", err)
	}
	if fe := verr.For(content.TermAttrTitle); fe == nil || fe.Rule != "nul_character" {
		t.Fatalf("errors = %v, want nul_character on the title", verr.Errors)
	}
}

func TestCountItems(t *testing.T) {
	entries := []*content.Entry{
		{Data: map[string]any{"tags": []string{"go", "go", "cms"}}},
		{Data: map[string]any{"tags": []any{"go", 3, true}}},
		{Data: map[string]any{"tags": "go"}},
		{Data: map[string]any{}},
	}
	want := map[string]int{"go": 2, "cms": 1}
	if got := content.CountItems(entries, "tags"); !reflect.DeepEqual(got, want) {
		t.Errorf("CountItems = %v, want %v", got, want)
	}
}
