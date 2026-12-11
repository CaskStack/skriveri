package skriveri_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// keysIn returns the keys of the JSON object raw, in the order it is
// written.
func keysIn(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %s", raw)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}

	return keys
}

// A revision's old and new values of structured fields are written with
// their keys in the blueprint's order, every time: a Go map would be
// written in a different order on each response.
func TestTheHistoryWritesStructuredValuesInBlueprintOrder(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	doc, _, _ := structuredDoc(t, s)
	next, err := s.cms.Entry(s.ctx(), doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.Travel(time.Minute)
	data := content.CloneData(next.Data)
	data["blocks"] = []any{
		map[string]any{"type": "text", "body": "Hi"},
		map[string]any{"type": "image", "photo": []any{"a.png"}, "caption": "Changed", "taken": "2024-02-03", "signup": "contact"},
	}
	data["cast"] = append(data["cast"].([]any), map[string]any{"topics": []any{"go"}, "since": "2021-01-01", "role": "New"})
	next.Data = data
	s.save(t, next)
	list := s.revisions(t, content.EntrySubject("docs", doc.ID))

	type change struct {
		Field    string                     `json:"field"`
		Old      json.RawMessage            `json:"old"`
		New      json.RawMessage            `json:"new"`
		Children []change                   `json:"children"`
		Extra    map[string]json.RawMessage `json:"-"`
	}
	for i := 0; i < 20; i++ {
		res := asJSON(s.with("all")).Get("/cp/revisions/" + list[1].ID + "?against=current").AssertOK()
		var body struct {
			Diff struct {
				Changes []change `json:"changes"`
			} `json:"diff"`
		}
		if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
			t.Fatal(err)
		}
		by := map[string]change{}
		for _, c := range body.Diff.Changes {
			by[c.Field] = c
		}
		check := func(what string, raw json.RawMessage, want ...string) {
			t.Helper()
			if got := keysIn(t, raw); !reflect.DeepEqual(got, want) {
				t.Fatalf("run %d: %s keys = %v, want %v", i, what, got, want)
			}
		}
		// A set: type, enabled, then its fields in order (not alphabetical).
		blocks := by["blocks"].Children
		if len(blocks) != 3 {
			t.Fatalf("blocks children = %d", len(blocks))
		}
		check("image set", blocks[0].Old, "type", "photo", "caption", "taken", "signup")
		check("quote set", blocks[1].Old, "type", "enabled", "cite", "people")
		// A row, in the blueprint's order.
		var rows []change
		rows = by["cast"].Children
		check("cast row", rows[len(rows)-1].New, "role", "since", "topics")
	}
}

// Keys the blueprint does not define come last, sorted, at every depth.
func TestUndefinedKeysInAStructuredValueComeLastSorted(t *testing.T) {
	t.Parallel()
	f := content.Field{Handle: "blocks", Type: content.ReplicatorFieldType, Sets: []content.FieldSet{
		{Handle: "image", Fields: []content.Field{{Handle: "photo", Type: "text"}, {Handle: "caption", Type: "text"}}},
	}}
	v := []any{map[string]any{"zeta": map[string]any{"b": 1, "a": 2}, "caption": "c", "alpha": 1, "enabled": false, "photo": "p", "type": "image"}}
	for i := 0; i < 20; i++ {
		got, err := skriveri.OrderedJSONForTest(f, v)
		if err != nil {
			t.Fatal(err)
		}
		want := `[{"type":"image","enabled":false,"photo":"p","caption":"c","alpha":1,"zeta":{"a":2,"b":1}}]`
		if string(got) != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}
