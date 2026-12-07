package database_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/database"
)

// TestDataQueriesRunInSQL checks which queries run entirely in SQL: those
// on data fields of the built-in types and on fields the blueprint does not
// define, searches, and orders, as long as the stored values are as
// Skriveri writes them; and that a stored value SQL cannot compare as Go
// does sends just the queries on that field to memory. Every answer is
// also checked against the evaluator.
func TestDataQueriesRunInSQL(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		day := func(m time.Month, d int) time.Time { return time.Date(2024, m, d, 0, 0, 0, 0, time.UTC) }
		for i, d := range []map[string]any{
			{"title": "Alpha post", "content": "Hello *world*", "featured": true, "category": "news", "tags": []any{"go", "cms"}, "published_on": "2024-01-10", "event_at": "2024-01-10T09:30:00Z", "views": 10},
			{"title": "Beta Ærlig", "featured": false, "category": "tips", "tags": []any{"laravel"}, "published_on": "2024-02-20", "views": 25},
			{"title": "gamma 50%", "tags": []any{}, "views": 5},
		} {
			data := validData(t, "blog", d)
			data["extra"] = []string{"x", "y"}[i%2]
			if err := store.Entries().Save(ctx, &content.Entry{Collection: "blog", Slug: fmt.Sprintf("e%d", i), Data: data}); err != nil {
				t.Fatal(err)
			}
		}
		check := func(q content.EntryQuery, wantSQL bool) {
			t.Helper()
			all, err := store.Entries().Query(ctx, content.NewQuery(q.Collection))
			if err != nil {
				t.Fatal(err)
			}
			got, err := store.Entries().Query(ctx, q)
			if err != nil {
				t.Fatalf("%s: %v", describe(q), err)
			}
			if inSQL != wantSQL {
				t.Errorf("%s: ran in SQL = %v, want %v", describe(q), inSQL, wantSQL)
			}
			if want := q.Apply(all); ids(got) != ids(want) {
				t.Errorf("%s:\ngot  %s\nwant %s", describe(q), slugList(got), slugList(want))
			}
			n, err := store.Entries().Count(ctx, q)
			if inSQL != wantSQL {
				t.Errorf("%s: Count ran in SQL = %v, want %v", describe(q), inSQL, wantSQL)
			}
			q.Limit, q.Offset = 0, 0
			if want := len(q.Apply(all)); err != nil || n != want {
				t.Errorf("%s: Count = %d, %v; want %d", describe(q), n, err, want)
			}
		}
		blog := content.NewQuery("blog")
		for _, q := range []content.EntryQuery{
			blog.Where("title", content.Eq, "Alpha post"),
			blog.Where("title", content.Ne, "Alpha post"),
			blog.Where("title", content.Lt, "Beta"),
			blog.Where("title", content.Contains, "a p"),
			blog.Where("title", content.In, []any{"gamma 50%", 5}),
			blog.Where("content", content.Contains, "*"),
			blog.Where("views", content.Gt, 9),
			blog.Where("views", content.Lte, 24.5),
			blog.Where("views", content.In, []any{5, int64(25)}),
			blog.Where("featured", content.Eq, true),
			blog.Where("featured", content.Ne, false),
			blog.Where("category", content.In, []string{"news", "tips"}),
			blog.Where("tags", content.Contains, "go"),
			blog.Where("tags", content.Eq, []string{"go", "cms"}),
			blog.Where("tags", content.In, []string{"laravel", "x"}),
			blog.Where("published_on", content.Gte, "2024-02-01"),
			blog.Where("published_on", content.Eq, day(1, 10)),
			blog.Where("event_at", content.Lt, day(1, 10).Add(10*time.Hour)),
			blog.Where("extra", content.Eq, "x"),
			blog.Where("nothing", content.Ne, 1),
			blog.OrderBy("views", content.Desc).OrderBy("title", content.Asc).WithLimit(2).WithOffset(1),
			blog.OrderBy("published_on", content.Desc),
			blog.OrderBy("featured", content.Asc).OrderBy("category", content.Desc),
			blog.WithSearch("ærlig"),
			blog.WithSearch("50%", "title", "content"),
			blog.WithSearch("%").Where("views", content.Gte, 5).OrderBy("title", content.Desc).WithLimit(1),
		} {
			check(q, true)
		}
		for _, q := range []content.EntryQuery{
			blog.Where("views", content.Eq, int64(1<<60)), // Beyond 2^53.
			blog.Where("title", content.Eq, day(1, 10)),   // A time and a text field.
			blog.OrderBy("tags", content.Asc),             // Lists are not ordered in SQL.
		} {
			check(q, false)
		}

		// A value Skriveri never writes, such as a number with a fraction
		// in an integer field or a date in another form, sends the queries
		// on that field to memory, and only those.
		odd := &content.Entry{Collection: "blog", Slug: "odd", Data: map[string]any{"title": "Odd", "views": 2.5, "published_on": "2024-03-01"}}
		if err := store.Entries().Save(ctx, odd); err != nil {
			t.Fatal(err)
		}
		check(blog.Where("views", content.Gt, 1), false)
		check(blog.OrderBy("views", content.Asc), false)
		check(blog.Where("published_on", content.Lt, "2024-02-01"), false)
		check(blog.Where("views", content.Gt, 1).WithStatus(content.StatusDraft), true) // The odd entry is published.
		check(blog.Where("title", content.Contains, "d"), true)
		check(blog.WithSearch("odd"), true)
	})
}
