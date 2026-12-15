package storagetest

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

// MatrixBlueprint returns the blueprint of the collections the query
// matrix runs on: one field of every built-in type, the compound ones
// (group, grid, replicator) included.
func MatrixBlueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "matrix",
		Fields: []content.Field{
			{Handle: "title", Type: "text"},
			{Handle: "notes", Type: "textarea"},
			{Handle: "body", Type: "markdown"},
			{Handle: "flag", Type: "toggle"},
			{Handle: "kind", Type: "select", Config: map[string]any{"options": []any{"a", "b", "B", "c"}}},
			{Handle: "tags", Type: "select", Config: map[string]any{"options": []any{"a", "b", "go", "cms", "%"}, "multiple": true}},
			{Handle: "day", Type: "date"},
			{Handle: "at", Type: "date", Config: map[string]any{"time": true}},
			{Handle: "count", Type: "integer"},
			{Handle: "handle", Type: "slug"},
			{Handle: "refs", Type: "entries"},
			{Handle: "files", Type: "assets"},
			{Handle: "topics", Type: "terms", Config: map[string]any{"taxonomy": "topics"}},
			{Handle: "form", Type: "form"},
			{Handle: "place", Type: "group", Fields: []content.Field{{Handle: "city", Type: "text"}, {Handle: "on", Type: "date"}}},
			{Handle: "lines", Type: "grid", Fields: []content.Field{{Handle: "actor", Type: "text"}, {Handle: "n", Type: "integer"}}},
			{Handle: "parts", Type: "replicator", Sets: []content.FieldSet{
				{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "markdown"}}},
				{Handle: "quote", Fields: []content.Field{{Handle: "who", Type: "text"}, {Handle: "tags", Type: "select", Config: map[string]any{"options": []any{"a", "b"}, "multiple": true}}}},
			}},
		},
	}
}

// matrixCompoundFields are the compound fields of MatrixBlueprint.
func matrixCompoundFields() []string { return []string{"place", "lines", "parts"} }

// withCompound adds compound values to some of the matrix's rows, so every
// query on the other fields also runs over entries that hold them. odd
// adds values that do not match the blueprint.
func withCompound(rows []matrixRow, odd bool) []matrixRow {
	values := map[string]map[string]any{
		"alpha": {
			"place": map[string]any{"city": "Oslo", "on": matrixDay(1, 10, 0)},
			"lines": []any{map[string]any{"actor": "A", "n": int64(1)}, map[string]any{"actor": "B"}},
			"parts": []any{map[string]any{"type": "text", "body": "a"}, map[string]any{"type": "quote", "enabled": false, "who": "Oslo", "tags": []string{"a"}}},
		},
		"beta":  {"place": map[string]any{"city": "Bergen"}, "lines": []any{map[string]any{"actor": "A", "n": int64(1)}}},
		"gamma": {"place": map[string]any{}, "lines": []any{}, "parts": []any{}},
		"delta": {"parts": []any{map[string]any{"type": "quote", "who": "a"}}},
		"theta": {"place": map[string]any{"city": "Oslo"}, "lines": []any{map[string]any{"n": int64(-2)}}},
	}
	if odd {
		values["iota"] = map[string]any{"place": "Oslo", "lines": map[string]any{"actor": "A"}, "parts": []any{map[string]any{"type": "nope"}}}
		values["eta"] = map[string]any{"place": []string{"a"}, "lines": []any{"a", int64(1)}, "parts": "Oslo"}
		values["zeta"] = map[string]any{"place": map[string]any{"city": int64(1), "unknown": true}, "lines": []any{map[string]any{"n": "x"}}, "parts": []any{map[string]any{"type": "text"}}}
	}
	for i, r := range rows {
		for k, v := range values[r.slug] {
			r.data[k] = v
		}
		rows[i] = r
	}
	return rows
}

// matrixRow is one entry of the query matrix. Data is saved as it is, not
// validated, so a row can hold what an older blueprint, a hand-edited
// file, or another tool left: Save does not validate data.
type matrixRow struct {
	slug   string
	status content.Status
	date   time.Time
	data   map[string]any
}

func matrixDay(m time.Month, d, h int) time.Time { return time.Date(2024, m, d, h, 0, 0, 0, time.UTC) }

// matrixRows are the entries of the "matrix" collection: values as
// SaveEntry stores them (normalised by the blueprint), and in the fields
// the blueprint does not define ("extra", "other"), values of every kind
// that SQL compares as Go does.
func matrixRows() []matrixRow {
	return withCompound(matrixPlainRows(), false)
}

// matrixPlainRows are matrixRows without their compound values.
func matrixPlainRows() []matrixRow {
	return []matrixRow{
		{"alpha", "", matrixDay(1, 10, 0), map[string]any{"title": "Alpha", "notes": "first\nline", "body": "# Alpha\n\nBody", "flag": true, "kind": "a", "tags": []string{"go", "cms"}, "day": matrixDay(1, 10, 0), "at": matrixDay(1, 10, 9), "count": int64(12), "handle": "alpha-one", "form": "contact", "topics": []string{"go", "laravel-go"}, "extra": "a", "other": int64(1)}},
		{"beta", content.StatusDraft, matrixDay(2, 20, 0), map[string]any{"title": "beta", "body": "beta body", "flag": false, "kind": "b", "tags": []string{"a"}, "day": matrixDay(2, 20, 0), "at": matrixDay(2, 20, 0), "count": int64(5), "form": "contact", "topics": []string{"go"}, "extra": int64(12), "other": "1"}},
		{"gamma", "", time.Time{}, map[string]any{"title": "50% off_sale", "kind": "B", "tags": []string{}, "topics": []string{}, "day": matrixDay(2, 20, 0), "count": int64(-3), "extra": true, "other": []string{"a", "b"}}},
		{"delta", "", matrixDay(3, 1, 0), map[string]any{"title": `Back\slash "quoted" 'single'`, "flag": true, "tags": []string{"%", "b"}, "at": matrixDay(3, 1, 12), "count": int64(12), "extra": []string{"a", "b"}, "other": map[string]any{"k": "v"}}},
		{"epsilon", content.StatusDraft, matrixDay(1, 10, 0), map[string]any{"title": "ÆRLIG Ærlig æble", "notes": "Æ", "kind": "c", "count": int64(0), "extra": []string{}, "other": false}},
		{"zeta", "", matrixDay(5, 5, 0), map[string]any{"title": "Straße İstanbul 🎉", "body": "ß", "flag": false, "kind": "a", "tags": []string{"go"}, "day": matrixDay(5, 5, 0), "at": matrixDay(5, 5, 23), "count": int64(9007199254740992), "extra": "B", "other": "a"}},
		{"eta", "", matrixDay(1, 10, 0), map[string]any{"title": "", "flag": true, "kind": "b", "count": int64(5), "handle": "x", "extra": "", "other": int64(-7)}},
		{"theta", "", matrixDay(6, 1, 0), map[string]any{"title": "a ", "notes": "a", "tags": []string{"b", "a"}, "day": matrixDay(6, 1, 0), "count": int64(12), "refs": []string{"01ARZ3NDEKTSV4RRFFQ69G5FAV"}, "files": []string{"a.jpg", "b/c.png"}, "form": "survey_2", "topics": []string{"cms", "go"}, "extra": "a ", "other": int64(1)}},
		{"iota", "", time.Time{}, map[string]any{"extra": "alpha", "other": true}},
	}
}

// matrixOddRows are the entries of the "odd" collection: the same, plus
// values Skriveri never writes itself but a store can hold, such as a date
// field written as "2024-01-10", a number with a fraction, or a list of
// mixed kinds.
func matrixOddRows() []matrixRow {
	rows := withCompound(matrixPlainRows(), true)
	return append(rows,
		matrixRow{"odd-date", "", time.Time{}, map[string]any{"title": "Odd date", "day": "2024-01-10", "at": "2024-02-20T10:00:00+01:00", "count": "12", "topics": "Go Lang", "extra": 2.5, "other": []any{"a", int64(1)}}},
		matrixRow{"odd-text", "", time.Time{}, map[string]any{"title": "Odd\r\ntext", "body": "Line\r\nbreak\n\n", "day": "not a date", "at": "2024-02-30T00:00:00Z", "count": 12.0, "flag": "true", "topics": []any{"Go", "go"}, "extra": float64(1 << 60), "other": []any{true}}},
		matrixRow{"odd-kind", "", time.Time{}, map[string]any{"title": int64(7), "kind": "zz", "tags": []any{"a", int64(2)}, "day": "2024-01-10T05:00:00Z", "count": 2.5, "topics": []any{"a", "a", int64(3)}, "extra": []any{[]any{"a"}}, "other": nil}},
	)
}

// matrixValues are the values the matrix compares fields with: every kind,
// the corner cases of each, and characters that SQL treats specially.
func matrixValues() []any {
	return []any{
		"", "a", "A", "B", "a ", "alpha", "%", "_", `\`, "'", "Æ", "æ",
		"2024-01-10", "2024-02-20T00:00:00Z", "2024-01-10T09:00:00", "12",
		0, 5, 12, 12.0, 12.5, -3, int64(9007199254740992), int64(1 << 60), uint8(5), math.Inf(1),
		json.Number("12"), json.Number("abc"),
		true, false,
		matrixDay(1, 10, 0), matrixDay(1, 10, 9), matrixDay(2, 20, 0).Add(500 * time.Millisecond), matrixDay(2, 20, 1).In(time.FixedZone("x", 3600)),
		[]string{}, []string{"a"}, []string{"go", "cms"}, []string{"cms", "go"}, []any{"a", 12}, []any{true, "b"},
		[]any{matrixDay(1, 10, 0), "%"}, []any{[]any{"a"}},
		map[string]any{"k": "v"}, content.Status("draft"),
	}
}

// matrixFields are the fields the matrix filters on in the "matrix"
// collection: one of each field type, fields the blueprint does not define
// (holding values of every kind, or none), and attributes.
func matrixFields() []string {
	return []string{"title", "body", "flag", "kind", "tags", "day", "at", "count", "files", "topics", "form", "extra", "other", "missing", "slug", "date"}
}

// matrixOddFields are the fields the matrix filters on in the "odd"
// collection, each of which has values SQL cannot handle in some row.
func matrixOddFields() []string {
	return []string{"title", "body", "flag", "tags", "day", "at", "count", "topics", "extra", "other"}
}

// matrixSearches are the search texts the matrix tries.
func matrixSearches() []string {
	return []string{
		"", "  ", "a", "A", "alpha", " ALPHA ", "%", "_", `\`, "'", `"`, "50%", "off_", "%_", `k\s`, `"quoted"`, "'single'",
		"æ", "Æ", "ærlig", "ÆRLIG", "STRASSE", "straße", "STRAßE", "i̇stanbul", "İSTANBUL", "🎉", "a b", "body", "x", "-", "2024",
		"oslo", "bergen", "a\x1fb", "text", "quote",
	}
}

// matrixOrders are the orders the matrix tries.
func matrixOrders() [][]content.Order {
	var out [][]content.Order
	for _, f := range []string{"title", "flag", "kind", "day", "at", "count", "extra", "other", "tags", "topics", "form", "missing", "body"} {
		out = append(out, []content.Order{{Field: f}}, []content.Order{{Field: f, Dir: content.Desc}})
	}
	return append(out,
		[]content.Order{{Field: "kind"}, {Field: "count", Dir: content.Desc}},
		[]content.Order{{Field: "day", Dir: content.Desc}, {Field: "title"}},
		[]content.Order{{Field: "status"}, {Field: "extra", Dir: content.Desc}},
		[]content.Order{{Field: "flag", Dir: content.Desc}, {Field: "date"}},
	)
}

// saveMatrix creates the collections "matrix" and "odd" and their entries.
func (s *suite) saveMatrix(t *testing.T) {
	t.Helper()
	if err := s.store.Blueprints().Save(s.ctx, MatrixBlueprint()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"matrix", "odd"} {
		if err := s.store.Collections().Save(s.ctx, &content.Collection{Handle: c, Blueprint: "matrix"}); err != nil {
			t.Fatal(err)
		}
	}
	created := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for c, rows := range map[string][]matrixRow{"matrix": matrixRows(), "odd": matrixOddRows()} {
		for i, r := range rows {
			e := &content.Entry{Collection: c, Slug: r.slug, Status: r.status, Date: r.date, Data: r.data}
			if i%3 == 0 {
				e.CreatedAt = created // Ties, broken by ID.
			}
			if err := s.entries().Save(s.ctx, e); err != nil {
				t.Fatalf("saving %s/%s: %v", c, r.slug, err)
			}
		}
	}
}

// checkQuery checks that the store's Query and Count answer q as the
// evaluator does on all, the collection's entries as the store reads them.
func (s *suite) checkQuery(t *testing.T, all []*content.Entry, q content.EntryQuery) {
	t.Helper()
	if q.Validate() != nil {
		return
	}
	got, err := s.entries().Query(s.ctx, q)
	if err != nil {
		t.Errorf("%s: Query: %v", describeQuery(q), err)
		return
	}
	bp := s.blueprintOf(t, q.Collection)
	want := q.ApplyWith(all, s.types, bp)
	if ids(got) != ids(want) {
		t.Errorf("%s:\ngot  %v\nwant %v", describeQuery(q), slugs(got), slugs(want))
	}
	n, err := s.entries().Count(s.ctx, q)
	unpaged := q
	unpaged.Limit, unpaged.Offset = 0, 0
	if w := len(unpaged.ApplyWith(all, s.types, bp)); err != nil || n != w {
		t.Errorf("%s: Count = %d, %v; want %d", describeQuery(q), n, err, w)
	}
}

// blueprintOf returns the blueprint of a collection, which the evaluator
// needs to search inside compound fields, or nil when there is none.
func (s *suite) blueprintOf(t *testing.T, collection string) *content.Blueprint {
	t.Helper()
	c, err := s.store.Collections().Find(s.ctx, collection)
	if err != nil {
		return nil
	}
	bp, err := s.store.Blueprints().Find(s.ctx, c.BlueprintHandle())
	if err != nil {
		return nil
	}
	return bp
}

func ids(entries []*content.Entry) string {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.ID)
		b.WriteByte(' ')
	}
	return b.String()
}

func describeQuery(q content.EntryQuery) string {
	var parts []string
	for _, c := range q.Conditions {
		parts = append(parts, fmt.Sprintf("%s %s %T(%#v)", c.Field, c.Op, c.Value, c.Value))
	}
	out := fmt.Sprintf("%s where [%s] status %q order %v limit %d offset %d", q.Collection, strings.Join(parts, "; "), q.Status, q.Orders, q.Limit, q.Offset)
	if q.Search != "" {
		out += fmt.Sprintf(" search %q in %v", q.Search, q.SearchFields)
		if q.FullText {
			out += " whole words"
		}
		if q.SearchHidden {
			out += " with hidden sets"
		}
	}
	return out
}

// testQueryMatrix runs every operator with values of every kind against
// fields of every type, present and missing, and every order with pages,
// and compares each answer with the evaluator's on the same entries.
func testQueryMatrix(t *testing.T, s *suite) {
	s.saveMatrix(t)
	ops := []content.Op{content.Eq, content.Ne, content.In, content.Lt, content.Lte, content.Gt, content.Gte, content.Contains}
	for _, c := range []string{"matrix", "odd"} {
		t.Run(c, func(t *testing.T) {
			all, err := s.entries().Query(s.ctx, content.NewQuery(c))
			if err != nil {
				t.Fatal(err)
			}
			fields, values := matrixFields(), matrixValues()
			if c == "odd" {
				fields = matrixOddFields()
			}
			for _, field := range fields {
				for _, op := range ops {
					for i, v := range values {
						if (op == content.Lte || op == content.Gt) && i%2 == 1 {
							continue // lt and gte try every value; these, half.
						}
						s.checkQuery(t, all, content.NewQuery(c).Where(field, op, v))
					}
				}
			}
			pages := [][2]int{{0, 0}, {3, 0}, {2, 3}, {0, 5}, {4, 100}}
			for i, o := range matrixOrders() {
				p := pages[i%len(pages)]
				q := content.NewQuery(c).WithLimit(p[0]).WithOffset(p[1])
				q.Orders = o
				s.checkQuery(t, all, q)
				s.checkQuery(t, all, q.WithLimit(0).WithOffset(0))
				s.checkQuery(t, all, q.WithStatus(content.StatusPublished).Where("count", content.Gte, 0))
				s.checkQuery(t, all, q.Where("title", content.Ne, "beta").WithSearch("a"))
			}
		})
	}
}

// testSearch checks free-text search: it ignores case, Unicode included,
// treats SQL's special characters as text, searches the fields asked for,
// and combines with conditions, orders, and pages.
func testSearch(t *testing.T, s *suite) {
	s.saveMatrix(t)
	fieldSets := [][]string{nil, {"title"}, {"slug"}, {"title", "notes", "body"}, {"kind"}, {"handle", "extra"}, {"tags"}, {"day", "at"}, {"id"}, {"status"}, {"created_at"}, {"count"}, {"missing"}, {"place"}, {"lines"}, {"parts"}, {"title", "place", "lines", "parts"}}
	for _, c := range []string{"matrix", "odd"} {
		t.Run(c, func(t *testing.T) {
			all, err := s.entries().Query(s.ctx, content.NewQuery(c))
			if err != nil {
				t.Fatal(err)
			}
			for _, fields := range fieldSets {
				for _, text := range matrixSearches() {
					q := content.NewQuery(c).WithSearch(text, fields...)
					s.checkQuery(t, all, q)
					s.checkQuery(t, all, q.WithSearchHidden(true))
				}
			}
			for _, text := range []string{"a", "æ", "%"} {
				q := content.NewQuery(c).WithSearch(text).OrderBy("title", content.Desc)
				s.checkQuery(t, all, q.WithLimit(2).WithOffset(1))
				s.checkQuery(t, all, q.WithStatus(content.StatusPublished).Where("count", content.Gt, 0))
			}
			s.checkQuery(t, all, content.NewQuery(c).WithSearch("1", "id"))
			// Include noncanonical values, explicit field selections and a
			// sort on lists that requires the evaluator even on indexed rows.
			for _, text := range []string{"oslo a", "ÆRLIG æble", "Odd text", "off_sale", "2024", "body", "a"} {
				q := content.NewQuery(c).WithFullText(true).WithSearch(text, "title", "place", "lines", "parts", "body", "day")
				s.checkQuery(t, all, q)
				s.checkQuery(t, all, q.WithSearchHidden(true).OrderBy("tags", content.Asc).WithOffset(1).WithLimit(2))
			}
		})
	}

	// What SearchEntries relies on: the title or slug, ignoring case, as
	// one phrase.
	for _, tc := range []struct{ text, want string }{
		{"ALPHA", "alpha"}, // Not iota, whose "extra" is "alpha": by default only the title and slug.
		{"ærlig", "epsilon"},
		{"50%", "gamma"},
		{"%", "gamma"},
		{"_", "gamma"},
		{`\`, "delta"},
		{"'single'", "delta"},
		{"eta", "beta zeta eta theta"},
		{"strasse", ""},
		{"ße", "zeta"},
		{"  et ", "beta zeta eta theta"},
		{"lpha e", ""},
	} {
		got, err := s.entries().Query(s.ctx, content.NewQuery("matrix").WithSearch(tc.text))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(slugs(got), " ") != tc.want {
			t.Errorf("search %q: got %v, want [%s]", tc.text, slugs(got), tc.want)
		}
	}
}
