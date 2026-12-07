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
