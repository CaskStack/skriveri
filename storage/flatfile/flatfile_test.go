package flatfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

var fixedNow = time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

const (
	idA = "01HZY3N7Q8V9W0X1Y2Z3A4B5C6"
	idB = "01HZY3N7Q8V9W0X1Y2Z3A4B5C7"
)

// open opens a store in dir with the blog and page blueprints and
// collections, without watching.
func open(t *testing.T, dir string, opts ...flatfile.Option) *flatfile.Store {
	t.Helper()
	opts = append([]flatfile.Option{flatfile.WithoutWatching(), flatfile.WithClock(func() time.Time { return fixedNow })}, opts...)
	s, err := flatfile.Open(dir, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := t.Context()
	if _, err := s.Collections().Find(ctx, "blog"); err == nil {
		return s
	}
	for _, b := range []*content.Blueprint{storagetest.BlogBlueprint(), storagetest.PageBlueprint()} {
		if err := s.Blueprints().Save(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []*content.Collection{
		{Handle: "blog", Title: "Blog", Dated: true},
		{Handle: "pages", Title: "Pages", Blueprint: "page"},
	} {
		if err := s.Collections().Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

const golden = `---
id: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6
status: draft
date: 2024-05-01
created_at: 2024-06-01T12:00:00Z
updated_at: 2024-06-01T12:00:00Z
title: 'Hello: world'
summary: |-
  Line one
  Line two
featured: true
category: news
tags:
  - go
  - cms
published_on: 2024-05-01
event_at: 2024-05-01T12:30:00Z
views: 42
handle: hello
related:
  - 01HZY3N7Q8V9W0X1Y2Z3A4B5C7
images:
  - images/cover.jpg
aaa_extra: "true"
zzz_extra: 1
---

# Hello

Body with a --- line:
---
`

func goldenEntry(t *testing.T) *content.Entry {
	t.Helper()
	data, err := storagetest.BlogBlueprint().Validate(content.NewFieldTypes(), map[string]any{
		"images":       []any{"images/cover.jpg"},
		"related":      []any{idB},
		"handle":       "hello",
		"views":        42,
		"event_at":     "2024-05-01T14:30:00+02:00",
		"published_on": "2024-05-01",
		"tags":         []any{"go", "cms"},
		"category":     "news",
		"featured":     true,
		"summary":      "Line one\nLine two",
		"title":        "Hello: world",
		"content":      "# Hello\n\nBody with a --- line:\n---\n\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	data["zzz_extra"] = int64(1)
	data["aaa_extra"] = "true"
	return &content.Entry{
		ID: idA, Collection: "blog", Slug: "hello", Status: content.StatusDraft,
		Date: time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), Data: data,
	}
}

func TestGoldenFormat(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	e := goldenEntry(t)
	if err := s.Entries().Save(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "collections", "blog", "hello.md")
	if got := read(t, path); got != golden {
		t.Errorf("file content:\n%s\nwant:\n%s", got, golden)
	}

	// The body with "---" lines reads back intact.
	got, err := s.Entries().Find(t.Context(), idA)
	if err != nil {
		t.Fatal(err)
	}
	if got.Data["content"] != "# Hello\n\nBody with a --- line:\n---" {
		t.Errorf("content = %q", got.Data["content"])
	}
}

func TestConfigFormat(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	wantCollection := "title: Blog\ndated: true\n"
	if got := read(t, filepath.Join(dir, "collections", "blog.yaml")); got != wantCollection {
		t.Errorf("collection file:\n%s\nwant:\n%s", got, wantCollection)
	}
	wantBlueprint := `title: Page
fields:
  - handle: title
    type: text
    required: true
  - handle: content
    type: markdown
`
	if got := read(t, filepath.Join(dir, "blueprints", "page.yaml")); got != wantBlueprint {
		t.Errorf("blueprint file:\n%s\nwant:\n%s", got, wantBlueprint)
	}
}

func TestByteStableRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "collections", "blog", "hello.md")
	write(t, path, golden)
	before, _ := os.Stat(path)
	s := open(t, dir)
	if p := s.Problems(); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
	ctx := t.Context()
	e, err := s.Entries().Find(ctx, idA)
	if err != nil {
		t.Fatal(err)
	}
	if d := diff(goldenEntry(t).Data, e.Data); d != "" {
		t.Fatalf("parsed data differs:\n%s", d)
	}
	// Saving the unchanged entry neither rewrites the file nor changes it.
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != golden {
		t.Errorf("saving an unchanged entry changed the file:\n%s", got)
	}
	after, _ := os.Stat(path)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("saving an unchanged entry rewrote the file")
	}
	// Reloading and saving again is still byte-identical.
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	e, _ = s.Entries().Find(ctx, idA)
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != golden {
		t.Errorf("file changed after reload and save:\n%s", got)
	}
	// A real change touches only the changed line and updated_at.
	later := fixedNow.Add(time.Hour)
	s2 := open(t, dir, flatfile.WithClock(func() time.Time { return later }))
	e, _ = s2.Entries().Find(ctx, idA)
	e.Data["views"] = int64(43)
	if err := s2.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(golden, "views: 42", "views: 43", 1)
	want = strings.Replace(want, "updated_at: 2024-06-01T12:00:00Z", "updated_at: 2024-06-01T13:00:00Z", 1)
	if got := read(t, path); got != want {
		t.Errorf("after one change:\n%s\nwant:\n%s", got, want)
	}
}

func diff(want, got map[string]any) string {
	var out []string
	for k, w := range want {
		g := got[k]
		if wt, ok := w.(time.Time); ok {
			if gt, ok := g.(time.Time); !ok || !gt.Equal(wt) {
				out = append(out, k)
			}
			continue
		}
		if !equalValue(w, g) {
			out = append(out, k)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			out = append(out, k+" (unexpected)")
		}
	}
	return strings.Join(out, ", ")
}

func equalValue(a, b any) bool {
	as, aok := a.([]string)
	bs, bok := b.([]string)
	if aok || bok {
		return aok && bok && strings.Join(as, "\x00") == strings.Join(bs, "\x00") && len(as) == len(bs)
	}
	return a == b
}

func TestIDBackfill(t *testing.T) {
	dir := t.TempDir()
	open(t, dir) // Write the configuration.
	handWritten := "---\n# A comment the agent wrote.\ntitle: Written by hand\nviews: 3\n---\n\nHello *world*.\n"
	noFrontMatter := "Just a body.\n"
	write(t, filepath.Join(dir, "collections", "blog", "by-hand.md"), handWritten)
	write(t, filepath.Join(dir, "collections", "pages", "bare.md"), noFrontMatter)
	mtime := time.Date(2023, 7, 8, 9, 10, 11, 0, time.UTC)
	os.Chtimes(filepath.Join(dir, "collections", "blog", "by-hand.md"), mtime, mtime)

	s := open(t, dir)
	if p := s.Problems(); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
	ctx := t.Context()
	e, err := s.Entries().FindBySlug(ctx, "blog", "by-hand")
	if err != nil {
		t.Fatal(err)
	}
	if !content.ValidID(e.ID) {
		t.Fatalf("ID %q is not a ULID", e.ID)
	}
	if e.Status != content.StatusPublished {
		t.Errorf("missing status read as %q, want published", e.Status)
	}
	if !e.CreatedAt.Equal(mtime) || !e.UpdatedAt.Equal(mtime) {
		t.Errorf("timestamps %v/%v, want the file's modification time %v", e.CreatedAt, e.UpdatedAt, mtime)
	}
	if e.Data["title"] != "Written by hand" || e.Data["views"] != int64(3) || e.Data["content"] != "Hello *world*." {
		t.Errorf("data = %#v", e.Data)
	}
	// The file is now in exactly the form a save writes, keys in order;
	// its front matter comment is gone.
	want := "---\nid: " + e.ID + "\nstatus: published\ncreated_at: 2023-07-08T09:10:11Z\nupdated_at: 2023-07-08T09:10:11Z\ntitle: Written by hand\nviews: 3\n---\n\nHello *world*.\n"
	path := filepath.Join(dir, "collections", "blog", "by-hand.md")
	if got := read(t, path); got != want {
		t.Errorf("file after backfill:\n%s\nwant:\n%s", got, want)
	}
	// So a save that changes nothing leaves it byte for byte.
	if err := s.Entries().Save(ctx, e.Clone()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != want {
		t.Errorf("file after an unchanged save:\n%s\nwant:\n%s", got, want)
	}
	// The ID is stable across reloads and new stores.
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	again, _ := s.Entries().FindBySlug(ctx, "blog", "by-hand")
	if again.ID != e.ID || !again.CreatedAt.Equal(e.CreatedAt) {
		t.Errorf("ID or CreatedAt changed on reload")
	}
	bare, err := s.Entries().FindBySlug(ctx, "pages", "bare")
	if err != nil {
		t.Fatal(err)
	}
	if bare.Data["content"] != "Just a body." || !content.ValidID(bare.ID) {
		t.Errorf("bare file read as %+v", bare)
	}
	if got := read(t, filepath.Join(dir, "collections", "pages", "bare.md")); !strings.HasPrefix(got, "---\nid: "+bare.ID+"\n") || !strings.HasSuffix(got, "---\n\nJust a body.\n") {
		t.Errorf("bare file after backfill:\n%s", got)
	}

	// A file with an empty id key is rewritten canonically.
	write(t, filepath.Join(dir, "collections", "pages", "empty-id.md"), "---\nid:\ntitle: Empty\n---\n")
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	ei, err := s.Entries().FindBySlug(ctx, "pages", "empty-id")
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "collections", "pages", "empty-id.md")); strings.Count(got, "id:") != 1 || !strings.Contains(got, "id: "+ei.ID+"\n") {
		t.Errorf("empty-id file after backfill:\n%s", got)
	}
}

func TestBodyRule(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := t.Context()
	// A blueprint that declares content as a text field keeps it in the
	// front matter.
	if err := s.Blueprints().Save(ctx, &content.Blueprint{Handle: "note", Fields: []content.Field{{Handle: "content", Type: "text"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Collections().Save(ctx, &content.Collection{Handle: "notes", Blueprint: "note"}); err != nil {
		t.Fatal(err)
	}
	// A collection without a blueprint file stores content as the body.
	if err := s.Collections().Save(ctx, &content.Collection{Handle: "loose"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		collection string
		inBody     bool
	}{
		{"pages", true},
		{"notes", false},
		{"loose", true},
	} {
		e := &content.Entry{ID: content.NewID(), Collection: tc.collection, Slug: "x", Data: map[string]any{"content": "Some text", "title": "T"}}
		if err := s.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		file := read(t, filepath.Join(dir, "collections", tc.collection, "x.md"))
		if tc.inBody != strings.HasSuffix(file, "---\n\nSome text\n") || tc.inBody == strings.Contains(file, "content: Some text") {
			t.Errorf("%s: content in body = %v, file:\n%s", tc.collection, !tc.inBody, file)
		}
		got, _ := s.Entries().Find(ctx, e.ID)
		if got.Data["content"] != "Some text" {
			t.Errorf("%s: content read back as %q", tc.collection, got.Data["content"])
		}
	}
	// A non-string content value is kept in the front matter, not lost.
	e := &content.Entry{Collection: "pages", Slug: "odd", Data: map[string]any{"content": int64(5)}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if file := read(t, filepath.Join(dir, "collections", "pages", "odd.md")); !strings.Contains(file, "content: 5\n") {
		t.Errorf("non-string content not in front matter:\n%s", file)
	}
	// Empty content means no body.
	e = &content.Entry{Collection: "pages", Slug: "empty", Data: map[string]any{"title": "x", "content": ""}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if file := read(t, filepath.Join(dir, "collections", "pages", "empty.md")); !strings.HasSuffix(file, "title: x\n---\n") {
		t.Errorf("empty content:\n%s", file)
	}
	// A body plus a front matter content key, or a body where the
	// blueprint has no place for it, is reported.
	write(t, filepath.Join(dir, "collections", "pages", "both.md"), "---\ntitle: Both\ncontent: front\n---\n\nbody\n")
	write(t, filepath.Join(dir, "collections", "notes", "body.md"), "---\ncontent: front\n---\n\nbody\n")
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	wantProblems(t, s, "both.md", "both a body and")
	wantProblems(t, s, "body.md", "the body is ignored")
	if got, _ := s.Entries().FindBySlug(ctx, "pages", "both"); got == nil || got.Data["content"] != "front" {
		t.Errorf("both.md read as %+v", got)
	}
}

func wantProblems(t *testing.T, s *flatfile.Store, file, contains string) {
	t.Helper()
	for _, p := range s.Problems() {
		if filepath.Base(p.Path) == file && strings.Contains(p.Err.Error(), contains) {
			return
		}
	}
	t.Errorf("no problem for %s containing %q; problems: %v", file, contains, s.Problems())
}

// A save that changes nothing leaves a hand-written file as it is, even
// when its keys are out of order, it has comments, or its body is ignored.
func TestAnUnchangedSaveKeepsAHandWrittenFile(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	files := map[string]string{
		"collections/blog/by-hand.md": "---\nid: " + idA + "\ncreated_at: 2023-07-08T09:10:11Z\nupdated_at: 2023-07-08T09:10:11Z\n# Written by hand.\ntitle:   Hand written\nstatus: published\ndate: 2024-05-01\n---\nThe body.\n\n\n",
		"collections/pages/both.md":   "---\nid: " + idB + "\ncreated_at: 2023-07-08T09:10:11Z\nupdated_at: 2023-07-08T09:10:11Z\ntitle: Both\ncontent: front\n---\n\nbody\n",
	}
	for name, data := range files {
		write(t, filepath.Join(dir, filepath.FromSlash(name)), data)
	}
	s := open(t, dir, flatfile.WithClock(func() time.Time { return fixedNow.Add(time.Hour) }))
	ctx := t.Context()
	for name, data := range files {
		slug := strings.TrimSuffix(filepath.Base(name), ".md")
		e, err := s.Entries().FindBySlug(ctx, filepath.Base(filepath.Dir(name)), slug)
		if err != nil {
			t.Fatal(err)
		}
		before := e.UpdatedAt
		if err := s.Entries().Save(ctx, e); err != nil {
			t.Fatal(err)
		}
		if got := read(t, filepath.Join(dir, filepath.FromSlash(name))); got != data {
			t.Errorf("%s: an unchanged save rewrote the file:\n%s", name, got)
		}
		if !e.UpdatedAt.Equal(before) {
			t.Errorf("%s: updated_at moved from %v to %v", name, before, e.UpdatedAt)
		}
	}
	// A real change writes the file in the canonical form.
	e, _ := s.Entries().Find(ctx, idA)
	e.Data["title"] = "Changed"
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	want := "---\nid: " + idA + "\nstatus: published\ndate: 2024-05-01\ncreated_at: 2023-07-08T09:10:11Z\nupdated_at: 2024-06-01T13:00:00Z\ntitle: Changed\n---\n\nThe body.\n"
	if got := read(t, filepath.Join(dir, "collections", "blog", "by-hand.md")); got != want {
		t.Errorf("after a change:\n%s\nwant:\n%s", got, want)
	}
}

func TestSlugRenameMovesFile(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := t.Context()
	e := &content.Entry{Collection: "pages", Slug: "before", Data: map[string]any{"title": "Move me"}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Slug = "after"
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "before.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old file still exists: %v", err)
	}
	if file := read(t, filepath.Join(dir, "collections", "pages", "after.md")); !strings.Contains(file, "id: "+e.ID) {
		t.Errorf("new file:\n%s", file)
	}
	// Moving to another collection moves the file too.
	e.Collection = "blog"
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "after.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file not moved out of pages: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "blog", "after.md")); err != nil {
		t.Errorf("file not moved into blog: %v", err)
	}
	if n, _ := s.Entries().Count(ctx, content.NewQuery("pages")); n != 0 {
		t.Errorf("pages still has %d entries", n)
	}
	// No temporary files are left behind.
	matches, _ := filepath.Glob(filepath.Join(dir, "collections", "*", ".skriveri-*"))
	if len(matches) > 0 {
		t.Errorf("temporary files left: %v", matches)
	}
}

func TestMalformedFiles(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	good := "---\nid: " + idA + "\ntitle: Fine\n---\n"
	files := map[string]string{
		"collections/pages/good.md":              good,
		"collections/pages/bad-yaml.md":          "---\ntitle: [unclosed\n---\n",
		"collections/pages/unclosed.md":          "---\ntitle: x\n",
		"collections/pages/bad-status.md":        "---\nstatus: archived\n---\n",
		"collections/pages/bad-id.md":            "---\nid: 123\n---\n",
		"collections/pages/dup-key.md":           "---\ntitle: a\ntitle: b\n---\n",
		"collections/pages/not-a-map.md":         "---\n- a\n- b\n---\n",
		"collections/pages/bad-date.md":          "---\ndate: someday\n---\n",
		"collections/pages/dup-id.md":            good,
		"collections/pages/Bad_Name.md":          good,
		"collections/blog/bad-value.md":          "---\nid: " + idB + "\ntitle: Has a bad value\nviews: lots\n---\n",
		"collections/orphans/entry.md":           "---\ntitle: No collection\n---\n",
		"collections/broken.yaml":                "title: [oops\n",
		"blueprints/broken.yaml":                 "fields: 5\n",
		"blueprints/unknown-type.yaml":           "fields:\n  - handle: a\n    type: nope\n",
		"collections/pages/ignored.txt":          "not an entry",
		"collections/pages/.hidden.md":           "---\ntitle: [unclosed\n",
		"collections/pages/sub/deeper/nested.md": "---\ntitle: [unclosed\n",
		"collections/pages/Not A Site/nested.md": "---\ntitle: [unclosed\n",
		"collections/extra-key.yaml":             "title: X\nunknown: 1\n",
		"blueprints/Upper.yaml":                  "title: X\n",
		"collections/pages/empty-file.md":        "",
		"collections/pages/only-comment.md":      "---\n# nothing\n---\n",
	}
	for name, data := range files {
		write(t, filepath.Join(dir, filepath.FromSlash(name)), data)
	}
	s := open(t, dir)
	ctx := t.Context()

	for _, tc := range []struct{ file, contains string }{
		{"bad-yaml.md", "not valid YAML"},
		{"unclosed.md", "not closed"},
		{"bad-status.md", `status archived is invalid`},
		{"bad-id.md", "not a valid ID"},
		{"dup-key.md", "more than once"},
		{"not-a-map.md", "mapping"},
		{"bad-date.md", "date"},
		{"good.md", "already used by"}, // Files load in name order, so dup-id.md wins.
		{"Bad_Name.md", "not a valid slug"},
		{"bad-value.md", `field "views"`},
		{"orphans", `collection "orphans" is not defined`},
		{"broken.yaml", `collection "broken"`},
		{"broken.yaml", `blueprint "broken"`},
		{"unknown-type.yaml", `unknown type "nope"`},
		{"extra-key.yaml", "unknown"},
		{"Upper.yaml", "not a valid blueprint handle"},
	} {
		wantProblems(t, s, tc.file, tc.contains)
	}
	for _, p := range s.Problems() {
		if !strings.HasPrefix(p.Err.Error(), "skriveri: ") {
			t.Errorf("problem error lacks the skriveri: prefix: %v", p)
		}
		if strings.Contains(p.Path, ".hidden") || strings.Contains(p.Path, "nested") || strings.Contains(p.Path, "ignored.txt") {
			t.Errorf("hidden, nested, or non-Markdown file reported: %v", p)
		}
		if !strings.HasPrefix(p.Path, dir) {
			t.Errorf("problem path %q is not under the root", p.Path)
		}
	}
	// A file that was skipped is unreadable; one that loads despite its
	// problem is invalid.
	for file, want := range map[string]flatfile.ProblemKind{
		"bad-yaml.md":       flatfile.ProblemUnreadable,
		"Bad_Name.md":       flatfile.ProblemUnreadable,
		"good.md":           flatfile.ProblemUnreadable,
		"orphans":           flatfile.ProblemUnreadable,
		"bad-value.md":      flatfile.ProblemInvalid,
		"unknown-type.yaml": flatfile.ProblemInvalid,
	} {
		for _, p := range s.Problems() {
			if filepath.Base(p.Path) == file && p.Kind != want {
				t.Errorf("%s: kind %q, want %q (%v)", file, p.Kind, want, p.Err)
			}
		}
	}
	// Good files still load, and the store still works.
	if e, err := s.Entries().Find(ctx, idA); err != nil || e.Slug != "dup-id" {
		t.Errorf("good file: %v, %v", e, err)
	}
	if e, err := s.Entries().Find(ctx, idB); err != nil || e.Data["views"] != "lots" {
		t.Errorf("a file with an invalid value loads with the value as written: %+v, %v", e, err)
	}
	if _, err := s.Entries().FindBySlug(ctx, "pages", "empty-file"); err != nil {
		t.Errorf("empty file: %v", err)
	}
	if _, err := s.Entries().FindBySlug(ctx, "pages", "only-comment"); err != nil {
		t.Errorf("comment-only front matter: %v", err)
	}
	if _, err := s.Blueprints().Find(ctx, "unknown-type"); err != nil {
		t.Errorf("a blueprint with an unknown type is kept: %v", err)
	}
	if err := s.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "new", Data: map[string]any{"title": "New"}}); err != nil {
		t.Errorf("Save after malformed files: %v", err)
	}

	// Fixing a file clears its problem on reload.
	write(t, filepath.Join(dir, "collections", "pages", "bad-yaml.md"), "---\ntitle: fixed\n---\n")
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	for _, p := range s.Problems() {
		if filepath.Base(p.Path) == "bad-yaml.md" {
			t.Errorf("problem not cleared: %v", p)
		}
	}
	if _, err := s.Entries().FindBySlug(ctx, "pages", "bad-yaml"); err != nil {
		t.Errorf("fixed file not loaded: %v", err)
	}
}

func TestReloadPicksUpExternalChanges(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := t.Context()
	e := &content.Entry{Collection: "pages", Slug: "page", Data: map[string]any{"title": "Before"}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "collections", "pages", "page.md")
	write(t, path, strings.Replace(read(t, path), "title: Before", "title: After", 1))
	write(t, filepath.Join(dir, "collections", "pages", "added.md"), "---\ntitle: Added\n---\n")

	if got, _ := s.Entries().Find(ctx, e.ID); got.Data["title"] != "Before" {
		t.Fatalf("store without watching saw the change before Reload")
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Entries().Find(ctx, e.ID); got.Data["title"] != "After" {
		t.Errorf("Reload did not pick up the edit: %v", got.Data)
	}
	if _, err := s.Entries().FindBySlug(ctx, "pages", "added"); err != nil {
		t.Errorf("Reload did not pick up the new file: %v", err)
	}
	os.Remove(path)
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Entries().Find(ctx, e.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("Reload did not pick up the deletion: %v", err)
	}
}

// eventually polls cond until it is true or the deadline passes.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestWatcherPicksUpExternalChanges(t *testing.T) {
	dir := t.TempDir()
	open(t, dir) // Write the configuration.
	s, err := flatfile.Open(dir, flatfile.WithDebounce(10*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := t.Context()

	// A new file in an existing directory.
	write(t, filepath.Join(dir, "collections", "pages", "new.md"), "---\ntitle: New\n---\n\nBody\n")
	var id string
	eventually(t, "the new file", func() bool {
		e, err := s.Entries().FindBySlug(ctx, "pages", "new")
		if err == nil {
			id = e.ID
		}
		return err == nil
	})
	// The backfilled ID is written to the file and stays stable.
	eventually(t, "the ID written back", func() bool {
		return strings.Contains(read(t, filepath.Join(dir, "collections", "pages", "new.md")), "id: "+id)
	})

	// An edit to an existing file.
	path := filepath.Join(dir, "collections", "pages", "new.md")
	write(t, path, strings.Replace(read(t, path), "title: New", "title: Edited", 1))
	eventually(t, "the edit", func() bool {
		e, err := s.Entries().Find(ctx, id)
		return err == nil && e.Data["title"] == "Edited"
	})

	// A new collection whose directory is created after the store opened,
	// and a file inside it.
	write(t, filepath.Join(dir, "collections", "news.yaml"), "title: News\nblueprint: page\n")
	write(t, filepath.Join(dir, "collections", "news", "first.md"), "---\ntitle: First\n---\n")
	eventually(t, "the new collection's entry", func() bool {
		_, err := s.Entries().FindBySlug(ctx, "news", "first")
		return err == nil
	})
	// A file added later to the new directory is seen too, so the new
	// directory is watched.
	write(t, filepath.Join(dir, "collections", "news", "second.md"), "---\ntitle: Second\n---\n")
	eventually(t, "a file in the new directory", func() bool {
		_, err := s.Entries().FindBySlug(ctx, "news", "second")
		return err == nil
	})

	// A deletion.
	os.Remove(path)
	eventually(t, "the deletion", func() bool {
		_, err := s.Entries().Find(ctx, id)
		return errors.Is(err, storage.ErrNotFound)
	})

	// A rename, as git does on checkout.
	if err := os.Rename(filepath.Join(dir, "collections", "news", "first.md"), filepath.Join(dir, "collections", "news", "renamed.md")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the rename", func() bool {
		_, err1 := s.Entries().FindBySlug(ctx, "news", "renamed")
		_, err2 := s.Entries().FindBySlug(ctx, "news", "first")
		return err1 == nil && errors.Is(err2, storage.ErrNotFound)
	})

	// After Close, changes are no longer seen, and Close is idempotent.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// Opening a store never creates its root: a missing root is an empty store,
// reported as missing, until the first save creates it.
func TestOpenDoesNotCreateTheRoot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "content")
	s, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := t.Context()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Open created the root: %v", err)
	}
	if cols, err := s.Collections().All(ctx); err != nil || len(cols) != 0 {
		t.Fatalf("collections = %v, %v", cols, err)
	}
	problems := s.Problems()
	if len(problems) != 1 || problems[0].Kind != flatfile.ProblemMissing || problems[0].Path != dir {
		t.Fatalf("problems = %v", problems)
	}
	if err := s.Reload(); err != nil {
		t.Fatalf("reloading a missing root: %v", err)
	}

	if err := s.Blueprints().Save(ctx, storagetest.PageBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := s.Collections().Save(ctx, &content.Collection{Handle: "pages", Blueprint: "page"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Entries().Save(ctx, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}}); err != nil {
		t.Fatal(err)
	}
	if problems := s.Problems(); len(problems) != 0 {
		t.Fatalf("problems after saving = %v", problems)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "about.md")); err != nil {
		t.Fatal(err)
	}
}

// A watching store whose root is missing sees the root when it is created,
// by anyone, and again after it is removed and created anew.
func TestTheWatcherSeesARootCreatedLater(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "app", "content")
	s, err := flatfile.Open(dir, flatfile.WithDebounce(10*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := t.Context()

	// Created by hand, a directory at a time, as a git checkout would.
	writeTree := func(title string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(parent, "app"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "blueprints", "page.yaml"), "fields:\n  - handle: title\n    type: text\n")
		write(t, filepath.Join(dir, "collections", "pages.yaml"), "blueprint: page\n")
		write(t, filepath.Join(dir, "collections", "pages", "about.md"), "---\ntitle: "+title+"\n---\n")
	}
	writeTree("About")
	eventually(t, "the entry under the new root", func() bool {
		e, err := s.Entries().FindBySlug(ctx, "pages", "about")
		return err == nil && e.Data["title"] == "About"
	})
	if problems := s.Problems(); len(problems) != 0 {
		t.Fatalf("problems = %v", problems)
	}
	// The new root is watched in full.
	write(t, filepath.Join(dir, "collections", "pages", "more.md"), "---\ntitle: More\n---\n")
	eventually(t, "a file added to the new root", func() bool {
		_, err := s.Entries().FindBySlug(ctx, "pages", "more")
		return err == nil
	})

	// Removed, the store is empty and the root is missing.
	if err := os.RemoveAll(filepath.Join(parent, "app")); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the removal", func() bool {
		cols, err := s.Collections().All(ctx)
		return err == nil && len(cols) == 0
	})
	if problems := s.Problems(); len(problems) != 1 || problems[0].Kind != flatfile.ProblemMissing {
		t.Fatalf("problems = %v", problems)
	}
	// Created again, it is seen again.
	writeTree("Again")
	eventually(t, "the root created again", func() bool {
		e, err := s.Entries().FindBySlug(ctx, "pages", "about")
		return err == nil && e.Data["title"] == "Again"
	})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenErrors(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "x")
	if _, err := flatfile.Open(filepath.Join(file, "sub"), flatfile.WithoutWatching()); err == nil {
		t.Errorf("Open under a file succeeded")
	}
	if _, err := flatfile.Open(file, flatfile.WithoutWatching()); err == nil {
		t.Errorf("Open of a file succeeded")
	}
}

func TestSaveDoesNotReplaceAnUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	broken := "---\ntitle: [unclosed\n---\n\nHand-written work.\n"
	dupID := "---\nid: " + idA + "\nstatus: published\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\ntitle: Second copy\n---\n"
	files := map[string]string{
		"collections/pages/a-first.md": "---\nid: " + idA + "\ntitle: First\n---\n",
		"collections/pages/broken.md":  broken,
		"collections/pages/dup-id.md":  dupID,
	}
	for name, data := range files {
		write(t, filepath.Join(dir, filepath.FromSlash(name)), data)
	}
	s := open(t, dir)
	ctx := t.Context()

	for _, slug := range []string{"broken", "dup-id"} {
		e := &content.Entry{Collection: "pages", Slug: slug, Data: map[string]any{"title": "New"}}
		err := s.Entries().Save(ctx, e)
		var taken *storage.SlugTakenError
		if !errors.As(err, &taken) || !errors.Is(err, storage.ErrSlugTaken) {
			t.Fatalf("creating %s over an unindexed file: got %v, want a *SlugTakenError", slug, err)
		}
		if want := filepath.Join(dir, "collections", "pages", slug+".md"); taken.File != want || taken.ID != "" {
			t.Errorf("SlugTakenError = %+v, want File %s and no ID", taken, want)
		}
		if !strings.Contains(err.Error(), "fix or remove") {
			t.Errorf("error %q does not say what to fix", err)
		}
	}
	// Renaming an indexed entry onto the file is refused too.
	e := &content.Entry{Collection: "pages", Slug: "fine", Data: map[string]any{"title": "Fine"}}
	if err := s.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Slug = "broken"
	if err := s.Entries().Save(ctx, e); !errors.Is(err, storage.ErrSlugTaken) {
		t.Errorf("renaming onto an unindexed file: got %v, want ErrSlugTaken", err)
	}
	if got := read(t, filepath.Join(dir, "collections", "pages", "broken.md")); got != broken {
		t.Errorf("broken.md was changed:\n%s", got)
	}
	if got := read(t, filepath.Join(dir, "collections", "pages", "dup-id.md")); got != dupID {
		t.Errorf("dup-id.md was changed:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "fine.md")); err != nil {
		t.Errorf("fine.md was moved: %v", err)
	}
}

func TestWithoutBackfillLeavesFilesAlone(t *testing.T) {
	dir := t.TempDir()
	open(t, dir) // Write the configuration.
	path := filepath.Join(dir, "collections", "blog", "by-hand.md")
	handWritten := "---\ntitle: Written by hand\n---\n\nHello.\n"
	write(t, path, handWritten)
	mtime := time.Date(2023, 7, 8, 9, 10, 11, 0, time.UTC)
	os.Chtimes(path, mtime, mtime)

	s, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithoutBackfill())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if got := read(t, path); got != handWritten {
		t.Fatalf("a store without backfill rewrote the file:\n%s", got)
	}
	e, err := s.Entries().FindBySlug(t.Context(), "blog", "by-hand")
	if err != nil {
		t.Fatal(err)
	}
	if !content.ValidID(e.ID) || !e.CreatedAt.Equal(mtime) || e.Data["title"] != "Written by hand" {
		t.Errorf("entry = %+v", e)
	}
	// The in-memory ID is stable across reloads, so an agent can cite it.
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	again, err := s.Entries().Find(t.Context(), e.ID)
	if err != nil || again.Slug != "by-hand" {
		t.Errorf("ID changed on reload: %v", err)
	}
	if got := read(t, path); got != handWritten {
		t.Errorf("reload rewrote the file:\n%s", got)
	}
	// An edit that leaves the id line out does not change the ID either,
	// though it changes the file's modification time.
	edited := "---\ntitle: Edited by hand\n---\n\nChanged.\n"
	write(t, path, edited)
	later := mtime.Add(48 * time.Hour)
	os.Chtimes(path, later, later)
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	after, err := s.Entries().Find(t.Context(), e.ID)
	if err != nil || after.Data["title"] != "Edited by hand" {
		t.Errorf("ID changed after the file was edited: %v", err)
	}
}
