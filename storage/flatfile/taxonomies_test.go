package flatfile_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// openTaxonomies opens a store with a "tags" taxonomy whose blueprint has
// a summary, a markdown body, and a date.
func openTaxonomies(t *testing.T, dir string, opts ...flatfile.Option) *flatfile.Store {
	t.Helper()
	s := open(t, dir, opts...)
	ctx := t.Context()
	bp := &content.Blueprint{Handle: "tag", Fields: []content.Field{
		{Handle: "summary", Type: "textarea"},
		{Handle: "since", Type: "date"},
		{Handle: "content", Type: "markdown"},
	}}
	if err := s.Blueprints().Save(ctx, bp); err != nil {
		t.Fatal(err)
	}
	if err := s.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "tags", Title: "Tags", Route: "/tags/{slug}", Blueprint: "tag"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTermFormat(t *testing.T) {
	dir := t.TempDir()
	s := openTaxonomies(t, dir)
	if got := read(t, filepath.Join(dir, "taxonomies", "tags.yaml")); got != "title: Tags\nroute: /tags/{slug}\nblueprint: tag\n" {
		t.Errorf("taxonomy file:\n%s", got)
	}
	term := &content.Term{Taxonomy: "tags", Slug: "laravel-go", Title: "Laravel Go", Data: map[string]any{
		"zeta":    "not in the blueprint",
		"content": "# Laravel Go\n\nA framework.",
		"since":   time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC),
		"summary": "Go, the Laravel way.",
		"alpha":   int64(1),
	}}
	if err := s.Terms().Save(t.Context(), term); err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: Laravel Go\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\nsummary: Go, the Laravel way.\nsince: 2025-03-01\nalpha: 1\nzeta: not in the blueprint\n---\n\n# Laravel Go\n\nA framework.\n"
	path := filepath.Join(dir, "taxonomies", "tags", "laravel-go.md")
	if got := read(t, path); got != want {
		t.Errorf("term file:\n%s\nwant:\n%s", got, want)
	}

	// A term without a title or data is its timestamps only.
	if err := s.Terms().Save(t.Context(), &content.Term{Taxonomy: "tags", Slug: "go"}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "taxonomies", "tags", "go.md")); got != "---\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\n---\n" {
		t.Errorf("bare term file:\n%s", got)
	}

	// Reopened, the store reads the same term back.
	again := open(t, dir)
	got, err := again.Terms().Find(t.Context(), "tags", "laravel-go")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Laravel Go" || got.Data["content"] != "# Laravel Go\n\nA framework." || !got.Data["since"].(time.Time).Equal(time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("reopened term = %+v", got)
	}
	if err := again.Terms().Save(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != want {
		t.Errorf("saving the term read back changed its file")
	}
}

func TestHandWrittenTermFiles(t *testing.T) {
	dir := t.TempDir()
	openTaxonomies(t, dir)
	write(t, filepath.Join(dir, "taxonomies", "tags", "go.md"), "---\ntitle: Go\n# A comment.\nsummary: Simple.\n---\n\nBody text.\n")
	write(t, filepath.Join(dir, "taxonomies", "tags", "Bad Name.md"), "---\ntitle: Bad\n---\n")
	write(t, filepath.Join(dir, "taxonomies", "tags", "slugged.md"), "---\nslug: other\n---\n")
	write(t, filepath.Join(dir, "taxonomies", "tags", "broken.md"), "---\ntitle: [unclosed\n---\n")
	write(t, filepath.Join(dir, "taxonomies", "tags", "dated.md"), "---\nsince: not a date\n---\n")
	write(t, filepath.Join(dir, "taxonomies", "colors", "red.md"), "---\ntitle: Red\n---\n")
	write(t, filepath.Join(dir, "taxonomies", "Bad.yaml"), "title: Bad\n")
	write(t, filepath.Join(dir, "taxonomies", "sizes.yaml"), "title: Sizes\nunknown: 1\n")
	modTime := time.Date(2023, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, "taxonomies", "tags", "go.md"), modTime, modTime); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir)
	ctx := t.Context()

	got, err := s.Terms().Find(ctx, "tags", "go")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Go" || got.Data["summary"] != "Simple." || got.Data["content"] != "Body text." {
		t.Errorf("hand-written term = %+v", got)
	}
	if !got.CreatedAt.Equal(modTime) || !got.UpdatedAt.Equal(modTime) {
		t.Errorf("timestamps of a file without them = %v, %v; want its modification time %v", got.CreatedAt, got.UpdatedAt, modTime)
	}
	if raw := read(t, filepath.Join(dir, "taxonomies", "tags", "go.md")); raw != "---\ntitle: Go\n# A comment.\nsummary: Simple.\n---\n\nBody text.\n" {
		t.Errorf("reading a term file without timestamps rewrote it:\n%s", raw)
	}
	if _, err := s.Terms().Find(ctx, "tags", "dated"); err != nil {
		t.Errorf("a term with an invalid field value is not in use: %v", err)
	}

	wantProblems(t, s, "Bad Name.md", "not a valid term slug")
	wantProblems(t, s, "slugged.md", "comes from the file's name")
	wantProblems(t, s, "broken.md", "not valid YAML")
	wantProblems(t, s, "dated.md", `field "since"`)
	wantProblems(t, s, "colors", `taxonomy "colors" is not defined`)
	wantProblems(t, s, "Bad.yaml", "not a valid taxonomy handle")
	wantProblems(t, s, "sizes.yaml", "unknown")
	for _, p := range s.Problems() {
		if filepath.Base(p.Path) == "dated.md" && p.Kind != flatfile.ProblemInvalid {
			t.Errorf("an invalid field value is %s, want %s", p.Kind, flatfile.ProblemInvalid)
		}
	}
	list, _ := s.Terms().All(ctx, "tags")
	if len(list) != 2 {
		t.Errorf("All = %d terms, want go and dated", len(list))
	}
}

func TestTermsWithoutEntries(t *testing.T) {
	dir := t.TempDir()
	full := openTaxonomies(t, dir)
	if err := full.Terms().Save(t.Context(), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"}); err != nil {
		t.Fatal(err)
	}
	s, err := flatfile.Open(dir, flatfile.WithoutWatching(), flatfile.WithoutEntries())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.Taxonomies().Find(ctx, "tags"); err != nil {
		t.Errorf("a store WithoutEntries does not read taxonomies: %v", err)
	}
	list, err := s.Terms().All(ctx, "tags")
	if err != nil || len(list) != 0 {
		t.Errorf("All = %v, %v; want no terms WithoutEntries", list, err)
	}
	if err := s.Terms().Save(ctx, &content.Term{Taxonomy: "tags", Slug: "zig"}); err == nil {
		t.Errorf("saving a term WithoutEntries succeeded")
	}
	if err := s.Terms().Delete(ctx, "tags", "go"); err == nil {
		t.Errorf("deleting a term WithoutEntries succeeded")
	}
	if _, err := os.Stat(filepath.Join(dir, "taxonomies", "tags", "go.md")); err != nil {
		t.Errorf("the term file is gone: %v", err)
	}
	// Composed with another term repository, deleting the taxonomy is
	// refused while that repository has terms of it.
	composed := storage.Compose(s, s.Entries(), storage.WithTerms(full.Terms()))
	if err := composed.Taxonomies().Delete(ctx, "tags"); !errors.Is(err, storage.ErrTaxonomyNotEmpty) {
		t.Errorf("deleting a taxonomy with terms in the term repository: %v", err)
	}
}

func TestTermPathsStayInside(t *testing.T) {
	dir := t.TempDir()
	s := openTaxonomies(t, dir)
	for _, bad := range []string{"../x", "a/b"} {
		if err := s.Taxonomies().Save(t.Context(), &content.Taxonomy{Handle: bad}); err == nil {
			t.Errorf("saving taxonomy %q succeeded", bad)
		}
		if err := s.Terms().Save(t.Context(), &content.Term{Taxonomy: "tags", Slug: bad}); err == nil {
			t.Errorf("saving term %q succeeded", bad)
		}
	}
}

func TestTermSaveDoesNotReplaceAnUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	openTaxonomies(t, dir)
	path := filepath.Join(dir, "taxonomies", "tags", "broken.md")
	broken := "---\ntitle: [unclosed\n---\n\nHand-written work.\n"
	write(t, path, broken)
	s := openTaxonomies(t, dir)

	err := s.Terms().Save(t.Context(), &content.Term{Taxonomy: "tags", Slug: "broken", Data: map[string]any{"summary": "New"}})
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "fix or remove") {
		t.Errorf("saving over an unreadable term file: got %v, want an error naming %s and what to fix", err, path)
	}
	if got := read(t, path); got != broken {
		t.Errorf("broken.md was changed:\n%s", got)
	}
}
