package flatfile_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// keptLines is a set whose type the "structured" blueprint does not have,
// as a person or an older blueprint wrote it: keys in no particular order,
// dates and numbers in forms a canonical writer would change, quoted and
// single-quoted strings, flow style, a comment, and numbers JSON cannot
// hold.
const keptLines = `  - type: video
    zeta: last
    alpha: 2026-03-01
    price: 1.50
    whole: 1.0
    quoted: "2026-03-01"
    single: 'it''s'
    plain: yes
    when: 2026-03-01T10:00:00+02:00
    big: 12345678901234567890
    hex: 0x1F
    # A comment stays.
    nested:
      z: 1.0
      a: [1.50, "x", 2026-03-01]
    flow: {b: 1, a: 2}
    enabled: false
`

// keptValues is what both drivers read keptLines as.
func keptValues() map[string]any {
	return map[string]any{
		"type": "video", "zeta": "last", "alpha": "2026-03-01", "price": json.Number("1.50"), "whole": json.Number("1.0"),
		"quoted": "2026-03-01", "single": "it's", "plain": "yes", "when": "2026-03-01T10:00:00+02:00",
		"big": json.Number("12345678901234567890"), "hex": int64(31),
		"nested":  map[string]any{"z": json.Number("1.0"), "a": []any{json.Number("1.50"), "x", "2026-03-01"}},
		"flow":    map[string]any{"b": int64(1), "a": int64(2)},
		"enabled": false,
	}
}

// A set kept as stored is read with its values as written, and an
// unrelated save writes its lines back byte for byte, in an entry, a
// global set's values, and a term; a reload reads the same values again.
func TestKeptSetLinesSurviveASave(t *testing.T) {
	dir := t.TempDir()
	entryPath := filepath.Join(dir, "collections", "structured", "kept.md")
	write(t, entryPath, "---\nid: "+idA+"\nstatus: published\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\ntitle: Kept\nblocks:\n  - type: text\n    body: Before\n"+keptLines+"  - type: text\n    body: After\n---\n")
	write(t, filepath.Join(dir, "globals", "site.yaml"), "title: Site\nblueprint: structured\n")
	globalPath := filepath.Join(dir, "globals", "site", "values.yaml")
	write(t, globalPath, "title: Site\nblocks:\n"+keptLines)
	write(t, filepath.Join(dir, "taxonomies", "venues.yaml"), "title: Venues\nblueprint: structured\n")
	termPath := filepath.Join(dir, "taxonomies", "venues", "hall.md")
	write(t, termPath, "---\ntitle: Hall\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\nblocks:\n"+keptLines+"---\n")
	s := openStructured(t, dir)
	ctx := t.Context()

	check := func(what string, data map[string]any, i int) {
		t.Helper()
		got := data["blocks"].([]any)[i].(map[string]any)
		if d := sameData(keptValues(), got); d != "" {
			t.Errorf("%s: the kept set reads as:\n%s", what, d)
		}
	}
	e, err := s.Entries().Find(ctx, idA)
	if err != nil {
		t.Fatal(err)
	}
	check("entry", e.Data, 1)
	e.Data["title"] = "Kept, retitled"
	e.Data["blocks"].([]any)[2].(map[string]any)["body"] = "After, changed"
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := read(t, entryPath); !strings.Contains(got, "body: Before\n"+keptLines+"  - type: text\n    body: After, changed\n") || !strings.Contains(got, "title: Kept, retitled\n") {
		t.Errorf("entry file after a save:\n%s\nwant it to hold, unchanged:\n%s", got, keptLines)
	}

	g, err := s.Globals().Find(ctx, "site")
	if err != nil {
		t.Fatal(err)
	}
	check("global set", g.Data, 0)
	g.Data["title"] = "Site, retitled"
	if err := s.Globals().Save(ctx, g); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, globalPath), "title: Site, retitled\nblocks:\n"+keptLines; got != want {
		t.Errorf("values file after a save:\n%s\nwant:\n%s", got, want)
	}

	term, err := s.Terms().Find(ctx, "venues", "hall")
	if err != nil {
		t.Fatal(err)
	}
	check("term", term.Data, 0)
	term.Title = "Hall, renamed"
	if err := s.Terms().Save(ctx, term); err != nil {
		t.Fatal(err)
	}
	if got := read(t, termPath); !strings.Contains(got, "title: Hall, renamed\n") || !strings.HasSuffix(got, "blocks:\n"+keptLines+"---\n") {
		t.Errorf("term file after a save:\n%s\nwant it to end with:\n%s", got, keptLines)
	}

	// Read again from the files: the same values, and saving them as read
	// changes nothing.
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	e, err = s.Entries().Find(ctx, idA)
	if err != nil {
		t.Fatal(err)
	}
	check("entry after a reload", e.Data, 1)
	before := read(t, entryPath)
	updated := e.UpdatedAt
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if !e.UpdatedAt.Equal(updated) || read(t, entryPath) != before {
		t.Errorf("saving the entry as read changed it:\n%s", read(t, entryPath))
	}
}

// A set kept as stored that reaches a file without the lines it was read
// from, as a copy from another store does, is written from its values:
// type, enabled, then its other keys sorted, each scalar in a form that
// reads back as the same value (a date-like string unquoted, a number with
// its text).
func TestKeptSetWrittenFromValues(t *testing.T) {
	from := openStructured(t, t.TempDir())
	ctx := t.Context()
	e := &content.Entry{ID: idA, Collection: "structured", Slug: "kept", Data: map[string]any{"title": "Kept", "blocks": []any{keptValues()}}}
	if err := from.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	to := openStructured(t, dir)
	if _, err := storage.Copy(ctx, to, from); err != nil {
		t.Fatal(err)
	}
	want := `blocks:
  - type: video
    enabled: false
    alpha: 2026-03-01
    big: 12345678901234567890
    flow:
      a: 2
      b: 1
    hex: 31
    nested:
      a:
        - 1.50
        - x
        - 2026-03-01
      z: 1.0
    plain: "yes"
    price: 1.50
    quoted: 2026-03-01
    single: it's
    when: 2026-03-01T10:00:00+02:00
    whole: 1.0
    zeta: last
---
`
	path := filepath.Join(dir, "collections", "structured", "kept.md")
	if got := read(t, path); !strings.HasSuffix(got, want) {
		t.Errorf("file:\n%s\nwant it to end with:\n%s", got, want)
	}
	reopened := openStructured(t, dir, flatfile.WithoutWatching())
	got, err := reopened.Entries().Find(ctx, idA)
	if err != nil {
		t.Fatal(err)
	}
	if d := sameData(keptValues(), got.Data["blocks"].([]any)[0].(map[string]any)); d != "" {
		t.Errorf("read back:\n%s", d)
	}
}

// sameData describes how got differs from want, compared exactly, Go
// types included.
func sameData(want, got map[string]any) string {
	var diffs []string
	for _, k := range content.SortedKeys(want) {
		if !reflect.DeepEqual(want[k], got[k]) {
			diffs = append(diffs, fmt.Sprintf("%s: got %T %#v, want %T %#v", k, got[k], got[k], want[k], want[k]))
		}
	}
	for _, k := range content.SortedKeys(got) {
		if _, ok := want[k]; !ok {
			diffs = append(diffs, fmt.Sprintf("%s: unexpected %T %#v", k, got[k], got[k]))
		}
	}
	return strings.Join(diffs, "\n")
}
