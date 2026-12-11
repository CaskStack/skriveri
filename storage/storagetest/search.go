package storagetest

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// SearchBlueprint returns the blueprint of the "searchable" collection,
// whose text is nested in compound fields: a group with a group inside, a
// grid, and a replicator whose "columns" set holds a grid of groups, so
// text sits up to three compound fields deep. Beside the text are nested
// fields a search never matches: dates, numbers, toggles, a multiple
// select, terms, entries, and assets.
func SearchBlueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "searchable",
		Fields: []content.Field{
			{Handle: "title", Type: "text"},
			{Handle: "hero", Type: "group", Fields: []content.Field{
				{Handle: "heading", Type: "text"},
				{Handle: "count", Type: "integer"},
				{Handle: "kicker", Type: "group", Fields: []content.Field{
					{Handle: "label", Type: "text"},
					{Handle: "since", Type: "date"},
				}},
			}},
			{Handle: "cast", Type: "grid", Fields: []content.Field{
				{Handle: "actor", Type: "text"},
				{Handle: "roles", Type: "select", Config: map[string]any{"options": []any{"lead", "extra"}, "multiple": true}},
				{Handle: "born", Type: "date"},
			}},
			{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
				{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "markdown"}}},
				{Handle: "quote", Fields: []content.Field{
					{Handle: "who", Type: "text"},
					{Handle: "topics", Type: "terms", Config: map[string]any{"taxonomy": "topics"}},
					{Handle: "links", Type: "entries"},
				}},
				{Handle: "columns", Fields: []content.Field{
					{Handle: "cols", Type: "grid", Fields: []content.Field{
						{Handle: "cell", Type: "group", Fields: []content.Field{
							{Handle: "words", Type: "text"},
							{Handle: "files", Type: "assets"},
						}},
					}},
				}},
				{Handle: "teaser", Fields: []content.Field{
					{Handle: "kind", Type: "select", Config: map[string]any{"options": []any{"news", "tips"}}},
					{Handle: "live", Type: "toggle"},
				}},
			}},
		},
	}
}

// searchRows are the entries of the "searchable" collection, in canonical
// form.
func searchRows() map[string]map[string]any {
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	return map[string]map[string]any{
		"hero": {"title": "Plain", "hero": map[string]any{
			"heading": "Welcome to Ærøskøbing",
			"count":   int64(2024),
			"kicker":  map[string]any{"label": "Deep Kicker"},
		}},
		"grid": {"title": "Cast", "cast": []any{
			map[string]any{"actor": "Ingrid Bergman", "roles": []string{"lead"}, "born": day},
			map[string]any{"actor": "STRAßE"},
		}},
		"blocks": {"title": "Blocks", "blocks": []any{
			map[string]any{"type": "text", "body": "# Markdown body\n\nWith *emphasis*."},
			map[string]any{"type": "quote", "who": "Søren", "topics": []string{"zebra"}, "links": []string{"01ARZ3NDEKTSV4RRFFQ69G5FAV"}},
			map[string]any{"type": "columns", "cols": []any{
				map[string]any{"cell": map[string]any{"words": "Third level words", "files": []string{"picture.jpg"}}},
			}},
		}},
		"hidden": {"title": "Hidden", "blocks": []any{
			map[string]any{"type": "text", "enabled": false, "body": "Secret draft"},
			map[string]any{"type": "columns", "enabled": false, "cols": []any{
				map[string]any{"cell": map[string]any{"words": "Deep secret"}},
			}},
			map[string]any{"type": "teaser", "kind": "news", "live": true},
		}},
		"dated": {"title": "Dated", "hero": map[string]any{"heading": "", "kicker": map[string]any{"since": day}}},
		"none":  {"title": "Nothing nested"},
	}
}

// testSearchNested checks that a search over a compound field finds the
// text of the fields inside it at every depth, by the rule that applies at
// the top level (strings match; dates, numbers, toggles, and lists never
// do), ignoring case, Unicode included; that text in a hidden set matches
// only with SearchHidden; and that a set's handle is not text. Every
// answer is also compared with the evaluator's.
func testSearchNested(t *testing.T, s *suite) {
	if err := s.store.Blueprints().Save(s.ctx, SearchBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Collections().Save(s.ctx, &content.Collection{Handle: "searchable", Blueprint: "searchable"}); err != nil {
		t.Fatal(err)
	}
	rows := searchRows()
	for _, slug := range []string{"hero", "grid", "blocks", "hidden", "dated", "none"} {
		if err := s.entries().Save(s.ctx, &content.Entry{Collection: "searchable", Slug: slug, Data: rows[slug]}); err != nil {
			t.Fatalf("saving searchable/%s: %v", slug, err)
		}
	}
	all, err := s.entries().Query(s.ctx, content.NewQuery("searchable"))
	if err != nil || len(all) != 6 {
		t.Fatalf("Query = %d entries, %v", len(all), err)
	}

	nested := []string{"title", "hero", "cast", "blocks"}
	for _, tc := range []struct {
		text   string
		fields []string
		hidden bool
		want   string
	}{
		// Each kind of compound field, and depth.
		{"ærøskøbing", nested, false, "hero"},
		{"ÆRØSKØBING", nested, false, "hero"},
		{"deep kicker", nested, false, "hero"},
		{"bergman", nested, false, "grid"},
		{"straße", nested, false, "grid"},
		{"strasse", nested, false, ""},
		{"*emphasis*", nested, false, "blocks"},
		{"SØREN", nested, false, "blocks"},
		{"third level", nested, false, "blocks"},
		{"news", nested, false, "hidden"},
		// Only in the field asked for.
		{"bergman", []string{"hero", "blocks"}, false, ""},
		{"bergman", nil, false, ""},
		{"deep", []string{"hero"}, false, "hero"},
		{"deep", []string{"hero"}, true, "hero"},
		{"deep", []string{"blocks"}, true, "hidden"},
		// Hidden sets, at any depth.
		{"secret", nested, false, ""},
		{"secret", nested, true, "hidden"},
		{"deep secret", []string{"blocks"}, true, "hidden"},
		{"deep", nested, true, "hero hidden"},
		// Not text: nested terms, entries, assets, multiple selects,
		// dates, numbers, and toggles, and a set's handle.
		{"zebra", nested, true, ""},
		{"01arz3", nested, true, ""},
		{"picture", nested, true, ""},
		{"lead", nested, true, ""},
		{"2024", nested, true, ""},
		{"true", nested, true, ""},
		{"columns", nested, true, ""},
		{"teaser", nested, true, ""},
		// One string at a time: a phrase never spans two.
		{"ærøskøbing deep", nested, true, ""},
		{"ærøskøbing\x1fdeep", nested, true, ""},
		{"bergman\x1fstraße", []string{"cast"}, true, ""},
		{"words\nsecret", nested, true, ""},
	} {
		q := content.NewQuery("searchable").WithSearch(tc.text, tc.fields...).WithSearchHidden(tc.hidden).OrderBy(content.AttrSlug, content.Desc)
		got, err := s.entries().Query(s.ctx, q)
		if err != nil {
			t.Fatalf("%s: %v", describeQuery(q), err)
		}
		if strings.Join(slugs(got), " ") != reverseWords(tc.want) {
			t.Errorf("%s: got %v, want [%s]", describeQuery(q), slugs(got), tc.want)
		}
		s.checkQuery(t, all, q)
		s.checkQuery(t, all, q.WithLimit(1).WithOffset(1))
		s.checkQuery(t, all, q.Where("title", content.Ne, "Plain").WithStatus(content.StatusPublished))
	}
}

// reverseWords returns words in reverse order, as a query ordered by slug
// descending lists the slugs of a want written in ascending order.
func reverseWords(words string) string {
	f := strings.Fields(words)
	for i, j := 0, len(f)-1; i < j; i, j = i+1, j-1 {
		f[i], f[j] = f[j], f[i]
	}
	return strings.Join(f, " ")
}

// testSearchReindex checks the optional storage.EntryReindexer: a driver
// that has one brings its index up to date without changing what any
// search finds, and reports an unknown collection.
func testSearchReindex(t *testing.T, s *suite) {
	re, ok := s.entries().(storage.EntryReindexer)
	if !ok {
		t.Fatalf("%T does not implement storage.EntryReindexer", s.entries())
	}
	if err := s.store.Blueprints().Save(s.ctx, SearchBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Collections().Save(s.ctx, &content.Collection{Handle: "searchable", Blueprint: "searchable"}); err != nil {
		t.Fatal(err)
	}
	rows := searchRows()
	for _, slug := range []string{"hero", "blocks", "hidden"} {
		if err := s.entries().Save(s.ctx, &content.Entry{Collection: "searchable", Slug: slug, Data: rows[slug]}); err != nil {
			t.Fatalf("saving searchable/%s: %v", slug, err)
		}
	}
	find := func(text string) string {
		q := content.NewQuery("searchable").WithSearch(text, "hero", "blocks").WithSearchHidden(true).OrderBy(content.AttrSlug, content.Asc)
		got, err := s.entries().Query(s.ctx, q)
		if err != nil {
			t.Fatalf("search %q: %v", text, err)
		}
		return strings.Join(slugs(got), " ")
	}
	check := func(when string) {
		t.Helper()
		for text, want := range map[string]string{"ærøskøbing": "hero", "third level": "blocks", "deep secret": "hidden", "absent": ""} {
			if got := find(text); got != want {
				t.Errorf("%s: search %q found [%s], want [%s]", when, text, got, want)
			}
		}
	}
	check("before")
	if n, err := re.Reindex(s.ctx, "searchable"); err != nil || n != 0 {
		t.Errorf("Reindex of an up-to-date collection = %d, %v; want 0 changed, no error", n, err)
	}
	if n, err := re.Reindex(s.ctx, ""); err != nil || n != 0 {
		t.Errorf("Reindex of every collection = %d, %v; want 0 changed, no error", n, err)
	}
	check("after")

	// A blueprint that changes a compound field leaves older rows stale
	// for a driver with an index; Reindex catches it up and nothing a
	// search finds changes.
	bp := SearchBlueprint()
	bp.Fields[1].Fields = append(bp.Fields[1].Fields, content.Field{Handle: "extra", Type: "text"})
	if err := s.store.Blueprints().Save(s.ctx, bp); err != nil {
		t.Fatal(err)
	}
	check("blueprint changed")
	if n, err := re.Reindex(s.ctx, "searchable"); err != nil || n < 0 {
		t.Errorf("Reindex after a blueprint change = %d, %v", n, err)
	}
	check("reindexed")
	if n, err := re.Reindex(s.ctx, "searchable"); err != nil || n != 0 {
		t.Errorf("a second Reindex = %d, %v; want 0 changed", n, err)
	}

	var nf *storage.NotFoundError
	if _, err := re.Reindex(s.ctx, "nowhere"); !errors.As(err, &nf) {
		t.Errorf("Reindex of an unknown collection = %v, want a *storage.NotFoundError", err)
	}
}

// testSearchKeptSet checks an entry that holds a set whose type left the
// blueprint (see content.Blueprint.ValidateKeeping): the entry is found by
// the text of its known sets, and the unknown set, which the blueprint no
// longer describes and the site never shows, is never matched, hidden or
// not, in a memory search or an index.
func testSearchKeptSet(t *testing.T, s *suite) {
	if err := s.store.Blueprints().Save(s.ctx, SearchBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Collections().Save(s.ctx, &content.Collection{Handle: "searchable", Blueprint: "searchable"}); err != nil {
		t.Fatal(err)
	}
	if err := s.entries().Save(s.ctx, &content.Entry{Collection: "searchable", Slug: "kept", Data: map[string]any{
		"title": "Kept",
		"blocks": []any{
			map[string]any{"type": "text", "body": "Known words"},
			map[string]any{"type": "video", "url": "https://phantom.example/v", "caption": "Phantom caption", "meta": map[string]any{"note": "phantomnested"}},
			map[string]any{"type": "video", "enabled": false, "caption": "Hidden phantom"},
			map[string]any{"type": "text", "enabled": false, "body": "Hidden known"},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.entries().Save(s.ctx, &content.Entry{Collection: "searchable", Slug: "other", Data: map[string]any{"title": "Other"}}); err != nil {
		t.Fatal(err)
	}
	all, err := s.entries().Query(s.ctx, content.NewQuery("searchable"))
	if err != nil || len(all) != 2 {
		t.Fatalf("Query = %d entries, %v", len(all), err)
	}
	for _, tc := range []struct {
		text   string
		hidden bool
		want   string
	}{
		{"known words", false, "kept"},
		{"known words", true, "kept"},
		{"hidden known", false, ""},
		{"hidden known", true, "kept"},
		{"phantom", false, ""},
		{"phantom", true, ""},
		{"phantomnested", true, ""},
		{"example", true, ""},
		{"video", true, ""},
	} {
		q := content.NewQuery("searchable").WithSearch(tc.text, "title", "blocks").WithSearchHidden(tc.hidden)
		got, err := s.entries().Query(s.ctx, q)
		if err != nil {
			t.Fatalf("%s: %v", describeQuery(q), err)
		}
		if strings.Join(slugs(got), " ") != tc.want {
			t.Errorf("%s: got %v, want [%s]", describeQuery(q), slugs(got), tc.want)
		}
		s.checkQuery(t, all, q)
	}
	if re, ok := s.entries().(storage.EntryReindexer); ok {
		if n, err := re.Reindex(s.ctx, "searchable"); err != nil || n != 0 {
			t.Errorf("Reindex = %d, %v; the index already held what a search reads", n, err)
		}
	}
}
