package flatfile_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// Terms of the reopening store reload the index before every read.
func (r *reopening) Terms() storage.TermRepository { return reloadingTerms{r.Store} }

type reloadingTerms struct{ s *flatfile.Store }

func (r reloadingTerms) Find(ctx context.Context, taxonomy, slug string) (*content.Term, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Terms().Find(ctx, taxonomy, slug)
}

func (r reloadingTerms) All(ctx context.Context, taxonomy string) ([]*content.Term, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Terms().All(ctx, taxonomy)
}

func (r reloadingTerms) Save(ctx context.Context, t *content.Term) error {
	return r.s.Terms().Save(ctx, t)
}

func (r reloadingTerms) Delete(ctx context.Context, taxonomy, slug string) error {
	return r.s.Terms().Delete(ctx, taxonomy, slug)
}

// compoundGolden is the file of an entry holding storagetest.CompoundData:
// nested keys in blueprint order (a set's type and enabled first), nested
// dates and numbers as at the top, block style, and strings that would
// read back as another kind quoted.
const compoundGolden = `---
id: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6
status: published
created_at: 2024-06-01T12:00:00Z
updated_at: 2024-06-01T12:00:00Z
title: The show
address:
  street: 123 Main Street
  city: Oslo
cast:
  - actor: Mark Hamill
    character: Luke Skywalker
  - actor: "yes"
    character: "123"
blocks:
  - type: text
    body: Let's talk about the show.
  - type: image
    photo:
      - night-manager.jpg
    caption: The Night Manager
  - type: signup
    enabled: false
    form: newsletter
  - type: event
    name: "2024-05-01"
    starts_on: 2024-05-01
    starts_at: 2024-05-01T16:30:00Z
    seats: 120
    free: false
    level: expert
    topics:
      - go
      - "yes"
      - "123"
    sessions:
      - title: Opening
        at: 2024-05-01T16:30:00Z
        minutes: 90
      - title: "null"
        at: 2024-05-02T10:00:00Z
        minutes: 45
  - type: event
    name: Later
    venue:
      name: Hall
      opened_on: 1999-12-31
---
`

// openStructured opens a store in dir with the "structured" collection.
func openStructured(t *testing.T, dir string, opts ...flatfile.Option) *flatfile.Store {
	t.Helper()
	s := open(t, dir, opts...)
	ctx := t.Context()
	if _, err := s.Collections().Find(ctx, "structured"); err == nil {
		return s
	}
	if err := s.Blueprints().Save(ctx, storagetest.CompoundBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := s.Collections().Save(ctx, &content.Collection{Handle: "structured", Blueprint: "structured"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCompoundFormat(t *testing.T) {
	dir := t.TempDir()
	s := openStructured(t, dir)
	path := filepath.Join(dir, "collections", "structured", "page.md")
	for _, data := range []map[string]any{storagetest.CompoundData(), content.CloneData(storagetest.CompoundData())} {
		e := &content.Entry{ID: idA, Collection: "structured", Slug: "page", Data: data}
		if err := s.Entries().Save(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		if got := read(t, path); got != compoundGolden {
			t.Fatalf("file content:\n%s\nwant:\n%s", got, compoundGolden)
		}
	}
	// A new store reads the canonical value back.
	again := openStructured(t, dir)
	got, err := again.Entries().Find(t.Context(), idA)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Data, storagetest.CompoundData()) {
		t.Errorf("read back:\n%#v\nwant:\n%#v", got.Data, storagetest.CompoundData())
	}
	if p := again.Problems(); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

// Text that YAML would read as another kind, at any depth, reads back as
// the same text, in fields the blueprint defines and in keys it does not.
func TestCompoundQuoting(t *testing.T) {
	dir := t.TempDir()
	s := openStructured(t, dir)
	tricky := []string{"yes", "no", "on", "null", "~", "123", "-1.5", "0x1F", "1e3", "true", "2024-05-01", "2024-05-01T10:00:00Z", " lead", "trail ", "a: b", "#c", "- a", "[x]", "{x}", "*ref", "&anchor", "!tag", "%", "@", "`", "line\nbreak", "quote's", `"double"`}
	var cast []any
	for _, v := range tricky {
		cast = append(cast, map[string]any{"actor": v, "character": v})
	}
	extra := map[string]any{}
	for _, k := range []string{"yes", "123", "null", "true", "2024-05-01", "a b", "1.5"} {
		extra[k] = k
	}
	data := map[string]any{
		"title":   "null",
		"address": map[string]any{"street": "123", "city": "yes"},
		"cast":    cast,
		"blocks":  []any{map[string]any{"type": "event", "name": "~", "topics": []string{"yes", "123"}}},
		"extra":   extra,
	}
	e := &content.Entry{ID: idA, Collection: "structured", Slug: "tricky", Data: data}
	if err := s.Entries().Save(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	got, err := openStructured(t, dir).Entries().Find(t.Context(), idA)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Data, data) {
		t.Errorf("read back:\n%#v\nwant:\n%#v\nfile:\n%s", got.Data, data, read(t, filepath.Join(dir, "collections", "structured", "tricky.md")))
	}
}

// A hand-written file with nested keys out of order is read in canonical
// form, and a save that changes nothing leaves it as it is. Given an ID
// and timestamps on load, it is written in canonical form once.
func TestCompoundHandWrittenFile(t *testing.T) {
	dir := t.TempDir()
	openStructured(t, dir)
	path := filepath.Join(dir, "collections", "structured", "page.md")
	hand := "---\nid: " + idA + "\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\n" + storagetest.CompoundDataYAML + "---\n"
	write(t, path, hand)
	s := openStructured(t, dir)
	want := storagetest.CompoundData()
	want["seo"], want["hours"] = map[string]any{}, []any{}
	got, err := s.Entries().Find(t.Context(), idA)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Data, want) {
		t.Fatalf("read:\n%#v\nwant:\n%#v", got.Data, want)
	}
	updated := got.UpdatedAt
	if err := s.Entries().Save(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != hand || !got.UpdatedAt.Equal(updated) {
		t.Errorf("an unchanged save rewrote the hand-written file (UpdatedAt %v, was %v):\n%s", got.UpdatedAt, updated, read(t, path))
	}

	// Without timestamps, the store writes them, and the file in canonical
	// form.
	write(t, path, "---\nid: "+idA+"\n"+storagetest.CompoundDataYAML+"---\n")
	stamp := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	s = openStructured(t, dir)
	canonical := strings.TrimSuffix(compoundGolden, "---\n") + "seo: {}\nhours: []\n---\n"
	if got := read(t, path); got != canonical {
		t.Errorf("after the backfill:\n%s\nwant:\n%s", got, canonical)
	}
	got, err = s.Entries().Find(t.Context(), idA)
	if err != nil || !reflect.DeepEqual(got.Data, want) {
		t.Fatalf("after the backfill: %v\n%#v", err, got)
	}
	if err := s.Entries().Save(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != canonical {
		t.Errorf("an unchanged save rewrote the canonical file")
	}
}

// Values that break the blueprint are loaded as written, and reported as
// problems that name each failing value's path.
func TestCompoundProblems(t *testing.T) {
	dir := t.TempDir()
	openStructured(t, dir)
	path := filepath.Join(dir, "collections", "structured", "bad.md")
	write(t, path, `---
id: `+idA+`
created_at: 2024-06-01T12:00:00Z
updated_at: 2024-06-01T12:00:00Z
title: Bad
address: Oslo
blocks:
  - type: video
  - type: event
    seats: many
    sessions: [{at: not a date}]
cast:
  - {actor: A, 1: one, true: yes}
---
`)
	s := openStructured(t, dir)
	got, err := s.Entries().Find(t.Context(), idA)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"title":   "Bad",
		"address": "Oslo",
		"blocks": []any{
			map[string]any{"type": "video"},
			map[string]any{"type": "event", "seats": "many", "sessions": []any{map[string]any{"at": "not a date"}}},
		},
		"cast": []any{map[string]any{"actor": "A", "1": "one", "true": "yes"}},
	}
	if !reflect.DeepEqual(got.Data, want) {
		t.Errorf("read:\n%#v\nwant:\n%#v", got.Data, want)
	}
	wantProblems(t, s, "bad.md", `field "address": must be an object`)
	// A set of a type the blueprint lacks (blocks.0) is no file problem:
	// the entry is saveable and Problems of the CMS warns about it.
	for _, p := range s.Problems() {
		if strings.Contains(p.Err.Error(), "blocks.0") {
			t.Errorf("a set of an unknown type is reported as a file problem: %v", p.Err)
		}
	}
	wantProblems(t, s, "bad.md", `field "blocks.1.seats": must be a whole number`)
	wantProblems(t, s, "bad.md", `field "blocks.1.sessions.0.at": must be a date and time`)
	wantProblems(t, s, "bad.md", `field "cast.0.1": is not a field of this row`)
	// Saved as read, then read again: the same.
	if err := s.Entries().Save(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	again, err := s.Entries().Find(t.Context(), idA)
	if err != nil || !reflect.DeepEqual(again.Data, want) {
		t.Errorf("after a save: %v\n%#v", err, again)
	}
}

// postalType is an application's own compound type: a group whose plain
// Normalize refuses to work without the registry, so a driver that does
// not normalise through the registry fails.
type postalType struct{}

func (postalType) Name() string { return "postal" }
func (postalType) Describe(f content.Field) string {
	return content.DescribeCompound(content.ShapeGroup, f)
}
func (postalType) Normalize(content.Field, any) (any, error) {
	return nil, errors.New("postal: normalise through the registry")
}
func (postalType) Schema(content.Field) map[string]any { return map[string]any{} }
func (postalType) Shape() content.CompoundShape        { return content.ShapeGroup }
func (postalType) NormalizeWith(types *content.FieldTypes, f content.Field, v any) (any, error) {
	return content.NormalizeCompound(types, content.ShapeGroup, f, v)
}
func (postalType) SchemaWith(types *content.FieldTypes, f content.Field) map[string]any {
	return content.CompoundSchema(types, content.ShapeGroup, f)
}

// An application's own compound type is normalised and written through
// the registry: nested dates come back as times, keys in blueprint order,
// for entries, global set values, and terms.
func TestCompoundApplicationType(t *testing.T) {
	types := content.NewFieldTypes()
	types.Register(postalType{})
	dir := t.TempDir()
	s := open(t, dir, flatfile.WithFieldTypes(types))
	ctx := t.Context()
	bp := &content.Blueprint{Handle: "office", Fields: []content.Field{
		{Handle: "post", Type: "postal", Fields: []content.Field{{Handle: "zip", Type: "text"}, {Handle: "since", Type: "date"}, {Handle: "box", Type: "integer"}}},
	}}
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		t.Fatal(err)
	}
	if err := s.Collections().Save(ctx, &content.Collection{Handle: "offices", Blueprint: "office"}); err != nil {
		t.Fatal(err)
	}
	if err := s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "office", Blueprint: "office"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "offices", Blueprint: "office"}); err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"post": map[string]any{"box": 7, "since": time.Date(2024, 5, 1, 2, 0, 0, 0, time.FixedZone("CEST", 7200)), "zip": "0150"}}
	want := map[string]any{"post": map[string]any{"box": int64(7), "since": time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "zip": "0150"}}
	e := &content.Entry{ID: idA, Collection: "offices", Slug: "oslo", Data: data}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := s.Globals().Save(ctx, &content.GlobalValues{Handle: "office", Data: data}); err != nil {
		t.Fatal(err)
	}
	if err := s.Terms().Save(ctx, &content.Term{Taxonomy: "offices", Slug: "oslo", Data: data}); err != nil {
		t.Fatal(err)
	}
	again := open(t, dir, flatfile.WithFieldTypes(types))
	got, err := again.Entries().Find(ctx, idA)
	if err != nil || !reflect.DeepEqual(got.Data, want) {
		t.Errorf("entry: %v\n%#v", err, got)
	}
	g, err := again.Globals().Find(ctx, "office")
	if err != nil || !reflect.DeepEqual(g.Data, want) {
		t.Errorf("global values: %v\n%#v", err, g)
	}
	term, err := again.Terms().Find(ctx, "offices", "oslo")
	if err != nil || !reflect.DeepEqual(term.Data, want) {
		t.Errorf("term: %v\n%#v", err, term)
	}
	if file := read(t, filepath.Join(dir, "collections", "offices", "oslo.md")); !strings.Contains(file, "post:\n  zip: \"0150\"\n  since: 2024-05-01\n  box: 7\n") {
		t.Errorf("entry file:\n%s", file)
	}
	if p := again.Problems(); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

// The values file of a global set and a term's file hold compound values
// in the same canonical form as an entry's.
func TestCompoundGlobalsAndTermFiles(t *testing.T) {
	dir := t.TempDir()
	s := openStructured(t, dir)
	ctx := t.Context()
	if err := s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "page", Blueprint: "structured"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Globals().Save(ctx, &content.GlobalValues{Handle: "page", Data: storagetest.CompoundData()}); err != nil {
		t.Fatal(err)
	}
	_, entryFront, _ := strings.Cut(compoundGolden, "title: The show\n")
	entryFront = "title: The show\n" + strings.TrimSuffix(entryFront, "---\n")
	if got := read(t, filepath.Join(dir, "globals", "page", "values.yaml")); got != entryFront {
		t.Errorf("values file:\n%s\nwant:\n%s", got, entryFront)
	}
	bp := storagetest.CompoundBlueprint()
	bp.Handle, bp.Fields = "venue", bp.Fields[1:]
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		t.Fatal(err)
	}
	if err := s.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "venues", Blueprint: "venue"}); err != nil {
		t.Fatal(err)
	}
	data := storagetest.CompoundData()
	delete(data, "title")
	if err := s.Terms().Save(ctx, &content.Term{Taxonomy: "venues", Slug: "hall", Title: "Hall", Data: data}); err != nil {
		t.Fatal(err)
	}
	termFile := read(t, filepath.Join(dir, "taxonomies", "venues", "hall.md"))
	if want := strings.TrimPrefix(entryFront, "title: The show\n"); !strings.HasSuffix(termFile, "updated_at: 2024-06-01T12:00:00Z\n"+want+"---\n") {
		t.Errorf("term file:\n%s\nwant it to end with:\n%s", termFile, want)
	}
}

// A set whose type the blueprint no longer has, written from its values
// (the file holds no lines it was read from), has its keys in a fixed
// order, whatever order the map had: type, enabled, then the rest sorted,
// at every depth, so a Git diff of it is stable. Once the file holds it,
// saving it again writes those lines as they are (see
// TestKeptSetLinesSurviveASave).
func TestCompoundKeptSetKeyOrder(t *testing.T) {
	dir := t.TempDir()
	s := openStructured(t, dir)
	path := filepath.Join(dir, "collections", "structured", "kept.md")
	want := `blocks:
  - type: text
    body: Before
  - type: video
    enabled: false
    alpha:
      a: x
      b: 2
    url: https://example.com/v
    zeta:
      - 1
      - two
`
	for range 5 {
		data := map[string]any{"title": "Kept", "blocks": []any{
			map[string]any{"type": "text", "body": "Before"},
			map[string]any{"zeta": []any{int64(1), "two"}, "url": "https://example.com/v", "enabled": false, "alpha": map[string]any{"b": int64(2), "a": "x"}, "type": "video"},
		}}
		e := &content.Entry{ID: idA, Collection: "structured", Slug: "kept", Data: data}
		if err := s.Entries().Save(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		if got := read(t, path); !strings.Contains(got, want) {
			t.Fatalf("file content:\n%s\nwant it to contain:\n%s", got, want)
		}
	}
}
