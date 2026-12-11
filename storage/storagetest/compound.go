package storagetest

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
)

// The contract for compound values (group, grid, and replicator fields):
// both drivers store them and return them identically, in canonical form,
// for entries, global set values, and terms.

// CompoundBlueprintYAML is the blueprint of the suite's "structured"
// collection, as a file holds it: the structured content plan's example
// page (an address group, a cast grid, and a replicator of blocks), with
// an "event" set whose fields are of every kind a leaf can be (text, a
// date, a date with a time, an integer, a toggle, selects, and a group and
// a grid nested in the set), and a group and a grid left empty.
const CompoundBlueprintYAML = `title: Page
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
      - handle: event
        display: Event
        fields:
          - {handle: name, type: text}
          - {handle: starts_on, type: date}
          - {handle: starts_at, type: date, config: {time: true}}
          - {handle: seats, type: integer}
          - {handle: free, type: toggle}
          - {handle: level, type: select, config: {options: [beginner, expert]}}
          - {handle: topics, type: select, config: {options: [go, cms, "yes", "123"], multiple: true}}
          - handle: venue
            type: group
            fields:
              - {handle: name, type: text}
              - {handle: opened_on, type: date}
          - handle: sessions
            type: grid
            fields:
              - {handle: title, type: text}
              - {handle: at, type: date, config: {time: true}}
              - {handle: minutes, type: integer}
  - handle: seo
    type: group
    fields:
      - {handle: title, type: text}
      - {handle: noindex, type: toggle}
  - handle: hours
    type: grid
    fields:
      - {handle: day, type: text}
      - {handle: opens, type: text}
`

// CompoundDataYAML is an entry of the "structured" collection as a person
// might write its front matter: keys in another order than the
// blueprint's, flow and block style mixed, dates in other zones, strings
// that look like other kinds, an enabled set marked so, and empty groups
// and grids at the top and inside a set. [CompoundData] is its canonical
// form.
const CompoundDataYAML = `title: The show
blocks:
  - type: text
    body: |
      Let's talk about the show.
  - caption: The Night Manager
    enabled: true
    type: image
    photo: [night-manager.jpg]
  - type: signup
    enabled: false
    form: newsletter
  - type: event
    sessions:
      - {title: Opening, at: 2024-05-01T18:30:00+02:00, minutes: 90}
      - {minutes: 45, title: "null", at: 2024-05-02T10:00:00Z}
    venue: {}
    topics: [go, "yes", "123"]
    level: expert
    free: false
    seats: 120
    starts_at: 2024-05-01T16:30:00Z
    starts_on: 2024-05-01
    name: "2024-05-01"
  - {type: event, name: Later, sessions: [], venue: {opened_on: 1999-12-31, name: Hall}}
cast:
  - character: Luke Skywalker
    actor: Mark Hamill
  - actor: "yes"
    character: "123"
address:
  city: Oslo
  street: 123 Main Street
seo: {}
hours: []
`

// CompoundBlueprint returns the blueprint of the suite's "structured"
// collection, parsed from [CompoundBlueprintYAML], with the handle
// "structured".
func CompoundBlueprint() *content.Blueprint {
	bp, err := content.ParseBlueprint("structured", []byte(CompoundBlueprintYAML))
	if err != nil {
		panic(err)
	}
	return bp
}

// CompoundData returns the canonical form of [CompoundDataYAML]: what
// [content.Blueprint.Validate] makes of it with [CompoundBlueprint], and
// what both drivers must return after storing it.
func CompoundData() map[string]any {
	at := func(m time.Month, d, h, min int) time.Time { return time.Date(2024, m, d, h, min, 0, 0, time.UTC) }
	return map[string]any{
		"title":   "The show",
		"address": map[string]any{"street": "123 Main Street", "city": "Oslo"},
		"cast": []any{
			map[string]any{"actor": "Mark Hamill", "character": "Luke Skywalker"},
			map[string]any{"actor": "yes", "character": "123"},
		},
		"blocks": []any{
			map[string]any{"type": "text", "body": "Let's talk about the show."},
			map[string]any{"type": "image", "photo": []string{"night-manager.jpg"}, "caption": "The Night Manager"},
			map[string]any{"type": "signup", "enabled": false, "form": "newsletter"},
			map[string]any{
				"type": "event", "name": "2024-05-01",
				"starts_on": at(5, 1, 0, 0), "starts_at": at(5, 1, 16, 30),
				"seats": int64(120), "free": false, "level": "expert",
				"topics": []string{"go", "yes", "123"},
				"sessions": []any{
					map[string]any{"title": "Opening", "at": at(5, 1, 16, 30), "minutes": int64(90)},
					map[string]any{"title": "null", "at": at(5, 2, 10, 0), "minutes": int64(45)},
				},
			},
			map[string]any{"type": "event", "name": "Later", "venue": map[string]any{"name": "Hall", "opened_on": time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)}},
		},
	}
}

// compoundInputs returns CompoundData as a Go caller or a driver might
// hand it in: lists of objects as []map[string]any, numbers as int,
// float64, and json.Number, dates as strings and as times in other zones,
// lists of strings as []any. Normalising it gives CompoundData.
func compoundInputs() map[string]any {
	oslo := time.FixedZone("CEST", 2*3600)
	return map[string]any{
		"title":   "The show",
		"address": map[string]any{"street": "123 Main Street", "city": "Oslo"},
		"cast": []map[string]any{
			{"actor": "Mark Hamill", "character": "Luke Skywalker"},
			{"actor": "yes", "character": "123"},
		},
		"blocks": []any{
			map[string]any{"type": "text", "body": "Let's talk about the show.\r\n"},
			map[string]any{"type": "image", "photo": []any{"night-manager.jpg"}, "caption": "The Night Manager", "enabled": true},
			map[string]any{"type": "signup", "enabled": false, "form": "newsletter"},
			map[string]any{
				"type": "event", "name": "2024-05-01",
				"starts_on": "2024-05-01", "starts_at": time.Date(2024, 5, 1, 18, 30, 0, 0, oslo),
				"seats": 120, "free": false, "level": "expert",
				"topics": []any{"go", "yes", "123"},
				"sessions": []map[string]any{
					{"title": "Opening", "at": "2024-05-01T18:30:00+02:00", "minutes": json.Number("90")},
					{"title": "null", "at": time.Date(2024, 5, 2, 12, 0, 0, 0, oslo), "minutes": 45.0},
				},
			},
			map[string]any{"type": "event", "name": "Later", "sessions": []any{}, "venue": map[string]any{"name": "Hall", "opened_on": time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)}},
		},
	}
}

// DeepBlueprint returns a blueprint at the limits of compound values: a
// group holding a grid holding a replicator whose set holds a group, four
// compound fields deep, and a grid with no row limit of its own, which may
// hold content.MaxListItems rows.
func DeepBlueprint() *content.Blueprint {
	bp, err := content.ParseBlueprint("deep", []byte(`fields:
  - handle: l1
    type: group
    fields:
      - handle: l2
        type: grid
        fields:
          - handle: l3
            type: replicator
            sets:
              - handle: s
                fields:
                  - handle: l4
                    type: group
                    fields:
                      - {handle: on, type: date}
                      - {handle: n, type: integer}
                      - {handle: label, type: text}
  - handle: rows
    type: grid
    fields:
      - {handle: n, type: integer}
      - {handle: label, type: text}
`))
	if err != nil {
		panic(err)
	}
	return bp
}

// compoundTermBlueprint is CompoundBlueprint without its title field, as a
// term's title is an attribute.
func compoundTermBlueprint() *content.Blueprint {
	bp := CompoundBlueprint()
	bp.Handle = "structured_term"
	bp.Fields = bp.Fields[1:]
	return bp
}

// setupCompound saves the compound blueprints and the "structured" and
// "deep" collections.
func (s *suite) setupCompound(t *testing.T) {
	t.Helper()
	for _, b := range []*content.Blueprint{CompoundBlueprint(), DeepBlueprint(), compoundTermBlueprint()} {
		if err := b.Check(s.types); err != nil {
			t.Fatalf("blueprint %q: %v", b.Handle, err)
		}
		if err := s.store.Blueprints().Save(s.ctx, b); err != nil {
			t.Fatalf("saving blueprint %q: %v", b.Handle, err)
		}
	}
	for _, c := range []*content.Collection{
		{Handle: "structured", Blueprint: "structured"},
		{Handle: "deep", Blueprint: "deep"},
	} {
		if err := s.store.Collections().Save(s.ctx, c); err != nil {
			t.Fatalf("saving collection %q: %v", c.Handle, err)
		}
	}
}

// decodeYAML decodes a YAML mapping as a parser of front matter would.
func decodeYAML(t *testing.T, text string) map[string]any {
	t.Helper()
	var data map[string]any
	if err := yaml.Unmarshal([]byte(text), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// sameValues reports the differences between want and got, comparing with
// reflect.DeepEqual at every depth, Go types included; times must be the
// same instant in the same location (canonical times are in UTC).
func sameValues(want, got map[string]any) string {
	var diffs []string
	var walk func(path string, w, g any)
	walk = func(path string, w, g any) {
		wm, wok := w.(map[string]any)
		gm, gok := g.(map[string]any)
		if wok && gok {
			for _, k := range content.SortedKeys(wm) {
				gv, ok := gm[k]
				if !ok {
					diffs = append(diffs, fmt.Sprintf("%s: missing, want %T %#v", content.JoinPath(path, k), wm[k], wm[k]))
					continue
				}
				walk(content.JoinPath(path, k), wm[k], gv)
			}
			for _, k := range content.SortedKeys(gm) {
				if _, ok := wm[k]; !ok {
					diffs = append(diffs, fmt.Sprintf("%s: unexpected %T %#v", content.JoinPath(path, k), gm[k], gm[k]))
				}
			}
			return
		}
		wl, wok := w.([]any)
		gl, gok := g.([]any)
		if wok && gok && len(wl) == len(gl) {
			for i := range wl {
				walk(content.JoinPath(path, fmt.Sprint(i)), wl[i], gl[i])
			}
			return
		}
		if !reflect.DeepEqual(w, g) {
			diffs = append(diffs, fmt.Sprintf("%s: got %T %#v, want %T %#v", path, g, g, w, w))
		}
	}
	walk("", want, got)
	return strings.Join(diffs, "\n")
}

// testCompoundFixture checks the fixture itself: Validate makes
// CompoundData of compoundInputs and of CompoundDataYAML (but for the
// empty group and grid at its top), and leaves CompoundData as it is.
func testCompoundFixture(t *testing.T, s *suite) {
	bp := CompoundBlueprint()
	for name, data := range map[string]map[string]any{
		"yaml":      decodeYAML(t, CompoundDataYAML),
		"inputs":    compoundInputs(),
		"canonical": CompoundData(),
	} {
		got, err := bp.Validate(s.types, data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := CompoundData()
		if name == "yaml" {
			// Validate keeps empty values at the top; the service layer
			// drops them.
			want["seo"], want["hours"] = map[string]any{}, []any{}
		}
		if d := sameValues(want, got); d != "" {
			t.Errorf("%s: Validate:\n%s", name, d)
		}
	}
}

// saveStructured saves a new entry of the "structured" collection with data
// as it is, not validated.
func (s *suite) saveStructured(t *testing.T, slug string, data map[string]any) *content.Entry {
	t.Helper()
	e := &content.Entry{Collection: "structured", Slug: slug, Data: data}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatalf("saving structured/%s: %v", slug, err)
	}
	return e
}

// testCompoundRoundTrip stores compound values in canonical form and in
// every form a caller may give, and reads them back in canonical form,
// by ID, by slug, and through a query.
func testCompoundRoundTrip(t *testing.T, s *suite) {
	s.setupCompound(t)
	for name, data := range map[string]map[string]any{
		"canonical": CompoundData(),
		"yaml":      decodeYAML(t, CompoundDataYAML),
		"inputs":    compoundInputs(),
	} {
		t.Run(name, func(t *testing.T) {
			want := CompoundData()
			if name == "yaml" {
				// Not validated, so the empty values at the top stay.
				want["seo"], want["hours"] = map[string]any{}, []any{}
			}
			e := s.saveStructured(t, name, data)
			if d := sameValues(want, s.find(t, e.ID).Data); d != "" {
				t.Errorf("Find:\n%s", d)
			}
			bySlug, err := s.entries().FindBySlug(s.ctx, "structured", name)
			if err != nil {
				t.Fatal(err)
			}
			if d := sameValues(want, bySlug.Data); d != "" {
				t.Errorf("FindBySlug:\n%s", d)
			}
			found, err := s.entries().Query(s.ctx, content.NewQuery("structured").Where("title", content.Eq, "The show").Where(content.AttrSlug, content.Eq, name))
			if err != nil || len(found) != 1 {
				t.Fatalf("Query = %v, %v", found, err)
			}
			if d := sameValues(want, found[0].Data); d != "" {
				t.Errorf("Query:\n%s", d)
			}
		})
	}
	// Empty compound values at the top are kept as an empty object and
	// an empty list; Validate drops them before the service layer saves.
	e := s.saveStructured(t, "empty", map[string]any{"title": "Empty", "seo": map[string]any{}, "hours": []any{}, "cast": []map[string]any{}})
	want := map[string]any{"title": "Empty", "seo": map[string]any{}, "hours": []any{}, "cast": []any{}}
	if d := sameValues(want, s.find(t, e.ID).Data); d != "" {
		t.Errorf("empty values:\n%s", d)
	}
	// Restoring a revision saves its snapshot, in plain form: it comes
	// back in canonical form.
	plain := content.RevisionOf(&content.Entry{Collection: "structured", Slug: "x", Data: CompoundData()}, content.RevisionUpdated).Data
	e = s.saveStructured(t, "restored", plain)
	if d := sameValues(CompoundData(), s.find(t, e.ID).Data); d != "" {
		t.Errorf("a revision's snapshot, saved:\n%s", d)
	}
}

// testCompoundUnchangedSave checks that saving an entry with compound
// values that change nothing writes nothing, also when the values come in
// another form that normalises to the same.
func testCompoundUnchangedSave(t *testing.T, s *suite) {
	s.setupCompound(t)
	e := s.saveStructured(t, "same", CompoundData())
	time.Sleep(1100 * time.Millisecond)
	same := func(what string, data map[string]any) {
		t.Helper()
		again := s.find(t, e.ID)
		again.Data = data
		if err := s.entries().Save(s.ctx, again); err != nil {
			t.Fatal(err)
		}
		if !again.UpdatedAt.Equal(e.UpdatedAt) {
			t.Errorf("%s: saving it again changed UpdatedAt from %v to %v", what, e.UpdatedAt, again.UpdatedAt)
		}
		if got := s.find(t, e.ID); !got.UpdatedAt.Equal(e.UpdatedAt) {
			t.Errorf("%s: stored UpdatedAt changed from %v to %v", what, e.UpdatedAt, got.UpdatedAt)
		}
	}
	same("as read", s.find(t, e.ID).Data)
	same("canonical", CompoundData())
	// The same instants in another zone, and lists of objects as
	// []map[string]any.
	zoned := CompoundData()
	blocks := zoned["blocks"].([]any)
	event := blocks[3].(map[string]any)
	event["starts_at"] = event["starts_at"].(time.Time).In(time.FixedZone("x", -5*3600))
	event["sessions"] = []map[string]any{
		event["sessions"].([]any)[0].(map[string]any),
		event["sessions"].([]any)[1].(map[string]any),
	}
	same("zoned", zoned)

	changed := s.find(t, e.ID)
	changed.Data["blocks"].([]any)[3].(map[string]any)["sessions"].([]any)[1].(map[string]any)["minutes"] = int64(46)
	if err := s.entries().Save(s.ctx, changed); err != nil {
		t.Fatal(err)
	}
	if changed.UpdatedAt.Equal(e.UpdatedAt) {
		t.Errorf("a changed nested value did not change UpdatedAt")
	}
	got := s.find(t, e.ID)
	if m := got.Data["blocks"].([]any)[3].(map[string]any)["sessions"].([]any)[1].(map[string]any)["minutes"]; m != int64(46) {
		t.Errorf("the changed nested value reads %#v", m)
	}
}

// testCompoundReturnsCopies checks that changing the nested maps and lists
// of an entry the store returned, or of the data it was saved with, does
// not change what the store returns next.
func testCompoundReturnsCopies(t *testing.T, s *suite) {
	s.setupCompound(t)
	data := CompoundData()
	e := s.saveStructured(t, "copies", data)
	mutate := func(d map[string]any) {
		d["address"].(map[string]any)["city"] = "Bergen"
		cast := d["cast"].([]any)
		cast[0].(map[string]any)["actor"] = "Someone"
		cast[1] = "gone"
		blocks := d["blocks"].([]any)
		blocks[1].(map[string]any)["photo"].([]string)[0] = "other.jpg"
		event := blocks[3].(map[string]any)
		event["topics"].([]string)[0] = "cms"
		event["sessions"].([]any)[0].(map[string]any)["minutes"] = int64(1)
		delete(blocks[2].(map[string]any), "enabled")
		blocks[4].(map[string]any)["venue"].(map[string]any)["name"] = "Shed"
	}
	mutate(data)
	check := func(what string) {
		t.Helper()
		if d := sameValues(CompoundData(), s.find(t, e.ID).Data); d != "" {
			t.Errorf("after changing %s:\n%s", what, d)
		}
	}
	check("the saved data")
	mutate(s.find(t, e.ID).Data)
	check("a found entry")
	found, err := s.entries().Query(s.ctx, content.NewQuery("structured"))
	if err != nil || len(found) != 1 {
		t.Fatalf("Query = %v, %v", found, err)
	}
	mutate(found[0].Data)
	check("a queried entry")
	bySlug, err := s.entries().FindBySlug(s.ctx, "structured", "copies")
	if err != nil {
		t.Fatal(err)
	}
	mutate(bySlug.Data)
	check("an entry found by slug")
}

// testCompoundHandEdited stores compound values that do not match the
// blueprint, as a hand edit or an older blueprint leaves them: each is
// read back as decoded, and the entry still reads and queries.
func testCompoundHandEdited(t *testing.T, s *suite) {
	s.setupCompound(t)
	data := map[string]any{
		"title":   "Hand edited",
		"address": "Oslo",                                            // a group holding text
		"cast":    map[string]any{"actor": "A"},                      // a grid holding an object
		"seo":     map[string]any{"title": int64(5), "unknown": "x"}, // wrong kind, unknown key
		"hours":   []any{"monday", "tuesday"},                        // rows that are not objects
		"blocks": []any{
			map[string]any{"type": "video", "url": "https://example.com/v"}, // no such set
			map[string]any{"type": "text", "body": "fine"},
			map[string]any{"body": "no type"},
			map[string]any{"type": "event", "seats": "many", "enabled": "no"},
			map[string]any{"type": "image", "caption": map[string]any{"nested": []any{int64(1), "two", true}}},
		},
	}
	want := map[string]any{
		"title":   "Hand edited",
		"address": "Oslo",
		"cast":    map[string]any{"actor": "A"},
		"seo":     map[string]any{"title": int64(5), "unknown": "x"},
		"hours":   []string{"monday", "tuesday"},
		"blocks": []any{
			map[string]any{"type": "video", "url": "https://example.com/v"},
			map[string]any{"type": "text", "body": "fine"},
			map[string]any{"body": "no type"},
			map[string]any{"type": "event", "seats": "many", "enabled": "no"},
			map[string]any{"type": "image", "caption": map[string]any{"nested": []any{int64(1), "two", true}}},
		},
	}
	e := s.saveStructured(t, "hand-edited", data)
	if d := sameValues(want, s.find(t, e.ID).Data); d != "" {
		t.Errorf("Find:\n%s", d)
	}
	good := s.saveStructured(t, "good", CompoundData())
	all, err := s.entries().Query(s.ctx, content.NewQuery("structured"))
	if err != nil || len(all) != 2 {
		t.Fatalf("Query = %v, %v", all, err)
	}
	for _, q := range []content.EntryQuery{
		content.NewQuery("structured").Where("title", content.Eq, "Hand edited"),
		content.NewQuery("structured").Where("address", content.Eq, "Oslo"),
		content.NewQuery("structured").Where("hours", content.Contains, "monday"),
		content.NewQuery("structured").OrderBy("blocks", content.Desc).OrderBy("address", content.Asc),
		content.NewQuery("structured").WithSearch("oslo", "address", "title"),
	} {
		s.checkQuery(t, all, q)
	}
	if d := sameValues(CompoundData(), s.find(t, good.ID).Data); d != "" {
		t.Errorf("the good entry beside it:\n%s", d)
	}
	// Saving the hand-edited entry as read changes nothing.
	again := s.find(t, e.ID)
	time.Sleep(1100 * time.Millisecond)
	if err := s.entries().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if !again.UpdatedAt.Equal(e.UpdatedAt) {
		t.Errorf("saving the hand-edited entry as read changed UpdatedAt")
	}
}

// testCompoundAfterBlueprintChange stores compound values that fit the
// blueprint only in part, as a removed set or child field leaves them: each
// value the blueprint still accepts is read back in canonical form, at
// every depth, and only what fails (a set of a type the field no longer
// has, a key it no longer defines, a leaf its type refuses) as decoded.
func testCompoundAfterBlueprintChange(t *testing.T, s *suite) {
	s.setupCompound(t)
	day := time.Date(2024, 2, 3, 0, 0, 0, 0, time.UTC)
	at := time.Date(2024, 2, 3, 18, 30, 0, 0, time.UTC)
	data := map[string]any{
		"title": "Changed",
		"cast": []any{
			map[string]any{"actor": "A", "since": int64(1999)},
			map[string]any{"actor": "B"},
		},
		"blocks": []any{
			map[string]any{"type": "quote", "cite": "Q", "enabled": false},
			map[string]any{"type": "event", "name": "N", "starts_on": day, "seats": "many", "sessions": []any{
				map[string]any{"title": "Opening", "at": at, "minutes": int64(90), "room": "B12"},
			}, "venue": map[string]any{"name": "Hall", "opened_on": day}},
		},
		"seo": map[string]any{"title": "T", "noindex": true, "canonical": "/x"},
	}
	want := map[string]any{
		"title": "Changed",
		"cast": []any{
			map[string]any{"actor": "A", "since": int64(1999)},
			map[string]any{"actor": "B"},
		},
		"blocks": []any{
			map[string]any{"type": "quote", "cite": "Q", "enabled": false},
			map[string]any{"type": "event", "name": "N", "starts_on": day, "seats": "many", "sessions": []any{
				map[string]any{"title": "Opening", "at": at, "minutes": int64(90), "room": "B12"},
			}, "venue": map[string]any{"name": "Hall", "opened_on": day}},
		},
		"seo": map[string]any{"title": "T", "noindex": true, "canonical": "/x"},
	}
	e := s.saveStructured(t, "changed", data)
	if d := sameValues(want, s.find(t, e.ID).Data); d != "" {
		t.Errorf("Find:\n%s", d)
	}
	found, err := s.entries().Query(s.ctx, content.NewQuery("structured").Where(content.AttrSlug, content.Eq, "changed"))
	if err != nil || len(found) != 1 {
		t.Fatalf("Query = %v, %v", found, err)
	}
	if d := sameValues(want, found[0].Data); d != "" {
		t.Errorf("Query:\n%s", d)
	}
}

// testCompoundKeptSets stores a replicator set whose type the blueprint
// does not have, with every kind of value in it, as a save keeps one that
// the stored entry already holds (see content.Blueprint.ValidateKeeping):
// both drivers return it exactly as it was written, in its position, and
// saving what they return changes nothing.
func testCompoundKeptSets(t *testing.T, s *suite) {
	s.setupCompound(t)
	video := func() map[string]any {
		return map[string]any{
			"type": "video", "enabled": false,
			"url": "https://example.com/v", "zeta": []any{int64(1), "two", true},
			"alpha": map[string]any{"b": int64(2), "a": "x", "list": []any{map[string]any{"k": "v"}}},
			"seats": int64(3), "ratio": 1.5, "yes": "yes", "day": "2024-05-01", "none": "",
		}
	}
	data := func() map[string]any {
		return map[string]any{"title": "Kept", "blocks": []any{
			map[string]any{"type": "text", "body": "Before"},
			video(),
			map[string]any{"type": "text", "body": "After"},
		}}
	}
	// What the service layer stores for the data: the kept set as stored.
	bp := CompoundBlueprint()
	stored := s.saveStructured(t, "kept", data())
	got := s.find(t, stored.ID)
	if d := sameValues(data(), got.Data); d != "" {
		t.Fatalf("the kept set came back changed:\n%s", d)
	}
	held := content.HeldSetsOf(s.types, bp.Fields, got.Data)
	if held.Len() != 1 {
		t.Fatalf("held sets = %d, want 1", held.Len())
	}
	// Saving what was read validates, keeps the set, and changes nothing.
	again, err := bp.ValidateKeeping(s.types, got.Data, held)
	if err != nil {
		t.Fatalf("a held set was refused: %v", err)
	}
	if d := sameValues(got.Data, again); d != "" {
		t.Errorf("validating changed the data:\n%s", d)
	}
	// The same set is refused where nothing holds it, and the error says
	// which sets exist.
	if _, err := bp.Validate(s.types, got.Data); err == nil || !strings.Contains(err.Error(), "set_type") && !strings.Contains(err.Error(), "names no set") {
		t.Errorf("an unknown set without a stored copy: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	saved := s.find(t, stored.ID)
	if err := s.entries().Save(s.ctx, saved); err != nil {
		t.Fatal(err)
	}
	if !saved.UpdatedAt.Equal(got.UpdatedAt) {
		t.Errorf("saving the kept set as read changed UpdatedAt from %v to %v", got.UpdatedAt, saved.UpdatedAt)
	}
	// Another change keeps the set as it was, in both drivers.
	changed := s.find(t, stored.ID)
	changed.Data["title"] = "Kept, retitled"
	if err := s.entries().Save(s.ctx, changed); err != nil {
		t.Fatal(err)
	}
	want := data()
	want["title"] = "Kept, retitled"
	if d := sameValues(want, s.find(t, stored.ID).Data); d != "" {
		t.Errorf("after another change:\n%s", d)
	}
	// Queries still read it.
	found, err := s.entries().Query(s.ctx, content.NewQuery("structured").Where("title", content.Eq, "Kept, retitled"))
	if err != nil || len(found) != 1 {
		t.Fatalf("Query = %v, %v", found, err)
	}
	if d := sameValues(want, found[0].Data); d != "" {
		t.Errorf("Query:\n%s", d)
	}
}

// keptVideo is a set whose type the "structured" blueprint does not have,
// with values in the form content.KeepStoredSets describes: text that
// looks like a date, a time, or a number stays text; numbers keep their
// text (as a json.Number where it is not how Go writes the number). The
// numbers' texts are ones every supported database keeps in a JSON column
// (MySQL rewrites 1.50 as 1.5, and PostgreSQL 1e3 as 1000).
func keptVideo() map[string]any {
	return map[string]any{
		"type": "video", "on": "2026-03-01", "at": "2026-03-01T10:00:00Z",
		"whole": json.Number("1.0"), "big": json.Number("12345678901234567890"),
		"n": int64(90), "r": 1.5, "quoted": "1.50", "yes": "yes", "no": false, "none": nil,
		"nested": map[string]any{"d": "2026-03-01", "list": []any{json.Number("3.0"), "x", int64(-4)}},
		"dates":  []string{"2026-03-01", "2026-03-02"},
		"empty":  []string{},
	}
}

// testCompoundKeptSetsAsStored stores a set of an unknown type whose
// values a blueprint would read as other kinds (a date, a decimal), as the
// service layer keeps one: both drivers return it exactly as written, in
// entries, global set values, and terms; its values survive JSON, so the
// set the control panel sends back matches the stored one and a save
// keeps the stored copy; saving it as read changes nothing; and once the
// blueprint has the set's type again, it is normalised like any other.
func testCompoundKeptSetsAsStored(t *testing.T, s *suite) {
	s.setupCompound(t)
	bp := CompoundBlueprint()
	data := func() map[string]any {
		return map[string]any{"title": "Kept", "blocks": []any{
			map[string]any{"type": "text", "body": "Before"},
			keptVideo(),
			map[string]any{"type": "text", "body": "After"},
		}}
	}
	stored := s.saveStructured(t, "kept", data())
	got := s.find(t, stored.ID)
	if d := sameValues(data(), got.Data); d != "" {
		t.Fatalf("the kept set came back changed:\n%s", d)
	}
	found, err := s.entries().Query(s.ctx, content.NewQuery("structured").Where(content.AttrSlug, content.Eq, "kept"))
	if err != nil || len(found) != 1 {
		t.Fatalf("Query = %v, %v", found, err)
	}
	if d := sameValues(data(), found[0].Data); d != "" {
		t.Errorf("Query:\n%s", d)
	}

	// Through JSON and back, as the control panel sends it: the set
	// matches the stored one, and validating keeps the stored copy.
	raw, err := json.Marshal(got.Data)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var sent map[string]any
	if err := dec.Decode(&sent); err != nil {
		t.Fatal(err)
	}
	held := content.HeldSetsOf(s.types, bp.Fields, got.Data)
	if !held.Holds("blocks", sent["blocks"].([]any)[1].(map[string]any)) {
		t.Fatalf("the set sent back through JSON does not match the stored one: %v", sent["blocks"])
	}
	clean, err := bp.ValidateKeeping(s.types, sent, held)
	if err != nil {
		t.Fatalf("the set sent back through JSON was refused: %v", err)
	}
	if d := sameValues(data(), clean); d != "" {
		t.Errorf("validating the data sent back:\n%s", d)
	}

	// Saving it as validated changes nothing, and another change keeps it.
	time.Sleep(1100 * time.Millisecond)
	again := s.find(t, stored.ID)
	again.Data = clean
	if err := s.entries().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if !again.UpdatedAt.Equal(got.UpdatedAt) {
		t.Errorf("saving the kept set as read changed UpdatedAt from %v to %v", got.UpdatedAt, again.UpdatedAt)
	}
	clean["title"] = "Kept, retitled"
	again.Data = clean
	if err := s.entries().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	want := data()
	want["title"] = "Kept, retitled"
	if d := sameValues(want, s.find(t, stored.ID).Data); d != "" {
		t.Errorf("after another change:\n%s", d)
	}

	// Global set values and terms keep it the same way.
	if err := s.store.GlobalSets().Save(s.ctx, &content.GlobalSet{Handle: "structured", Blueprint: "structured"}); err != nil {
		t.Fatal(err)
	}
	s.saveGlobals(t, "structured", data())
	if d := sameValues(data(), s.findGlobals(t, "structured").Data); d != "" {
		t.Errorf("global set values:\n%s", d)
	}
	if err := s.store.Taxonomies().Save(s.ctx, &content.Taxonomy{Handle: "venues", Blueprint: "structured_term"}); err != nil {
		t.Fatal(err)
	}
	termData := data()
	delete(termData, "title")
	if err := s.store.Terms().Save(s.ctx, &content.Term{Taxonomy: "venues", Slug: "hall", Title: "Hall", Data: termData}); err != nil {
		t.Fatal(err)
	}
	term, err := s.store.Terms().Find(s.ctx, "venues", "hall")
	if err != nil {
		t.Fatal(err)
	}
	wantTerm := data()
	delete(wantTerm, "title")
	if d := sameValues(wantTerm, term.Data); d != "" {
		t.Errorf("term:\n%s", d)
	}

	// The developer puts the set back: it is read through its fields
	// again, so its date is a date.
	back := CompoundBlueprint()
	for i := range back.Fields {
		if back.Fields[i].Handle == "blocks" {
			back.Fields[i].Sets = append(back.Fields[i].Sets, content.FieldSet{Handle: "video", Fields: []content.Field{
				{Handle: "on", Type: "date"}, {Handle: "n", Type: "integer"}, {Handle: "quoted", Type: "text"},
			}})
		}
	}
	if err := back.Check(s.types); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Blueprints().Save(s.ctx, back); err != nil {
		t.Fatal(err)
	}
	put := s.saveStructured(t, "put-back", map[string]any{"title": "Back", "blocks": []any{
		map[string]any{"type": "video", "on": "2026-03-01", "n": json.Number("90"), "quoted": "1.50"},
	}})
	// Saved while the set was known: as a save would store it.
	wantBack := map[string]any{"title": "Back", "blocks": []any{
		map[string]any{"type": "video", "on": time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), "n": int64(90), "quoted": "1.50"},
	}}
	if d := sameValues(wantBack, s.find(t, put.ID).Data); d != "" {
		t.Errorf("a set of a type the blueprint has:\n%s", d)
	}
	// The set stored while it was unknown is read through its fields too.
	if err := s.store.Blueprints().Save(s.ctx, CompoundBlueprint()); err != nil {
		t.Fatal(err)
	}
	gone := s.saveStructured(t, "gone", map[string]any{"title": "Gone", "blocks": []any{
		map[string]any{"type": "video", "on": "2026-03-01", "n": int64(90), "quoted": "1.50"},
	}})
	if v := s.find(t, gone.ID).Data["blocks"].([]any)[0].(map[string]any)["on"]; v != "2026-03-01" {
		t.Errorf("while the set is unknown, its date reads as %T %#v, want the text 2026-03-01", v, v)
	}
	if err := s.store.Blueprints().Save(s.ctx, back); err != nil {
		t.Fatal(err)
	}
	wantBack["title"] = "Gone"
	if d := sameValues(wantBack, s.find(t, gone.ID).Data); d != "" {
		t.Errorf("once the blueprint has the set again:\n%s", d)
	}
}

// testCompoundLimits stores values at the limits: compound fields four
// deep, and a grid of content.MaxListItems rows. A longer grid, which
// normalisation refuses, is kept as decoded.
func testCompoundLimits(t *testing.T, s *suite) {
	s.setupCompound(t)
	day := time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)
	deep := map[string]any{"l1": map[string]any{"l2": []any{
		map[string]any{"l3": []any{
			map[string]any{"type": "s", "l4": map[string]any{"on": day, "n": int64(-4), "label": "four deep"}},
			map[string]any{"type": "s", "enabled": false, "l4": map[string]any{"label": "off"}},
		}},
	}}}
	rows := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = map[string]any{"n": int64(i), "label": fmt.Sprintf("row %d", i)}
		}
		return out
	}
	data := map[string]any{"l1": deep["l1"], "rows": rows(content.MaxListItems)}
	if _, err := DeepBlueprint().Validate(s.types, data); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	e := &content.Entry{Collection: "deep", Slug: "deep", Data: data}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatal(err)
	}
	if d := sameValues(map[string]any{"l1": deep["l1"], "rows": rows(content.MaxListItems)}, s.find(t, e.ID).Data); d != "" {
		t.Errorf("at the limits:\n%s", d)
	}
	// One row too many: refused by normalisation, kept as decoded. The
	// date four deep beside it is still normalised.
	over := map[string]any{"l1": map[string]any{"l2": []any{map[string]any{"l3": []any{map[string]any{"type": "s", "l4": map[string]any{"on": "2024-02-29"}}}}}}, "rows": rows(content.MaxListItems + 1)}
	e = &content.Entry{Collection: "deep", Slug: "over", Data: over}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"l1": map[string]any{"l2": []any{map[string]any{"l3": []any{map[string]any{"type": "s", "l4": map[string]any{"on": day}}}}}}, "rows": rows(content.MaxListItems + 1)}
	if d := sameValues(want, s.find(t, e.ID).Data); d != "" {
		t.Errorf("beyond the limits:\n%s", d)
	}
}

// testCompoundGlobals stores compound values in a global set's values.
func testCompoundGlobals(t *testing.T, s *suite) {
	s.setupCompound(t)
	if err := s.store.GlobalSets().Save(s.ctx, &content.GlobalSet{Handle: "structured", Blueprint: "structured"}); err != nil {
		t.Fatal(err)
	}
	// Canonical values last, so the unchanged save below compares with
	// them: a stored value in another form is a change for the database
	// driver, which compares what it stores.
	for _, tc := range []struct {
		name string
		data map[string]any
	}{{"inputs", compoundInputs()}, {"canonical", CompoundData()}} {
		name := tc.name
		s.saveGlobals(t, "structured", tc.data)
		got := s.findGlobals(t, "structured")
		if d := sameValues(CompoundData(), got.Data); d != "" {
			t.Errorf("%s: Find:\n%s", name, d)
		}
		all, err := s.store.Globals().All(s.ctx)
		if err != nil || len(all) != 1 {
			t.Fatalf("All = %v, %v", all, err)
		}
		if d := sameValues(CompoundData(), all[0].Data); d != "" {
			t.Errorf("%s: All:\n%s", name, d)
		}
	}
	saved := s.findGlobals(t, "structured")
	time.Sleep(1100 * time.Millisecond)
	again := s.findGlobals(t, "structured")
	if err := s.store.Globals().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if !again.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Errorf("saving unchanged values changed UpdatedAt from %v to %v", saved.UpdatedAt, again.UpdatedAt)
	}
	got := s.findGlobals(t, "structured")
	got.Data["cast"].([]any)[0].(map[string]any)["actor"] = "Changed"
	got.Data["blocks"].([]any)[3].(map[string]any)["topics"].([]string)[0] = "cms"
	if d := sameValues(CompoundData(), s.findGlobals(t, "structured").Data); d != "" {
		t.Errorf("changing returned values changed the store:\n%s", d)
	}
	// Values that break the blueprint are kept as decoded.
	s.saveGlobals(t, "structured", map[string]any{"title": "x", "address": []any{"a", int64(1)}, "blocks": []any{map[string]any{"type": "nope"}}})
	want := map[string]any{"title": "x", "address": []any{"a", int64(1)}, "blocks": []any{map[string]any{"type": "nope"}}}
	if d := sameValues(want, s.findGlobals(t, "structured").Data); d != "" {
		t.Errorf("values that break the blueprint:\n%s", d)
	}
}

// testCompoundTerms stores compound values in a term's data.
func testCompoundTerms(t *testing.T, s *suite) {
	s.setupCompound(t)
	if err := s.store.Taxonomies().Save(s.ctx, &content.Taxonomy{Handle: "venues", Blueprint: "structured_term"}); err != nil {
		t.Fatal(err)
	}
	want := CompoundData()
	delete(want, "title")
	inputs := compoundInputs()
	delete(inputs, "title")
	terms := s.store.Terms()
	for _, tc := range []struct {
		name string
		data map[string]any
	}{{"inputs", inputs}, {"canonical", want}} {
		name, data := tc.name, tc.data
		term := &content.Term{Taxonomy: "venues", Slug: "hall", Title: "Hall", Data: data}
		if err := terms.Save(s.ctx, term); err != nil {
			t.Fatal(err)
		}
		got, err := terms.Find(s.ctx, "venues", "hall")
		if err != nil {
			t.Fatal(err)
		}
		if d := sameValues(want, got.Data); d != "" {
			t.Errorf("%s: Find:\n%s", name, d)
		}
		all, err := terms.All(s.ctx, "venues")
		if err != nil || len(all) != 1 {
			t.Fatalf("All = %v, %v", all, err)
		}
		if d := sameValues(want, all[0].Data); d != "" {
			t.Errorf("%s: All:\n%s", name, d)
		}
	}
	saved, _ := terms.Find(s.ctx, "venues", "hall")
	time.Sleep(1100 * time.Millisecond)
	again, _ := terms.Find(s.ctx, "venues", "hall")
	if err := terms.Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if !again.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Errorf("saving an unchanged term changed UpdatedAt from %v to %v", saved.UpdatedAt, again.UpdatedAt)
	}
	got, _ := terms.Find(s.ctx, "venues", "hall")
	got.Data["address"].(map[string]any)["city"] = "Changed"
	got.Data["blocks"].([]any)[1].(map[string]any)["photo"].([]string)[0] = "x.jpg"
	if again, _ := terms.Find(s.ctx, "venues", "hall"); sameValues(want, again.Data) != "" {
		t.Errorf("changing a returned term changed the store:\n%s", sameValues(want, again.Data))
	}
}

// compoundMatrixValues are the values the query matrix compares compound
// fields with.
func compoundMatrixValues() []any {
	return []any{
		"", "Oslo", "a", 1, true, matrixDay(1, 10, 0), []string{}, []string{"a"},
		[]any{map[string]any{"actor": "A", "n": int64(1)}},
		map[string]any{"city": "Oslo"}, map[string]any{},
	}
}

// testCompoundQueryMatrix runs every operator and order on compound fields
// and compares each answer with the evaluator's; other fields' conditions
// on entries holding compound values are covered by the query matrix, whose
// rows hold them.
func testCompoundQueryMatrix(t *testing.T, s *suite) {
	s.saveMatrix(t)
	ops := []content.Op{content.Eq, content.Ne, content.In, content.Lt, content.Lte, content.Gt, content.Gte, content.Contains}
	for _, c := range []string{"matrix", "odd"} {
		all, err := s.entries().Query(s.ctx, content.NewQuery(c))
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range matrixCompoundFields() {
			for _, op := range ops {
				for _, v := range compoundMatrixValues() {
					s.checkQuery(t, all, content.NewQuery(c).Where(field, op, v))
					s.checkQuery(t, all, content.NewQuery(c).Where(field, op, v).Where("count", content.Gte, 0).OrderBy("title", content.Asc))
				}
			}
			for _, dir := range []content.Dir{content.Asc, content.Desc} {
				s.checkQuery(t, all, content.NewQuery(c).OrderBy(field, dir))
				s.checkQuery(t, all, content.NewQuery(c).OrderBy(field, dir).OrderBy("title", content.Desc).WithLimit(3).WithOffset(1))
				s.checkQuery(t, all, content.NewQuery(c).WithSearch("a", field, "title").OrderBy(field, dir))
			}
		}
		// Counting the items of a compound field, as the evaluator does.
		for _, field := range matrixCompoundFields() {
			got, err := s.entries().CountItems(s.ctx, content.NewQuery(c), field)
			if err != nil {
				t.Fatalf("CountItems(%s): %v", field, err)
			}
			if want := content.CountItems(all, field); !reflect.DeepEqual(got, want) {
				t.Errorf("CountItems(%s, %s) = %v, want %v", c, field, got, want)
			}
		}
	}
}
