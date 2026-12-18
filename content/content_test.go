package content_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func blueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "post",
		Title:  "Post",
		Fields: []content.Field{
			{Handle: "title", Type: "text", Display: "Title", Instructions: "The headline.", Required: true, Config: map[string]any{"max_length": 10}},
			{Handle: "body", Type: "markdown"},
			{Handle: "notes", Type: "textarea"},
			{Handle: "featured", Type: "toggle"},
			{Handle: "category", Type: "select", Required: true, Config: map[string]any{"options": []any{"news", map[string]any{"value": "tips", "label": "Tips"}}}},
			{Handle: "tags", Type: "select", Config: map[string]any{"options": []string{"a", "b"}, "multiple": true, "max_items": 2}},
			{Handle: "day", Type: "date"},
			{Handle: "at", Type: "date", Config: map[string]any{"time": true}},
			{Handle: "count", Type: "integer", Config: map[string]any{"min": 0, "max": 10}},
			{Handle: "handle", Type: "slug"},
			{Handle: "related", Type: "entries", Config: map[string]any{"collection": "blog", "max_items": 2}},
			{Handle: "images", Type: "assets"},
		},
	}
}

func TestValidateNormalises(t *testing.T) {
	types := content.NewFieldTypes()
	id := content.NewID()
	_, err := blueprint().Validate(types, map[string]any{
		"title":    "Hello",
		"body":     "# Hi\r\n\r\nText\n\n",
		"notes":    "a\nb",
		"featured": false,
		"category": "tips",
		"tags":     []any{"a", "b"},
		"day":      "2024-02-29",
		"at":       "2024-02-29T10:00:00-05:00",
		"count":    json.Number("7"),
		"handle":   "hello-world",
		"related":  []string{id},
		"images":   []any{"a/b.jpg"},
		"nil":      nil,
	})
	if err == nil {
		t.Fatal("unknown key with nil value was accepted")
	}
	var verr *content.ValidationError
	if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "nil" || verr.Errors[0].Rule != "unknown" {
		t.Fatalf("got %v", err)
	}

	out, err := blueprint().Validate(types, map[string]any{
		"title":    "Hello",
		"body":     "# Hi\r\n\r\nText\n\n",
		"notes":    "a\nb",
		"featured": false,
		"category": "tips",
		"tags":     []any{"a", "b"},
		"day":      "2024-02-29",
		"at":       "2024-02-29T10:00:00-05:00",
		"count":    json.Number("7"),
		"handle":   "hello-world",
		"related":  []string{id},
		"images":   []any{"a/b.jpg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"title":    "Hello",
		"body":     "# Hi\n\nText",
		"notes":    "a\nb",
		"featured": false,
		"category": "tips",
		"tags":     []string{"a", "b"},
		"day":      time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC),
		"at":       time.Date(2024, 2, 29, 15, 0, 0, 0, time.UTC),
		"count":    int64(7),
		"handle":   "hello-world",
		"related":  []string{id},
		"images":   []string{"a/b.jpg"},
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("got  %#v\nwant %#v", out, want)
	}
	// Absent optional fields are fine; integers of any Go type normalise.
	out, err = blueprint().Validate(types, map[string]any{"title": "x", "category": "news", "count": uint8(3), "day": time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil || out["count"] != int64(3) || len(out) != 4 {
		t.Errorf("got %v, %v", out, err)
	}
	if _, err := blueprint().Validate(types, map[string]any{"title": "x", "category": "news", "count": 3.0}); err != nil {
		t.Errorf("integral float rejected: %v", err)
	}
}

func TestValidateErrors(t *testing.T) {
	types := content.NewFieldTypes()
	for _, tc := range []struct {
		field string
		value any
		rule  string
		hint  string
	}{
		{"title", 5, "type", "a single line of text"},
		{"title", "two\nlines", "single_line", "single line"},
		{"title", "far too long a title", "max_length", "at most 10 characters"},
		{"title", "", "required", "must not be empty"},
		{"body", true, "type", "Markdown"},
		{"featured", "true", "type", "true or false"},
		{"category", "other", "options", `"news", "tips"`},
		{"category", []any{"news"}, "type", `one of "news", "tips"`},
		{"tags", "a", "type", "a list"},
		{"tags", []any{"a", "c"}, "options", `item 1 ("c")`},
		{"tags", []any{"a", "a"}, "unique", "more than once"},
		{"tags", []any{"a", 1}, "type", "item 1"},
		{"day", "01/02/2024", "date", "YYYY-MM-DD"},
		{"day", "2024-01-02T10:00:00Z", "date", "without a time of day"},
		{"day", 20240102, "type", "written as a string"},
		{"at", "tomorrow", "date", "RFC 3339"},
		{"count", "7", "type", "not a string"},
		{"count", 7.5, "type", "whole number"},
		{"count", true, "type", "whole number"},
		{"count", 11, "max", "at most 10"},
		{"count", -1, "min", "at least 0"},
		{"handle", "Hello World", "slug", "my-first-post"},
		{"related", []any{"nope"}, "entry_id", "ULID"},
		{"related", []any{content.NewID(), content.NewID(), content.NewID()}, "max_items", "at most 2"},
		{"related", "01HZY3N7Q8V9W0X1Y2Z3A4B5C6", "type", "a list"},
		{"images", []any{"/abs.jpg"}, "path", "relative path"},
		{"images", []any{"../up.jpg"}, "path", "relative path"},
		{"images", []any{"a//b.jpg"}, "path", "relative path"},
	} {
		data := map[string]any{"title": "ok", "category": "news", tc.field: tc.value}
		_, err := blueprint().Validate(types, data)
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Errorf("%s=%#v: got %v, want a *ValidationError", tc.field, tc.value, err)
			continue
		}
		fe := verr.For(tc.field)
		if fe == nil || fe.Rule != tc.rule || !strings.Contains(fe.Message, tc.hint) || len(verr.Errors) != 1 {
			t.Errorf("%s=%#v: got %v, want one error with rule %s mentioning %q", tc.field, tc.value, err, tc.rule, tc.hint)
		}
	}
}

// Field errors carry their rule's particulars as Params, so an interface can
// word them without parsing the message.
func TestFieldErrorsCarryParams(t *testing.T) {
	types := content.NewFieldTypes()
	for _, tc := range []struct {
		field string
		value any
		want  map[string]any
	}{
		{"title", "far too long a title", map[string]any{"max": int64(10)}},
		{"count", 11, map[string]any{"max": int64(10)}},
		{"count", -1, map[string]any{"min": int64(0)}},
		{"category", "other", map[string]any{"options": []string{"news", "tips"}}},
		{"tags", []any{"a", "a"}, map[string]any{"item": 1}},
		{"day", "nope", map[string]any{"time": false}},
		{"title", "", nil},
	} {
		_, err := blueprint().Validate(types, map[string]any{"title": "ok", "category": "news", tc.field: tc.value})
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("%s: %v", tc.field, err)
		}
		if got := verr.For(tc.field).Params; fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s=%#v: params %#v, want %#v", tc.field, tc.value, got, tc.want)
		}
	}
}

func TestValidateListsEveryProblem(t *testing.T) {
	_, err := blueprint().Validate(content.NewFieldTypes(), map[string]any{
		"count":    "x",
		"zebra":    1,
		"apple":    2,
		"handle":   "Bad",
		"featured": 1,
	})
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Fatal(err)
	}
	var got []string
	for _, e := range verr.Errors {
		got = append(got, e.Field+":"+e.Rule)
	}
	want := "title:required featured:type category:required count:type handle:slug apple:unknown zebra:unknown"
	if strings.Join(got, " ") != want {
		t.Errorf("errors: %s\nwant:   %s", strings.Join(got, " "), want)
	}
	msg := err.Error()
	for _, s := range []string{"skriveri: ", `(blueprint "post")`, "7 problems", `zebra: is not a field of blueprint "post"; remove it or use one of: title, body,`, `category: is required: provide one of "news", "tips"`} {
		if !strings.Contains(msg, s) {
			t.Errorf("message %q lacks %q", msg, s)
		}
	}
}

func TestCustomFieldType(t *testing.T) {
	types := content.NewFieldTypes()
	types.Register(upperType{})
	bp := &content.Blueprint{Handle: "x", Fields: []content.Field{{Handle: "code", Type: "upper"}}}
	if err := bp.Check(types); err != nil {
		t.Fatal(err)
	}
	out, err := bp.Validate(types, map[string]any{"code": "abc"})
	if err != nil || out["code"] != "ABC" {
		t.Errorf("got %v, %v", out, err)
	}
	// A plain error from a custom type is wrapped with rule "invalid".
	_, err = bp.Validate(types, map[string]any{"code": 1})
	var verr *content.ValidationError
	if !errors.As(err, &verr) || verr.Errors[0].Rule != "invalid" {
		t.Errorf("got %v", err)
	}
	// Separate registries do not share types.
	if _, ok := content.NewFieldTypes().Get("upper"); ok {
		t.Errorf("registries share state")
	}
	_, err = bp.Validate(content.NewFieldTypes(), map[string]any{"code": "abc"})
	if !errors.As(err, &verr) || verr.Errors[0].Rule != "field_type" {
		t.Errorf("unregistered type: got %v", err)
	}
	if names := strings.Join(content.NewFieldTypes().Names(), ","); names != "assets,date,email,entries,form,grid,group,integer,markdown,replicator,select,slug,terms,text,textarea,toggle" {
		t.Errorf("built-ins: %s", names)
	}
}

type upperType struct{}

func (upperType) Name() string                        { return "upper" }
func (upperType) Describe(content.Field) string       { return "a string" }
func (upperType) Schema(content.Field) map[string]any { return map[string]any{"type": "string"} }
func (upperType) Normalize(_ content.Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, errors.New("not a string")
	}
	return strings.ToUpper(s), nil
}

func TestBlueprintCheck(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "Bad!", Fields: []content.Field{
		{Handle: "a", Type: "text"},
		{Handle: "a", Type: "text"},
		{Handle: "Bad", Type: "text"},
		{Handle: "date", Type: "date"},
		{Handle: "b"},
		{Handle: "c", Type: "nope"},
		{Handle: "d", Type: "select", Config: map[string]any{"options": []any{"x", "x"}}},
		{Handle: "e", Type: "integer", Config: map[string]any{"min": 5, "max": 1}},
		{Handle: "f", Type: "text", Config: map[string]any{"max_length": "ten"}},
		{Handle: "g", Type: "entries", Config: map[string]any{"collection": "Not Valid"}},
		{Handle: "h", Type: "date", Config: map[string]any{"time": "yes"}},
	}}
	err := bp.Check(types)
	var cerr *content.ConfigError
	if !errors.As(err, &cerr) {
		t.Fatal(err)
	}
	for _, want := range []string{
		`handle "Bad!" is invalid`,
		`field "a": handle is used more than once`,
		`field "Bad": handle "Bad" is invalid`,
		`field "date": "date" is a built-in entry attribute`,
		`field "b": type is required`,
		`field "c": unknown type "nope"; use one of assets, date,`,
		`field "d": config "options" lists "x" more than once`,
		`field "e": config "min" (5) must not be greater than "max" (1)`,
		`field "f": config "max_length" must be a positive whole number`,
		`field "g": config "collection" must be a collection handle`,
		`field "h": config "time" must be true or false`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if len(cerr.Problems) != 11 {
		t.Errorf("got %d problems, want 11: %v", len(cerr.Problems), cerr.Problems)
	}
	if err := blueprint().Check(types); err != nil {
		t.Errorf("valid blueprint: %v", err)
	}
}

func TestJSONSchema(t *testing.T) {
	s := blueprint().JSONSchema(content.NewFieldTypes())
	// The schema is plain JSON.
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["$schema"] != "https://json-schema.org/draft/2020-12/schema" || got["type"] != "object" || got["additionalProperties"] != false || got["title"] != "Post" {
		t.Errorf("schema header: %v", got)
	}
	if !reflect.DeepEqual(got["required"], []any{"title", "category"}) {
		t.Errorf("required = %v", got["required"])
	}
	props := got["properties"].(map[string]any)
	if len(props) != 12 {
		t.Errorf("%d properties, want 12", len(props))
	}
	check := func(field, want string) {
		t.Helper()
		b, _ := json.Marshal(props[field])
		if string(b) != want {
			t.Errorf("%s:\n got %s\nwant %s", field, b, want)
		}
	}
	check("title", `{"description":"The headline. Must be a single line of text of at most 10 characters.","maxLength":10,"minLength":1,"pattern":"^[^\\r\\n]*$","title":"Title","type":"string"}`)
	check("body", `{"contentMediaType":"text/markdown","description":"Must be a Markdown string.","type":"string"}`)
	check("featured", `{"description":"Must be true or false.","type":"boolean"}`)
	check("category", `{"description":"Must be one of \"news\", \"tips\".","enum":["news","tips"],"minLength":1,"type":"string"}`)
	check("tags", `{"description":"Must be a list of distinct values, each one of \"a\", \"b\".","items":{"enum":["a","b"],"type":"string"},"maxItems":2,"type":"array","uniqueItems":true}`)
	check("day", `{"description":"Must be a date in YYYY-MM-DD form, such as \"2024-05-01\".","format":"date","type":"string"}`)
	check("at", `{"description":"Must be a date and time in RFC 3339 form, such as \"2024-05-01T14:30:00Z\".","format":"date-time","type":"string"}`)
	check("count", `{"description":"Must be a whole number, such as 42, from 0 to 10.","maximum":10,"minimum":0,"type":"integer"}`)
	check("handle", `{"description":"Must be a slug of lowercase letters and digits separated by single hyphens, such as \"my-first-post\".","maxLength":200,"pattern":"^[a-z0-9]+(?:-[a-z0-9]+)*$","type":"string"}`)
	check("related", `{"description":"Must be a list of distinct entry IDs (26-character ULIDs such as \"01HZY3N7Q8V9W0X1Y2Z3A4B5C6\") from collection \"blog\".","items":{"pattern":"^[0-9A-HJKMNP-TV-Z]{26}$","type":"string"},"maxItems":2,"type":"array","uniqueItems":true}`)
	check("images", `{"description":"Must be a list of distinct asset paths relative to the assets directory, such as [\"images/cover.jpg\"].","items":{"minLength":1,"pattern":"^(?:(?:[^./\\\\][^/\\\\]*|\\.[^./\\\\][^/\\\\]*|\\.\\.[^/\\\\]+)/)*(?:[^./\\\\][^/\\\\]*|\\.[^./\\\\][^/\\\\]*|\\.\\.[^/\\\\]+)$","type":"string"},"type":"array","uniqueItems":true}`)

	empty := (&content.Blueprint{Handle: "e"}).JSONSchema(content.NewFieldTypes())
	if b, _ := json.Marshal(empty); string(b) != `{"$schema":"https://json-schema.org/draft/2020-12/schema","additionalProperties":false,"properties":{},"required":[],"type":"object"}` {
		t.Errorf("empty schema: %s", b)
	}
}

func TestBlueprintYAMLRoundTrip(t *testing.T) {
	// Config maps encode with their keys sorted at every level, so a
	// canonical file has them sorted.
	src := `title: Blog post
fields:
  - handle: title
    type: text
    display: Title
    instructions: The headline, in sentence case.
    required: true
    config:
      max_length: 100
  - handle: category
    type: select
    config:
      multiple: true
      options:
        - news
        - label: Tips and tricks
          value: tips
  - handle: content
    type: markdown
`
	bp, err := content.ParseBlueprint("blog", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if bp.Handle != "blog" || len(bp.Fields) != 3 || !bp.Fields[0].Required {
		t.Fatalf("parsed %+v", bp)
	}
	if err := bp.Check(content.NewFieldTypes()); err != nil {
		t.Fatal(err)
	}
	out, err := bp.EncodeYAML()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != src {
		t.Errorf("round trip:\n%s\nwant:\n%s", out, src)
	}
	// Built in Go, it encodes in the same field order.
	built := &content.Blueprint{Handle: "x", Fields: []content.Field{{Config: map[string]any{"b": 1, "a": 2}, Required: true, Type: "text", Handle: "t"}}}
	out, _ = built.EncodeYAML()
	if string(out) != "fields:\n  - handle: t\n    type: text\n    required: true\n    config:\n      a: 2\n      b: 1\n" {
		t.Errorf("encoded:\n%s", out)
	}
	if out, _ := (&content.Blueprint{Handle: "x"}).EncodeYAML(); string(out) != "{}\n" {
		t.Errorf("empty blueprint encodes as %q", out)
	}
	if bp, err := content.ParseBlueprint("x", []byte("{}\n")); err != nil || len(bp.Fields) != 0 {
		t.Errorf("empty blueprint parses as %v, %v", bp, err)
	}
	if _, err := content.ParseBlueprint("x", nil); err != nil {
		t.Errorf("empty file: %v", err)
	}
}

func TestCollectionYAMLRoundTrip(t *testing.T) {
	src := `title: Blog
blueprint: post
route: /blog/{slug}
dated: true
sort:
  - field: date
    dir: desc
  - field: title
`
	c, err := content.ParseCollection("blog", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := &content.Collection{Handle: "blog", Title: "Blog", Blueprint: "post", Route: "/blog/{slug}", Dated: true,
		Sort: []content.Order{{Field: "date", Dir: content.Desc}, {Field: "title"}}}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("parsed %+v", c)
	}
	out, err := c.EncodeYAML()
	if err != nil || string(out) != src {
		t.Errorf("round trip (%v):\n%s", err, out)
	}
	if c := (&content.Collection{Handle: "pages"}); c.BlueprintHandle() != "pages" {
		t.Errorf("default blueprint handle %q", c.BlueprintHandle())
	}
	q := c.Query()
	if q.Collection != "blog" || len(q.Orders) != 2 {
		t.Errorf("Query() = %+v", q)
	}
	q.Orders[0].Field = "changed"
	if c.Sort[0].Field != "date" {
		t.Errorf("Query() aliases the collection's sort")
	}
}

func TestConfigErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "news.yaml")
	os.WriteFile(path, []byte("title: News\nroute: news\nunknown_key: 1\n"), 0o644)
	_, err := content.LoadCollection(path)
	var cerr *content.ConfigError
	if !errors.As(err, &cerr) || cerr.File != path || cerr.Handle != "news" || cerr.Kind != "collection" || !strings.Contains(err.Error(), "unknown_key") {
		t.Errorf("unknown key: got %v", err)
	}
	os.WriteFile(path, []byte("title: News\nroute: news\n"), 0o644)
	_, err = content.LoadCollection(path)
	if !errors.As(err, &cerr) || !strings.Contains(err.Error(), `route "news" must start with "/"`) || !strings.Contains(err.Error(), path) {
		t.Errorf("bad route: got %v", err)
	}
	_, err = content.LoadCollection(filepath.Join(dir, "missing.yaml"))
	if !errors.As(err, &cerr) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: got %v", err)
	}
	bpPath := filepath.Join(dir, "Bad Name.yaml")
	os.WriteFile(bpPath, []byte("title: X\n"), 0o644)
	_, err = content.LoadBlueprint(bpPath)
	if !errors.As(err, &cerr) || !strings.Contains(err.Error(), `handle "Bad Name" is invalid`) || !strings.HasPrefix(err.Error(), "skriveri: blueprint") {
		t.Errorf("bad handle: got %v", err)
	}
	_, err = content.ParseBlueprint("x", []byte("fields:\n  - handle: a\n    type: text\n    colour: red\n"))
	if !errors.As(err, &cerr) || !strings.Contains(err.Error(), "colour") {
		t.Errorf("unknown field key: got %v", err)
	}

	// Save and load round trip through files.
	c := &content.Collection{Handle: "news", Title: "News", Dated: true}
	if err := content.SaveCollection(path, c); err != nil {
		t.Fatal(err)
	}
	if got, err := content.LoadCollection(path); err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("collection file round trip: %+v, %v", got, err)
	}
	b := &content.Blueprint{Handle: "news", Fields: []content.Field{{Handle: "title", Type: "text"}}}
	bpPath = filepath.Join(dir, "blueprints", "news.yaml")
	if err := content.SaveBlueprint(bpPath, b); err != nil {
		t.Fatal(err)
	}
	if got, err := content.LoadBlueprint(bpPath); err != nil || !reflect.DeepEqual(got, b) {
		t.Errorf("blueprint file round trip: %+v, %v", got, err)
	}
	if err := content.SaveCollection(path, &content.Collection{Handle: "Bad"}); !errors.As(err, &cerr) || cerr.File != path {
		t.Errorf("saving an invalid collection: %v", err)
	}
}

func TestHandlesAndIDs(t *testing.T) {
	for s, want := range map[string]bool{
		"blog": true, "blog_posts": true, "blog-posts": true, "2024": true, "a": true,
		"": false, "Blog": false, "_blog": false, "-blog": false, "blog posts": false, "blög": false,
		strings.Repeat("a", 64): true, strings.Repeat("a", 65): false,
	} {
		if content.ValidHandle(s) != want {
			t.Errorf("ValidHandle(%q) = %v", s, !want)
		}
	}
	for s, want := range map[string]bool{
		"hello": true, "hello-world": true, "2024-recap": true,
		"": false, "Hello": false, "hello_world": false, "hello--world": false, "-hello": false, "hello-": false,
	} {
		if content.ValidSlug(s) != want {
			t.Errorf("ValidSlug(%q) = %v", s, !want)
		}
	}
	a, b := content.NewID(), content.NewID()
	if !content.ValidID(a) || len(a) != 26 || a >= b {
		t.Errorf("NewID: %q then %q", a, b)
	}
	for _, bad := range []string{"", "x", strings.ToLower(a), a + "0"} {
		if content.ValidID(bad) {
			t.Errorf("ValidID(%q) = true", bad)
		}
	}
}

func TestEntryCheckAndClone(t *testing.T) {
	e := &content.Entry{ID: "bad", Collection: "Blog", Slug: "Hello", Status: "gone", Data: map[string]any{"slug": "x", "Bad": 1, "ok": 2}}
	err := e.Check()
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Fatal(err)
	}
	var got []string
	for _, fe := range verr.Errors {
		got = append(got, fe.Field+":"+fe.Rule)
	}
	if strings.Join(got, " ") != "collection:handle slug:slug status:status id:id Bad:handle slug:reserved" {
		t.Errorf("errors: %v", got)
	}
	if !strings.Contains(err.Error(), `skriveri: entry "bad" in collection "Blog" is invalid: 6 problems`) {
		t.Errorf("message: %v", err)
	}
	if err := (&content.Entry{Collection: "blog", Slug: "hello"}).Check(); err != nil {
		t.Errorf("valid entry: %v", err)
	}

	orig := &content.Entry{Slug: "x", Data: map[string]any{"list": []string{"a"}, "any": []any{"b", map[string]any{"k": "v"}}, "map": map[string]any{"k": []any{"v"}}}}
	c := orig.Clone()
	c.Data["list"].([]string)[0] = "changed"
	c.Data["any"].([]any)[1].(map[string]any)["k"] = "changed"
	c.Data["map"].(map[string]any)["k"].([]any)[0] = "changed"
	c.Slug = "y"
	if orig.Data["list"].([]string)[0] != "a" || orig.Data["any"].([]any)[1].(map[string]any)["k"] != "v" || orig.Data["map"].(map[string]any)["k"].([]any)[0] != "v" || orig.Slug != "x" {
		t.Errorf("Clone is shallow: %#v", orig)
	}
	if (*content.Entry)(nil).Clone() != nil {
		t.Errorf("nil clone")
	}
}

func TestEntryValue(t *testing.T) {
	e := &content.Entry{ID: "I", Slug: "s", Data: map[string]any{"a": 1, "n": nil}}
	for field, want := range map[string]any{"id": "I", "slug": "s", "status": "published", "a": 1} {
		if v, ok := e.Value(field); !ok || v != want {
			t.Errorf("Value(%q) = %v, %v", field, v, ok)
		}
	}
	for _, field := range []string{"date", "created_at", "updated_at", "n", "missing"} {
		if _, ok := e.Value(field); ok {
			t.Errorf("Value(%q) present", field)
		}
	}
}

func TestIsEmpty(t *testing.T) {
	// An empty map is empty since compound fields (decision 11): a group
	// whose fields are all empty is no value.
	for _, v := range []any{nil, "", []string{}, []any{}, []int64(nil), [0]string{}, map[string]any{}, map[string]any{"a": ""}, []any{map[string]any{}}, []map[string]any{{"a": nil}}} {
		if !content.IsEmpty(v) {
			t.Errorf("IsEmpty(%#v) = false, want true", v)
		}
	}
	for _, v := range []any{false, 0, int64(0), " ", []string{""}, []any{nil}, []any{""}, map[string]any{"a": false}, []any{map[string]any{"type": "text"}}} {
		if content.IsEmpty(v) {
			t.Errorf("IsEmpty(%#v) = true, want false", v)
		}
	}
}
