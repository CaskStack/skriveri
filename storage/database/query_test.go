package database_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
)

// TestQueryMatchesEvaluator checks that every query, whether it runs in
// SQL or in memory, returns exactly what content.EntryQuery.Apply returns
// for the same entries, across every operator and kind of value on the
// built-in attributes, with orders, limits, and offsets.
func TestQueryMatchesEvaluator(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		tick := time.Date(2024, 2, 20, 9, 59, 58, 0, time.UTC)
		clock := func() time.Time {
			tick = tick.Add(time.Second)
			return tick
		}
		var lastInSQL bool
		store := newStore(t, ctx, database.WithClock(clock), database.WithPlanObserver(func(inSQL bool) { lastInSQL = inSQL }))
		day := func(d int, h int) time.Time { return time.Date(2024, 2, d, h, 0, 0, 0, time.UTC) }
		slugs := []string{"a", "a-b", "a-c", "ab", "b1", "b10", "b2", "z", "2024-02-20", "x-9", "zz-top", "m"}
		for i, slug := range slugs {
			e := &content.Entry{Collection: "blog", Slug: slug, Data: validData(t, "blog", map[string]any{"title": strings.ToUpper(slug), "views": i % 4})}
			if i%3 == 0 {
				e.Status = content.StatusDraft
			}
			if i%4 != 3 {
				e.Date = day(19+i%3, 10*(i%2))
			}
			if i%2 == 0 {
				e.CreatedAt = day(20, 10) // Ties.
			}
			if err := store.Entries().Save(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "a"}); err != nil {
			t.Fatal(err)
		}
		all, err := store.Entries().Query(ctx, content.NewQuery("blog"))
		if err != nil || len(all) != len(slugs) {
			t.Fatalf("Query all = %d, %v", len(all), err)
		}
		someID := all[4].ID

		values := []any{
			"", "a", "A", "a ", "a-b", "ab", "b", "b10", "m", "z", "zz", "2024-02-20", "draft", "published", "Draft", "nope",
			content.StatusDraft, json.Number("5"), json.Number("abc"), 5, 2.5, true,
			someID, strings.ToLower(someID), someID[:10],
			day(20, 0), day(20, 10), day(19, 10).Add(500 * time.Millisecond), day(21, 0).Add(-time.Nanosecond),
			day(20, 10).In(time.FixedZone("x", 3600)), time.Time{},
			"2024-02-20T10:00:00", "2024-02-20T10:00:00.5Z", "2024-02-20T11:00:00+01:00", "2024-02-21",
			tick.Add(-3 * time.Second), tick.Add(time.Hour),
			[]string{"a", "m", "2024-02-20"}, []string{}, []any{"draft", 5, true}, []any{day(20, 10), "a"},
			[]any{"2024-02-20", day(19, 10)}, []any{day(19, 10).Add(time.Millisecond)}, []string{someID},
		}
		ops := []content.Op{content.Eq, content.Ne, content.In, content.Lt, content.Lte, content.Gt, content.Gte, content.Contains}
		fields := []string{"id", "slug", "status", "date", "created_at", "updated_at"}
		orders := [][]content.Order{
			nil,
			{{Field: "date"}},
			{{Field: "date", Dir: content.Desc}, {Field: "slug"}},
			{{Field: "status"}, {Field: "created_at", Dir: content.Desc}},
			{{Field: "updated_at", Dir: content.Desc}},
			{{Field: "slug", Dir: content.Desc}},
			{{Field: "views"}, {Field: "date"}},
		}
		pages := [][2]int{{0, 0}, {3, 0}, {2, 5}, {0, 4}, {1, 100}}

		var inSQL, inMemory int
		check := func(q content.EntryQuery) {
			t.Helper()
			if q.Validate() != nil {
				return
			}
			got, err := store.Entries().Query(ctx, q)
			if err != nil {
				t.Fatalf("%s: %v", describe(q), err)
			}
			if lastInSQL {
				inSQL++
			} else {
				inMemory++
			}
			want := q.Apply(all)
			if ids(got) != ids(want) {
				t.Errorf("%s:\ngot  %s\nwant %s", describe(q), slugList(got), slugList(want))
			}
			n, err := store.Entries().Count(ctx, q)
			unpaged := q
			unpaged.Limit, unpaged.Offset = 0, 0
			if w := len(unpaged.Apply(all)); err != nil || n != w {
				t.Errorf("%s: Count = %d, %v; want %d", describe(q), n, err, w)
			}
		}
		for _, field := range fields {
			for _, op := range ops {
				for _, v := range values {
					check(content.NewQuery("blog").Where(field, op, v))
				}
			}
		}
		for i, o := range orders {
			for _, p := range pages {
				for _, status := range []content.Status{"", content.StatusDraft} {
					q := content.NewQuery("blog").WithStatus(status).WithLimit(p[0]).WithOffset(p[1])
					q.Orders = o
					check(q)
					check(q.Where("date", content.Gte, "2024-02-20").Where("slug", content.Ne, "m"))
					check(q.Where(fields[i%len(fields)], content.In, []any{"a", day(20, 10), someID}))
					check(q.Where("title", content.Contains, "A"))
					check(q.Where("date", content.Eq, day(20, 10))) // A time: in memory for id and slug.
				}
			}
		}
		if inSQL < 400 || inMemory < 50 {
			t.Errorf("%d queries ran in SQL and %d in memory; the test should exercise both", inSQL, inMemory)
		}
	})
}

func ids(entries []*content.Entry) string {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.ID)
		b.WriteByte(' ')
	}
	return b.String()
}

func slugList(entries []*content.Entry) string {
	s := make([]string, len(entries))
	for i, e := range entries {
		s[i] = e.Slug
	}
	return "[" + strings.Join(s, " ") + "]"
}

func describe(q content.EntryQuery) string {
	var parts []string
	for _, c := range q.Conditions {
		parts = append(parts, fmt.Sprintf("%s %s %T(%v)", c.Field, c.Op, c.Value, c.Value))
	}
	return fmt.Sprintf("where [%s] status %q order %v limit %d offset %d", strings.Join(parts, "; "), q.Status, q.Orders, q.Limit, q.Offset)
}
