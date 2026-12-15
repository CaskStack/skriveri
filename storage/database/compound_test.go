package database_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// compoundJSON is storagetest.CompoundData as the data column holds it on
// SQLite: keys sorted at every depth, times in UTC as RFC 3339.
const compoundJSON = `{"address":{"city":"Oslo","street":"123 Main Street"},"blocks":[{"body":"Let's talk about the show.","type":"text"},{"caption":"The Night Manager","photo":["night-manager.jpg"],"type":"image"},{"enabled":false,"form":"newsletter","type":"signup"},{"free":false,"level":"expert","name":"2024-05-01","seats":120,"sessions":[{"at":"2024-05-01T16:30:00Z","minutes":90,"title":"Opening"},{"at":"2024-05-02T10:00:00Z","minutes":45,"title":"null"}],"starts_at":"2024-05-01T16:30:00Z","starts_on":"2024-05-01T00:00:00Z","topics":["go","yes","123"],"type":"event"},{"name":"Later","type":"event","venue":{"name":"Hall","opened_on":"1999-12-31T00:00:00Z"}}],"cast":[{"actor":"Mark Hamill","character":"Luke Skywalker"},{"actor":"yes","character":"123"}],"title":"The show"}`

// configureStructured adds the "structured" collection to store.
func configureStructured(t testing.TB, ctx context.Context, store storage.Store) {
	t.Helper()
	if err := store.Blueprints().Save(ctx, storagetest.CompoundBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := store.Collections().Save(ctx, &content.Collection{Handle: "structured", Blueprint: "structured"}); err != nil {
		t.Fatal(err)
	}
}

// TestCompoundEncoding checks the data column of an entry with compound
// values: canonical JSON, the same bytes whatever form equal values come
// in, and no write when a save changes nothing.
func TestCompoundEncoding(t *testing.T) {
	// The encoding, independent of the database.
	zone := time.FixedZone("x", -3*3600)
	inputs := storagetest.CompoundData()
	event := inputs["blocks"].([]any)[3].(map[string]any)
	event["starts_at"] = event["starts_at"].(time.Time).In(zone).Add(400 * time.Millisecond)
	event["sessions"] = []map[string]any{
		event["sessions"].([]any)[0].(map[string]any),
		{"title": "null", "at": time.Date(2024, 5, 2, 7, 0, 0, 0, zone), "minutes": int64(45)},
	}
	for name, data := range map[string]map[string]any{"canonical": storagetest.CompoundData(), "inputs": inputs} {
		got, err := database.EncodeData(data)
		if err != nil || got != compoundJSON {
			t.Errorf("%s: encoded as %v\n%s\nwant\n%s", name, err, got, compoundJSON)
		}
	}
	// Times in other kinds of maps and lists are prepared too.
	for _, v := range []any{
		map[string][]any{"a": {time.Date(2024, 1, 1, 3, 0, 0, 5, time.FixedZone("y", 3600))}},
		[][]time.Time{{time.Date(2024, 1, 1, 3, 0, 0, 5, time.FixedZone("y", 3600))}},
	} {
		got, err := database.EncodeData(map[string]any{"x": v})
		if err != nil || !strings.Contains(got, `"2024-01-01T02:00:00Z"`) {
			t.Errorf("%T encoded as %s, %v", v, got, err)
		}
	}

	var w *writes
	dialectsWith(t, func() db.Config { w = &writes{}; return db.Config{Listener: w.listen} }, func(t *testing.T, ctx context.Context, conn *db.DB) {
		store := newStore(t, ctx)
		configureStructured(t, ctx, store)
		e := &content.Entry{Collection: "structured", Slug: "page", Data: storagetest.CompoundData()}
		if err := store.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		stored, err := db.SelectOne[string](ctx, "select data from "+database.Table+" where id = ?", e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := database.DecodeAndEncode(stored); err != nil || again != compoundJSON {
			t.Errorf("stored data, decoded and encoded again:\n%s\nwant\n%s (%v)", again, compoundJSON, err)
		}
		if t.Name() == "TestCompoundEncoding/sqlite" && stored != compoundJSON {
			t.Errorf("stored data:\n%s\nwant\n%s", stored, compoundJSON)
		}
		before := w.count()
		for _, data := range []map[string]any{storagetest.CompoundData(), inputs} {
			found, err := store.Entries().Find(ctx, e.ID)
			if err != nil {
				t.Fatal(err)
			}
			found.Data = data
			if err := store.Entries().Save(ctx, found); err != nil {
				t.Fatal(err)
			}
			if !found.UpdatedAt.Equal(e.UpdatedAt) {
				t.Errorf("an unchanged save changed UpdatedAt")
			}
		}
		if n := w.count() - before; n != 0 {
			t.Errorf("saving unchanged compound values ran %d writes, want 0", n)
		}
		// The search column holds the top-level strings, and each
		// compound field's strings at every depth, lowercased and joined,
		// those in hidden sets apart, with the fingerprint of the field's
		// definition: nested dates, numbers, toggles, and lists are not
		// text, nor is a set's type.
		search, err := db.SelectOne[string](ctx, "select search from "+database.Table+" where id = ?", e.ID)
		var index map[string]any
		if err == nil {
			err = json.Unmarshal([]byte(search), &index)
		}
		for _, f := range []string{"address", "cast", "blocks", "hours", "seo"} {
			if fp, _ := index[f+":fp"].(string); len(fp) != 16 {
				t.Errorf("search column: %s has no fingerprint: %q", f, fp)
			}
			delete(index, f+":fp")
		}
		want := map[string]any{
			"title":         "the show",
			"address":       "123 main street\x1foslo",
			"cast":          "mark hamill\x1fluke skywalker\x1fyes\x1f123",
			"blocks":        "let's talk about the show.\x1fthe night manager\x1f2024-05-01\x1fexpert\x1fopening\x1fnull\x1flater\x1fhall",
			"blocks:hidden": "newsletter",
		}
		if err != nil || !reflect.DeepEqual(index, want) {
			t.Errorf("search column: %s, %v", search, err)
		}
	})
}

// TestCompoundQueriesRunInMemory checks that a condition or order on a
// compound field runs in memory with the evaluator, while other queries on
// entries holding compound values still run in SQL.
func TestCompoundQueriesRunInMemory(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		var inSQL bool
		store := newStore(t, ctx, database.WithPlanObserver(func(b bool) { inSQL = b }))
		configureStructured(t, ctx, store)
		for i, title := range []string{"Alpha", "Beta", "Gamma"} {
			data := storagetest.CompoundData()
			data["title"] = title
			if i == 1 {
				data["address"] = map[string]any{"city": "Bergen"}
				delete(data, "blocks")
			}
			if i == 2 {
				data["address"] = "hand edited"
				data["cast"] = []any{}
			}
			if err := store.Entries().Save(ctx, &content.Entry{Collection: "structured", Slug: strings.ToLower(title), Data: data}); err != nil {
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
			bp := storagetest.CompoundBlueprint()
			types := content.NewFieldTypes()
			if want := q.ApplyWith(all, types, bp); ids(got) != ids(want) {
				t.Errorf("%s:\ngot  %s\nwant %s", describe(q), slugList(got), slugList(want))
			}
			n, err := store.Entries().Count(ctx, q)
			if inSQL != wantSQL {
				t.Errorf("%s: Count ran in SQL = %v, want %v", describe(q), inSQL, wantSQL)
			}
			q.Limit, q.Offset = 0, 0
			if want := len(q.ApplyWith(all, types, bp)); err != nil || n != want {
				t.Errorf("%s: Count = %d, %v; want %d", describe(q), n, err, want)
			}
		}
		q := content.NewQuery("structured")
		for _, q := range []content.EntryQuery{
			q.Where("address", content.Eq, "hand edited"),
			q.Where("address", content.Ne, map[string]any{"city": "Bergen"}),
			q.Where("cast", content.Contains, "x"),
			q.Where("blocks", content.In, []any{"a", 1}),
			q.Where("seo", content.Gt, 1),
			q.OrderBy("address", content.Asc),
			q.OrderBy("title", content.Asc).OrderBy("blocks", content.Desc).WithLimit(1),
			q.Where("title", content.Ne, "Beta").Where("cast", content.Eq, []any{}),
			// A search whose text holds the separator of the search
			// column's nested strings.
			q.WithSearch("mark hamill\x1fluke", "cast"),
		} {
			check(q, false)
		}
		for _, q := range []content.EntryQuery{
			q.Where("title", content.Eq, "Alpha"),
			q.Where("title", content.In, []string{"Beta", "Gamma"}).OrderBy("title", content.Desc),
			q.WithSearch("alpha"),
			q.OrderBy(content.AttrSlug, content.Desc).WithLimit(2).WithOffset(1),
			q.Where("missing", content.Ne, 3),
			// A search inside compound fields reads the search column.
			q.WithSearch("hand", "title", "address"),
			q.WithSearch("bergen", "address"),
			q.WithSearch("skywalker", "cast").OrderBy("title", content.Desc),
			q.WithSearch("newsletter", "blocks"),
			q.WithSearch("newsletter", "blocks").WithSearchHidden(true),
			q.WithSearch("night-manager", "blocks"),
		} {
			check(q, true)
		}
		// Counting a compound field's items runs in memory, and counts
		// none: its items are objects, not strings.
		counts, err := store.Entries().CountItems(ctx, q, "cast")
		if err != nil || len(counts) != 0 || inSQL {
			t.Errorf("CountItems(cast) = %v, %v (in SQL %v)", counts, err, inSQL)
		}
	})
}

// TestCompoundCopy copies entries, global set values, and terms holding
// compound values from flat files to the database and back, through the
// storage interfaces only: the values read the same from every store, and
// the files written at the end are byte for byte the ones at the start.
func TestCompoundCopy(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		dir := t.TempDir()
		clock := func() time.Time { return time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC) }
		src, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithClock(clock))
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		configureStructured(t, ctx, src)
		termBP := storagetest.CompoundBlueprint()
		termBP.Handle, termBP.Fields = "venue", termBP.Fields[1:]
		for _, err := range []error{
			src.Blueprints().Save(ctx, storagetest.DeepBlueprint()),
			src.Blueprints().Save(ctx, termBP),
			src.Collections().Save(ctx, &content.Collection{Handle: "deep", Blueprint: "deep"}),
			src.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "page", Blueprint: "structured"}),
			src.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "venues", Blueprint: "venue"}),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		// The canonical example, a hand-written file in another order, a
		// value that breaks the blueprint, and values at the limits.
		if err := src.Entries().Save(ctx, &content.Entry{Collection: "structured", Slug: "page", Data: storagetest.CompoundData()}); err != nil {
			t.Fatal(err)
		}
		hand := "---\nid: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6\nstatus: published\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\n" + storagetest.CompoundDataYAML + "---\n"
		bad := "---\nid: 01HZY3N7Q8V9W0X1Y2Z3A4B5C7\nstatus: published\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\ntitle: Bad\naddress: Oslo\ncast:\n  - actor: A\n    \"yes\": \"123\"\nblocks:\n  - type: video\n    url: https://example.com\n  - {body: fine, type: text}\n---\n"
		for name, text := range map[string]string{"hand.md": hand, "bad.md": bad} {
			if err := os.WriteFile(filepath.Join(dir, "collections", "structured", name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		rows := make([]any, content.MaxListItems)
		for i := range rows {
			rows[i] = map[string]any{"n": int64(i), "label": fmt.Sprint("row ", i)}
		}
		deep := map[string]any{"rows": rows, "l1": map[string]any{"l2": []any{map[string]any{"l3": []any{map[string]any{"type": "s", "enabled": false, "l4": map[string]any{"on": time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), "n": int64(4)}}}}}}}
		if err := src.Entries().Save(ctx, &content.Entry{Collection: "deep", Slug: "deep", Data: deep}); err != nil {
			t.Fatal(err)
		}
		if err := src.Reload(); err != nil {
			t.Fatal(err)
		}
		if err := src.Globals().Save(ctx, &content.GlobalValues{Handle: "page", Data: storagetest.CompoundData()}); err != nil {
			t.Fatal(err)
		}
		termData := storagetest.CompoundData()
		delete(termData, "title")
		if err := src.Terms().Save(ctx, &content.Term{Taxonomy: "venues", Slug: "hall", Title: "Hall", Data: termData}); err != nil {
			t.Fatal(err)
		}

		dbStore := database.NewStore(newConfig(t, t.TempDir()))
		if n, err := storage.Copy(ctx, dbStore, src); err != nil || n != 4 {
			t.Fatalf("Copy to the database = %d, %v", n, err)
		}
		out := t.TempDir()
		back, err := flatfile.Open(out, flatfile.WithoutWatching(), flatfile.WithClock(clock))
		if err != nil {
			t.Fatal(err)
		}
		defer back.Close()
		if n, err := storage.Copy(ctx, back, dbStore); err != nil || n != 4 {
			t.Fatalf("Copy back = %d, %v", n, err)
		}
		reopened, err := flatfile.Open(out, flatfile.WithoutWatching())
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()

		// The same values from every store.
		for _, c := range []string{"structured", "deep"} {
			want, err := src.Entries().Query(ctx, content.NewQuery(c))
			if err != nil {
				t.Fatal(err)
			}
			for name, store := range map[string]storage.Store{"database": dbStore, "copied back": back, "reopened": reopened} {
				got, err := store.Entries().Query(ctx, content.NewQuery(c))
				if err != nil || len(got) != len(want) {
					t.Fatalf("%s: %d entries, %v", name, len(got), err)
				}
				for i := range want {
					if !reflect.DeepEqual(got[i].Data, want[i].Data) {
						t.Errorf("%s: entry %s:\ngot  %#v\nwant %#v", name, want[i].Slug, got[i].Data, want[i].Data)
					}
				}
			}
		}
		for name, store := range map[string]storage.Store{"source": src, "database": dbStore, "reopened": reopened} {
			g, err := store.Globals().Find(ctx, "page")
			if err != nil || !reflect.DeepEqual(g.Data, storagetest.CompoundData()) {
				t.Errorf("%s: global values %v\n%#v", name, err, g)
			}
			term, err := store.Terms().Find(ctx, "venues", "hall")
			if err != nil || !reflect.DeepEqual(term.Data, termData) {
				t.Errorf("%s: term %v\n%#v", name, err, term)
			}
		}

		// The files, byte for byte. The hand-written file comes back in
		// canonical form, as any save of it would write it.
		files := []string{
			"collections/structured/page.md", "collections/structured/bad.md", "collections/deep/deep.md",
			"globals/page/values.yaml", "taxonomies/venues/hall.md",
		}
		for _, f := range files {
			want, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(out, f))
			if err != nil {
				t.Fatal(err)
			}
			if f == "collections/structured/bad.md" {
				// Hand-written, in no canonical form: the copy is canonical.
				want = []byte(strings.Replace(bad, "  - {body: fine, type: text}\n", "  - type: text\n    body: fine\n", 1))
			}
			if string(got) != string(want) {
				t.Errorf("%s after the round trip:\n%s\nwant:\n%s", f, got, want)
			}
		}
		page, _ := os.ReadFile(filepath.Join(out, "collections", "structured", "page.md"))
		handBack, _ := os.ReadFile(filepath.Join(out, "collections", "structured", "hand.md"))
		wantHand := strings.Replace(string(page), "id: "+mustFindSlug(t, ctx, src, "page").ID, "id: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6", 1)
		wantHand = strings.TrimSuffix(wantHand, "---\n") + "seo: {}\nhours: []\n---\n"
		if string(handBack) != wantHand {
			t.Errorf("the hand-written file after the round trip:\n%s\nwant:\n%s", handBack, wantHand)
		}
	})
}

func mustFindSlug(t *testing.T, ctx context.Context, store storage.Store, slug string) *content.Entry {
	t.Helper()
	e, err := store.Entries().FindBySlug(ctx, "structured", slug)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// postalType is an application's own compound type: a group whose plain
// Normalize refuses to work without the registry.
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

// TestCompoundApplicationType checks that an application's own compound
// type is normalised through the registry on read, for entries, global
// set values, and terms, and that queries on it run in memory.
func TestCompoundApplicationType(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		types := content.NewFieldTypes()
		types.Register(postalType{})
		config, err := flatfile.Open(t.TempDir(), flatfile.WithoutEntries(), flatfile.WithoutWatching(), flatfile.WithFieldTypes(types))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { config.Close() })
		var inSQL bool
		store := database.NewStore(config, database.WithFieldTypes(types), database.WithPlanObserver(func(b bool) { inSQL = b }))
		bp := &content.Blueprint{Handle: "office", Fields: []content.Field{
			{Handle: "name", Type: "text"},
			{Handle: "post", Type: "postal", Fields: []content.Field{{Handle: "zip", Type: "text"}, {Handle: "since", Type: "date"}, {Handle: "box", Type: "integer"}}},
		}}
		for _, err := range []error{
			store.Blueprints().Save(ctx, bp),
			store.Collections().Save(ctx, &content.Collection{Handle: "offices", Blueprint: "office"}),
			store.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "office", Blueprint: "office"}),
			store.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "offices", Blueprint: "office"}),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		data := map[string]any{"name": "Oslo", "post": map[string]any{"box": 7, "since": "2024-05-01", "zip": "0150"}}
		want := map[string]any{"name": "Oslo", "post": map[string]any{"box": int64(7), "since": time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "zip": "0150"}}
		e := &content.Entry{Collection: "offices", Slug: "oslo", Data: data}
		if err := store.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		if err := store.Globals().Save(ctx, &content.GlobalValues{Handle: "office", Data: data}); err != nil {
			t.Fatal(err)
		}
		if err := store.Terms().Save(ctx, &content.Term{Taxonomy: "offices", Slug: "oslo", Data: data}); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Entries().Find(ctx, e.ID); err != nil || !reflect.DeepEqual(got.Data, want) {
			t.Errorf("entry: %v\n%#v", err, got)
		}
		if g, err := store.Globals().Find(ctx, "office"); err != nil || !reflect.DeepEqual(g.Data, want) {
			t.Errorf("global values: %v\n%#v", err, g)
		}
		if term, err := store.Terms().Find(ctx, "offices", "oslo"); err != nil || !reflect.DeepEqual(term.Data, want) {
			t.Errorf("term: %v\n%#v", err, term)
		}
		// A custom type may change normalization without a blueprint
		// change. The word index must not be used for it either.
		postal := content.NewQuery("offices").WithFullText(true).WithSearch("0150 oslo", "post", "name")
		if got, err := store.Entries().Query(ctx, postal); err != nil || inSQL || slugList(got) != "[oslo]" {
			t.Errorf("custom full-text query = %s, %v (in SQL %v)", slugList(got), err, inSQL)
		}
		for q, wantSQL := range map[*content.EntryQuery]bool{
			ptr(content.NewQuery("offices").Where("post", content.Eq, "x")):    false,
			ptr(content.NewQuery("offices").OrderBy("post", content.Asc)):      false,
			ptr(content.NewQuery("offices").Where("name", content.Eq, "Oslo")): true,
		} {
			got, err := store.Entries().Query(ctx, *q)
			if err != nil {
				t.Fatal(err)
			}
			if inSQL != wantSQL {
				t.Errorf("%s: ran in SQL = %v, want %v", describe(*q), inSQL, wantSQL)
			}
			all, _ := store.Entries().Query(ctx, content.NewQuery("offices"))
			if ids(got) != ids(q.Apply(all)) {
				t.Errorf("%s: got %s", describe(*q), slugList(got))
			}
		}
	})
}

func ptr[T any](v T) *T { return &v }

// TestKeptSetCopy copies an entry holding a set whose type the blueprint
// no longer has from flat files to the database and back: the database
// returns the set's values as the flat-file driver read them (a date-like
// value as text, numbers with their text), and the file written at the
// end holds the set's lines byte for byte. MySQL keeps a JSON number's
// value but not its text, so there 1.50 comes back as 1.5.
func TestKeptSetCopy(t *testing.T) {
	dialects(t, func(t *testing.T, ctx context.Context, conn *db.DB) {
		mysql := strings.HasSuffix(t.Name(), "/mysql")
		kept := `  - type: video
    enabled: false
    alpha: 2026-03-01
    big: 12345678901234567890
    nested:
      a:
        - 1.50
        - x
        - 2026-03-01
      z: 1.0
    plain: "yes"
    price: 1.50
    quoted: 2026-03-01
    when: 2026-03-01T10:00:00+02:00
`
		file := "---\nid: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6\nstatus: published\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\ntitle: Kept\nblocks:\n  - type: text\n    body: Before\n" + kept + "---\n"
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "collections", "structured"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "collections", "structured", "kept.md"), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		clock := func() time.Time { return time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC) }
		src, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithClock(clock))
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		configureStructured(t, ctx, src)
		want := map[string]any{
			"type": "video", "enabled": false, "alpha": "2026-03-01", "big": json.Number("12345678901234567890"),
			"nested": map[string]any{"a": []any{json.Number("1.50"), "x", "2026-03-01"}, "z": json.Number("1.0")},
			"plain":  "yes", "price": json.Number("1.50"), "quoted": "2026-03-01", "when": "2026-03-01T10:00:00+02:00",
		}
		setOf := func(name string, store storage.Store) map[string]any {
			t.Helper()
			e, err := store.Entries().FindBySlug(ctx, "structured", "kept")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return e.Data["blocks"].([]any)[1].(map[string]any)
		}
		if got := setOf("source", src); !reflect.DeepEqual(got, want) {
			t.Fatalf("source:\ngot  %#v\nwant %#v", got, want)
		}

		dbStore := database.NewStore(newConfig(t, t.TempDir()))
		if _, err := storage.Copy(ctx, dbStore, src); err != nil {
			t.Fatal(err)
		}
		got := setOf("database", dbStore)
		if mysql {
			want["price"] = 1.5
			want["nested"].(map[string]any)["a"].([]any)[0] = 1.5
			kept = strings.ReplaceAll(kept, "1.50", "1.5")
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("database:\ngot  %#v\nwant %#v", got, want)
		}
		held := content.HeldSetsOf(content.NewFieldTypes(), storagetest.CompoundBlueprint().Fields, map[string]any{"blocks": []any{setOf("source", src)}})
		if !held.Holds("blocks", got) {
			t.Errorf("the set read from the database does not match the one read from the file")
		}

		out := t.TempDir()
		back, err := flatfile.Open(out, flatfile.WithoutWatching(), flatfile.WithClock(clock))
		if err != nil {
			t.Fatal(err)
		}
		defer back.Close()
		if _, err := storage.Copy(ctx, back, dbStore); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(out, "collections", "structured", "kept.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(b), "body: Before\n"+kept+"---\n") {
			t.Errorf("the file after the round trip:\n%s\nwant it to end with:\n%s", b, kept)
		}
	})
}
