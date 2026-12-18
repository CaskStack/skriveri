package content_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func entries() []*content.Entry {
	return []*content.Entry{
		{ID: "01", Collection: "c", Slug: "num", Data: map[string]any{"v": int64(2)}},
		{ID: "02", Collection: "c", Slug: "str", Data: map[string]any{"v": "b"}},
		{ID: "03", Collection: "c", Slug: "bool", Status: content.StatusDraft, Data: map[string]any{"v": true}},
		{ID: "04", Collection: "c", Slug: "time", Data: map[string]any{"v": time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}},
		{ID: "05", Collection: "c", Slug: "list", Data: map[string]any{"v": []string{"a"}}},
		{ID: "06", Collection: "c", Slug: "none"},
		{ID: "07", Collection: "c", Slug: "float", Data: map[string]any{"v": 1.5}},
		{ID: "08", Collection: "other", Slug: "elsewhere", Data: map[string]any{"v": int64(2)}},
	}
}

func applied(q content.EntryQuery) string {
	var out []string
	for _, e := range q.Apply(entries()) {
		out = append(out, e.Slug)
	}
	return strings.Join(out, " ")
}

func TestApply(t *testing.T) {
	q := content.NewQuery("c")
	for _, tc := range []struct {
		q    content.EntryQuery
		want string
	}{
		{q, "num str bool time list none float"},
		{q.OrderBy("v", content.Asc), "bool float num str time list none"},
		{q.OrderBy("v", content.Desc), "list time str num float bool none"},
		{q.Where("v", content.Eq, json.Number("2")), "num"},
		{q.Where("v", content.Gt, json.Number("1.2")), "num float"},
		{q.Where("v", content.Eq, uint(2)), "num"},
		{q.Where("v", content.Lt, "2024-01-02"), "time"}, // "b" sorts after "2"; the time compares as a date.
		{q.Where("v", content.Lt, "c"), "str"},
		{q.WithStatus(content.StatusDraft), "bool"},
		{q.WithStatus(content.StatusPublished).WithOffset(1).WithLimit(2), "str time"},
		{content.NewQuery("other"), "elsewhere"},
	} {
		if got := applied(tc.q); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.q, got, tc.want)
		}
	}
}

func TestSearch(t *testing.T) {
	es := []*content.Entry{
		{ID: "01", Collection: "c", Slug: "go-tips", Data: map[string]any{"title": "Go CMS Tips", "body": "Ærlig talt"}},
		{ID: "02", Collection: "c", Slug: "straße", Data: map[string]any{"title": "Straße 50%_off", "tags": []string{"go"}}},
		{ID: "03", Collection: "c", Slug: "untitled", Data: map[string]any{"title": "   ", "n": int64(42)}},
		{ID: "04", Collection: "c", Slug: "dated", Data: map[string]any{"title": time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}},
	}
	q := content.NewQuery("c")
	for _, tc := range []struct {
		q    content.EntryQuery
		want string
	}{
		{q.WithSearch(""), "go-tips straße untitled dated"},
		{q.WithSearch("   "), "go-tips straße untitled dated"},
		{q.WithSearch("go cms"), "go-tips"}, // One phrase, ignoring case.
		{q.WithSearch("cms go"), ""},
		{q.WithSearch("  TIPS "), "go-tips"}, // Trimmed.
		{q.WithSearch("GO"), "go-tips"},      // Not straße: tags are not searched.
		{q.WithSearch("go", "tags"), ""},     // Lists never match.
		{q.WithSearch("ÆRLIG", "body"), "go-tips"},
		{q.WithSearch("STRAßE"), "straße"},
		{q.WithSearch("%_"), "straße"},
		{q.WithSearch("titled"), "untitled"}, // Its slug.
		{q.WithSearch("2024"), ""},           // A time is not a string.
		{q.WithSearch("42", "n"), ""},        // Nor is a number.
		{q.WithSearch("01", "id"), "go-tips"},
		{q.WithSearch("ublish", "status"), "go-tips straße untitled dated"},
		{q.WithSearch("go").Where("body", content.Ne, "x").WithLimit(1), "go-tips"},
	} {
		var got []string
		for _, e := range tc.q.Apply(es) {
			got = append(got, e.Slug)
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("search %q in %v: got %v, want %q", tc.q.Search, tc.q.SearchFields, got, tc.want)
		}
	}
	if err := q.WithSearch("x", "title", "Not A Field").Validate(); err == nil || !strings.Contains(err.Error(), `search field 1: cannot search "Not A Field"`) {
		t.Errorf("invalid search field: %v", err)
	}
}

func TestSortDoesNotParseStrings(t *testing.T) {
	// A date field can hold times and text its type refused. Sorting keeps
	// kinds apart, so the order does not depend on the order entries come
	// in: every time after every string.
	es := []*content.Entry{
		{ID: "01", Collection: "c", Slug: "late", Data: map[string]any{"d": time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)}},
		{ID: "02", Collection: "c", Slug: "text", Data: map[string]any{"d": "2024-02-01T05:00:00Z"}},
		{ID: "03", Collection: "c", Slug: "early", Data: map[string]any{"d": time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)}},
		{ID: "04", Collection: "c", Slug: "word", Data: map[string]any{"d": "zzz"}},
	}
	q := content.NewQuery("c").OrderBy("d", content.Asc)
	for _, order := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}, {1, 3, 0, 2}, {2, 0, 3, 1}} {
		in := make([]*content.Entry, len(order))
		for i, j := range order {
			in[i] = es[j]
		}
		var got []string
		for _, e := range q.Apply(in) {
			got = append(got, e.Slug)
		}
		if strings.Join(got, " ") != "text word early late" {
			t.Errorf("from %v: got %v, want [text word early late]", order, got)
		}
	}
}

func TestBuilderDoesNotAlias(t *testing.T) {
	base := content.NewQuery("c").Where("a", content.Eq, 1).OrderBy("a", content.Asc)
	x := base.Where("b", content.Eq, 2).OrderBy("b", content.Desc)
	y := base.Where("c", content.Eq, 3).OrderBy("c", content.Desc)
	if len(base.Conditions) != 1 || len(base.Orders) != 1 {
		t.Errorf("base changed: %+v", base)
	}
	if x.Conditions[1].Field != "b" || y.Conditions[1].Field != "c" || x.Orders[1].Field != "b" {
		t.Errorf("derived queries share storage: %+v %+v", x, y)
	}
}

func TestQueryValidateMessages(t *testing.T) {
	err := content.NewQuery("blog").Where("views", "like", 1).Validate()
	var qerr *content.QueryError
	if !errors.As(err, &qerr) || qerr.Collection != "blog" {
		t.Fatal(err)
	}
	want := `skriveri: invalid query on collection "blog": condition 0 (views like): unknown operator "like": use one of eq, ne, in, lt, lte, gt, gte, contains`
	if err.Error() != want {
		t.Errorf("got  %s\nwant %s", err, want)
	}
	if err := content.NewQuery("blog").Where("date", content.Lt, time.Now()).OrderBy("title", "").Validate(); err != nil {
		t.Errorf("valid query: %v", err)
	}
}

// TestSearchInsideCompound checks the evaluator's search inside compound
// values: strings at any depth, not lists, dates, or a set's handle, and
// text in hidden sets only with SearchHidden; Match, which has no
// blueprint, does not look inside.
func TestSearchInsideCompound(t *testing.T) {
	types := content.NewFieldTypes()
	bp := &content.Blueprint{Handle: "p", Fields: []content.Field{
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "markdown"}}},
			{Handle: "cols", Fields: []content.Field{{Handle: "rows", Type: "grid", Fields: []content.Field{
				{Handle: "cell", Type: "group", Fields: []content.Field{{Handle: "words", Type: "text"}, {Handle: "tags", Type: "terms"}, {Handle: "on", Type: "date"}}},
			}}}},
		}},
	}}
	blocks := []any{
		map[string]any{"type": "text", "body": "Visible Body"},
		map[string]any{"type": "cols", "rows": []any{map[string]any{"cell": map[string]any{"words": "Dybt NEDE", "tags": []string{"zebra"}, "on": time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)}}}},
		map[string]any{"type": "text", "enabled": false, "body": "Hidden draft"},
	}
	shown, hidden := content.SearchTexts(types, bp.Fields[0], blocks)
	if strings.Join(shown, "|") != "Visible Body|Dybt NEDE" || strings.Join(hidden, "|") != "Hidden draft" {
		t.Errorf("SearchTexts = %q, %q", shown, hidden)
	}
	e := &content.Entry{ID: "01", Collection: "p", Slug: "page", Data: map[string]any{"blocks": blocks}}
	for _, tc := range []struct {
		text   string
		hidden bool
		want   bool
	}{
		{"visible", false, true},
		{"dybt nede", false, true},
		{"draft", false, false},
		{"draft", true, true},
		{"zebra", true, false},
		{"2024", true, false},
		{"cols", true, false},
		{"body|dybt", true, false},
	} {
		q := content.NewQuery("p").WithSearch(tc.text, "blocks").WithSearchHidden(tc.hidden)
		if got := q.MatchWith(e, types, bp); got != tc.want {
			t.Errorf("MatchWith search %q (hidden %v) = %v, want %v", tc.text, tc.hidden, got, tc.want)
		}
		if q.Match(e) {
			t.Errorf("Match search %q matched without a blueprint", tc.text)
		}
	}
}

func TestFullTextSearch(t *testing.T) {
	t.Parallel()
	if got := strings.Join(content.SearchWords("GO—ÆØÅ! go_2026 café Cafe\u0301 漢字"), " "); got != "go æøå 2026 café cafe\u0301 漢字" {
		t.Fatalf("words = %q", got)
	}
	e := &content.Entry{Collection: "blog", Slug: "go-news", Data: map[string]any{"title": "The grape harvest", "tags": []string{"autumn"}}}
	q := content.NewQuery("blog").WithSearch("harvest GO harvest")
	if q.Match(e) || !q.WithFullText(true).Match(e) || q.WithFullText(true).WithFullText(false).Match(e) {
		t.Fatal("search mode must be opt-in, independent of the original query and reversible")
	}
	words := q.WithFullText(true)
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"  ", true}, {"! ? _", false}, {"GO-grape", true}, {"ape", false},
		{"new", false}, {"harvest missing", false}, {"the", true}, {"the & GO", true},
	} {
		if words.WithSearch(tc.text).Match(e) != tc.want {
			t.Errorf("search %q: want %v", tc.text, tc.want)
		}
	}
	if words.WithSearch("autumn", "tags").Match(e) || words.WithSearch("go", "title").Match(e) {
		t.Fatal("searched list values or unselected fields")
	}
}

func TestCheckBlueprintMultipleSelect(t *testing.T) {
	t.Parallel()
	bp := &content.Blueprint{Handle: "c", Fields: []content.Field{
		{Handle: "tags", Type: "select", Config: map[string]any{"multiple": true, "options": []any{"x", "y"}}},
		{Handle: "kind", Type: "select", Config: map[string]any{"options": []any{"x", "y"}}},
	}}
	for name, tc := range map[string]struct {
		cond content.Condition
		ok   bool
	}{
		"eq list":          {content.Condition{Field: "tags", Op: content.Eq, Value: []any{"x", "y"}}, true},
		"ne string list":   {content.Condition{Field: "tags", Op: content.Ne, Value: []string{"x"}}, true},
		"in strings":       {content.Condition{Field: "tags", Op: content.In, Value: []any{"x", "y"}}, true},
		"contains":         {content.Condition{Field: "tags", Op: content.Contains, Value: "x"}, true},
		"eq plain string":  {content.Condition{Field: "tags", Op: content.Eq, Value: "x"}, false},
		"eq number items":  {content.Condition{Field: "tags", Op: content.Eq, Value: []any{"x", 5}}, false},
		"in number item":   {content.Condition{Field: "tags", Op: content.In, Value: []any{"x", 5}}, false},
		"single eq list":   {content.Condition{Field: "kind", Op: content.Eq, Value: []any{"x"}}, false},
		"single eq string": {content.Condition{Field: "kind", Op: content.Eq, Value: "x"}, true},
	} {
		err := content.NewQuery("c").Where(tc.cond.Field, tc.cond.Op, tc.cond.Value).CheckBlueprint(bp)
		if (err == nil) != tc.ok {
			t.Errorf("%s: CheckBlueprint = %v; want ok=%v", name, err, tc.ok)
		}
	}
}
