package content_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

func TestRevisionSettings(t *testing.T) {
	c, err := content.ParseCollection("blog", []byte("title: Blog\nrevisions: true\nrevisions_keep: 10\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Revisions || c.KeepRevisions() != 10 {
		t.Fatalf("parsed %+v, keep %d", c, c.KeepRevisions())
	}
	out, err := c.EncodeYAML()
	if err != nil || string(out) != "title: Blog\nrevisions: true\nrevisions_keep: 10\n" {
		t.Fatalf("EncodeYAML = %q, %v", out, err)
	}
	clone := c.Clone()
	*clone.RevisionsKeep = 3
	if c.KeepRevisions() != 10 {
		t.Fatal("Clone shares RevisionsKeep")
	}
	c, _ = content.ParseCollection("blog", []byte("revisions: true\n"))
	if c.KeepRevisions() != content.DefaultRevisionsKeep {
		t.Fatalf("default keep = %d", c.KeepRevisions())
	}
	c, _ = content.ParseCollection("blog", []byte("revisions: true\nrevisions_keep: 0\n"))
	if c.KeepRevisions() != 0 {
		t.Fatalf("keep 0 = %d", c.KeepRevisions())
	}
	if out, _ := c.EncodeYAML(); !strings.Contains(string(out), "revisions_keep: 0") {
		t.Fatalf("revisions_keep 0 is not kept: %s", out)
	}
	if _, err := content.ParseCollection("blog", []byte("revisions_keep: -1\n")); err == nil || !strings.Contains(err.Error(), "revisions_keep") {
		t.Fatalf("negative revisions_keep = %v", err)
	}

	g, err := content.ParseGlobalSet("site", []byte("revisions: true\n"))
	if err != nil || !g.Revisions || g.KeepRevisions() != content.DefaultRevisionsKeep {
		t.Fatalf("global set %+v, %v", g, err)
	}
	if out, _ := g.EncodeYAML(); string(out) != "revisions: true\n" {
		t.Fatalf("global set EncodeYAML = %q", out)
	}
	if _, err := content.ParseGlobalSet("site", []byte("revisions_keep: -2\n")); err == nil {
		t.Fatal("negative revisions_keep on a global set: no error")
	}
}

func TestPlainData(t *testing.T) {
	when := time.Date(2024, 5, 1, 14, 30, 15, 999, time.FixedZone("X", 3600))
	got := content.PlainData(map[string]any{
		"s": "text", "b": true, "i": 3, "i64": int64(4), "f": 2.0, "g": 2.5,
		"t": when, "strs": []string{"a"}, "anys": []any{"a", "b"}, "mixed": []any{"a", 1},
		"ints": []int64{1, 2}, "m": map[string]any{"t": when}, "nil": nil,
	})
	want := map[string]any{
		"s": "text", "b": true, "i": int64(3), "i64": int64(4), "f": int64(2), "g": 2.5,
		"t": "2024-05-01T13:30:15Z", "strs": []string{"a"}, "anys": []string{"a", "b"}, "mixed": []any{"a", int64(1)},
		"ints": []any{int64(1), int64(2)}, "m": map[string]any{"t": "2024-05-01T13:30:15Z"}, "nil": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PlainData:\n got %#v\nwant %#v", got, want)
	}
	if !content.SameData(map[string]any{"t": when, "n": 1}, map[string]any{"t": "2024-05-01T13:30:15Z", "n": int64(1)}) {
		t.Fatal("SameData: a time and its plain form differ")
	}
	if content.SameData(map[string]any{"a": []string{"x"}}, map[string]any{"a": []string{"y"}}) {
		t.Fatal("SameData: different lists are the same")
	}
	a := content.RevisionOf(&content.Entry{ID: content.NewID(), Collection: "blog", Slug: "a", Data: map[string]any{"x": 1}}, content.RevisionCreated)
	b := a.Clone()
	if a.Status != content.StatusPublished || !content.SameSnapshot(a, b) {
		t.Fatal("RevisionOf: an empty status is published, and a clone is the same snapshot")
	}
	b.Slug = "b"
	if content.SameSnapshot(a, b) {
		t.Fatal("SameSnapshot ignores the slug")
	}
}

func TestDiffLines(t *testing.T) {
	ops := func(lines []content.DiffLine) string {
		var b strings.Builder
		for _, l := range lines {
			b.WriteString(map[string]string{content.LineEqual: " ", content.LineDelete: "-", content.LineInsert: "+"}[l.Op] + l.Text + "\n")
		}
		return b.String()
	}
	for _, tc := range []struct{ name, a, b, want string }{
		{"same", "a\nb\n", "a\nb\n", " a\n b\n"},
		{"added line", "a\nc", "a\nb\nc", " a\n+b\n c\n"},
		{"removed line", "a\nb\nc", "a\nc", " a\n-b\n c\n"},
		{"changed line", "a\nb\nc", "a\nB\nc", " a\n-b\n+B\n c\n"},
		{"from empty", "", "x\ny", "+x\n+y\n"},
		{"to empty", "x", "", "-x\n"},
		{"crlf", "a\r\nb\r\n", "a\nb\n", " a\n b\n"},
		{"moved", "a\nb\nc\nd", "b\nc\nd\na", "-a\n b\n c\n d\n+a\n"},
		{"interleaved", "1\n2\n3\n4\n5", "1\nx\n3\ny\n5", " 1\n-2\n+x\n 3\n-4\n+y\n 5\n"},
	} {
		if got := ops(content.DiffLines(tc.a, tc.b)); got != tc.want {
			t.Errorf("%s: DiffLines =\n%s\nwant\n%s", tc.name, got, tc.want)
		}
	}
	// Long texts still diff, past the table's limit by start and end.
	var a, b strings.Builder
	for i := range 3000 {
		a.WriteString("line " + strings.Repeat("x", i%7) + "\n")
		b.WriteString("line " + strings.Repeat("y", i%5) + "\n")
	}
	lines := content.DiffLines("head\n"+a.String()+"tail", "head\n"+b.String()+"tail")
	if lines[0].Op != content.LineEqual || lines[len(lines)-1].Op != content.LineEqual || lines[len(lines)-1].Text != "tail" {
		t.Fatalf("a long diff keeps its common start and end: %v ... %v", lines[0], lines[len(lines)-1])
	}
}

func TestDiffData(t *testing.T) {
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	older := map[string]any{
		"title": "Hello", "body": "One\nTwo\n", "notes": "short", "featured": false, "category": "news",
		"tags": []string{"a"}, "day": day, "count": int64(1), "related": []string{"01J0000000000000000000000A"},
		"cover": []string{"a.jpg"}, "gone": "bye", "same": "x",
		"topics": []any{"workflow", "cms"}, "shuffled": []string{"a", "b"}, "dropped": []string{"x"},
	}
	newer := map[string]any{
		"title": "Hello, world", "body": "One\nTwo, three\n", "notes": "short", "featured": true, "category": "tips",
		"tags": []string{"a", "b"}, "day": day.AddDate(0, 0, 1), "count": int64(2), "related": []string{},
		"cover": []string{"b.jpg"}, "extra": "new", "same": "x",
		"topics": []any{"git-workflow", "cms"}, "shuffled": []string{"b", "a"},
	}
	order := []string{"title", "body", "notes", "featured", "category", "tags", "day", "count", "related", "cover", "topics"}
	changes := content.DiffData(older, newer, order, func(f string) bool { return f == "notes" || f == "body" })
	var got []string
	for _, ch := range changes {
		got = append(got, ch.Field+":"+ch.Change)
	}
	want := []string{"title:changed", "body:changed", "featured:changed", "category:changed", "tags:changed", "day:changed", "count:changed", "related:changed", "cover:changed", "topics:changed", "dropped:removed", "extra:added", "gone:removed", "shuffled:changed"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DiffData = %v\nwant %v", got, want)
	}
	byField := map[string]content.FieldChange{}
	for _, ch := range changes {
		byField[ch.Field] = ch
	}
	if byField["title"].Lines != nil || byField["title"].Old != "Hello" || byField["title"].New != "Hello, world" {
		t.Errorf("title = %+v", byField["title"])
	}
	if l := byField["body"].Lines; len(l) != 3 || l[1].Op != content.LineDelete || l[2].Text != "Two, three" {
		t.Errorf("body lines = %+v", l)
	}
	if byField["day"].Old != "2024-05-01T00:00:00Z" || byField["count"].New != int64(2) {
		t.Errorf("plain values: day %v, count %v", byField["day"].Old, byField["count"].New)
	}
	if byField["gone"].New != nil || byField["extra"].Old != nil {
		t.Errorf("added and removed carry one value: %+v %+v", byField["extra"], byField["gone"])
	}
	// Lists of strings, such as terms, list the items added and removed.
	items := func(f string) [2][]string { return [2][]string{byField[f].Added, byField[f].Removed} }
	for field, want := range map[string][2][]string{
		"topics":   {{"git-workflow"}, {"workflow"}},
		"tags":     {{"b"}, {}},
		"related":  {{}, {"01J0000000000000000000000A"}},
		"cover":    {{"b.jpg"}, {"a.jpg"}},
		"shuffled": {{}, {}},
		"dropped":  {{}, {"x"}},
	} {
		if got := items(field); !reflect.DeepEqual(got, want) {
			t.Errorf("%s items = %#v, want %#v", field, got, want)
		}
	}
	for _, field := range []string{"title", "body", "featured", "category", "day", "count", "extra", "gone"} {
		if byField[field].Added != nil || byField[field].Removed != nil {
			t.Errorf("%s has items: %+v", field, byField[field])
		}
	}
	if len(content.DiffData(older, older, order, nil)) != 0 {
		t.Error("the same data differs")
	}
}

// A list of objects, such as an upload field's files, keeps its shape.
func TestPlainDataKeepsAListOfObjects(t *testing.T) {
	got := content.PlainData(map[string]any{"cv": []map[string]any{{"name": "a.txt", "size": 3}}})
	want := map[string]any{"cv": []any{map[string]any{"name": "a.txt", "size": int64(3)}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PlainData = %#v, want %#v", got, want)
	}
}
