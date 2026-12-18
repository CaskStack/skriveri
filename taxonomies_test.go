package skriveri_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// taxonomyRoles are the roles of the taxonomy tests.
var taxonomyRoles = fakeRoles{
	"tagger":   {"edit tags terms", "view entries"},
	"pruner":   {"delete terms"},
	"cleaner":  {"delete terms", "view entries", "edit blog entries", "publish blog entries"},
	"retagger": {"edit tags terms", "view entries", "edit blog entries", "publish blog entries"},
	"reader":   {"view tags terms"},
	"writer":   {"create blog entries", "edit blog entries", "publish blog entries", "view entries"},
}

// taxonomySite is a site whose blog and pages blueprints have a "topics"
// field holding terms of the "tags" taxonomy, which has a route and a
// blueprint ("tag": a summary and a markdown body).
func taxonomySite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	exts := []skriveri.Extension{taxonomyRoles}
	client, cms := newExtendedCMS(t, dir, exts, nil, append([]laraveltest.Option{local}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

func writeTaxonomyConfig(t *testing.T, dir string) {
	t.Helper()
	topics := content.Field{Handle: "topics", Type: content.TermsFieldType, Display: "Topics", Config: map[string]any{"taxonomy": "tags"}}
	blog, page := storagetest.BlogBlueprint(), storagetest.PageBlueprint()
	blog.Fields = append(blog.Fields, topics)
	page.Fields = append(page.Fields, topics)
	tag := &content.Blueprint{Handle: "tag", Fields: []content.Field{
		{Handle: "summary", Type: "textarea", Config: map[string]any{"max_length": 50}},
		{Handle: "content", Type: "markdown"},
	}}
	for _, bp := range []*content.Blueprint{blog, page, tag} {
		if err := content.SaveBlueprint(filepath.Join(dir, "blueprints", bp.Handle+".yaml"), bp); err != nil {
			t.Fatal(err)
		}
	}
	if err := content.SaveTaxonomy(filepath.Join(dir, "taxonomies", "tags.yaml"), &content.Taxonomy{Handle: "tags", Title: "Tags", Route: "/tags/{slug}", Blueprint: "tag"}); err != nil {
		t.Fatal(err)
	}
}

// tagged saves an entry with topics through the service.
func (s *site) tagged(t *testing.T, collection, slug string, status content.Status, date time.Time, topics ...any) *content.Entry {
	t.Helper()

	return s.save(t, &content.Entry{Collection: collection, Slug: slug, Status: status, Date: date, Data: map[string]any{"title": strings.ToUpper(slug[:1]) + slug[1:], "topics": topics}})
}

func summaries(list []skriveri.TermSummary) string {
	var parts []string
	for _, s := range list {
		parts = append(parts, s.Slug+"="+strconv.Itoa(s.Count))
	}

	return strings.Join(parts, " ")
}

func TestTermsAreListedWithCounts(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		ctx := s.ctx()
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		first := s.tagged(t, "blog", "first", "", day, "Laravel Go", "go", "GO")
		if got := first.Data["topics"]; !reflect.DeepEqual(got, []string{"laravel-go", "go"}) {
			t.Errorf("SaveEntry stored topics %#v, want slugified and de-duplicated", got)
		}
		s.tagged(t, "blog", "second", content.StatusDraft, day.AddDate(0, 0, 1), "go")
		s.tagged(t, "pages", "about", "", time.Time{}, "go", "cms")
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "zig", Title: "Zig", Data: map[string]any{"summary": "Small."}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go lang"}); err != nil {
			t.Fatal(err)
		}

		list, total, err := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := summaries(list); total != 4 || got != "cms=1 go=3 laravel-go=1 zig=0" {
			t.Errorf("Terms = %s (%d), want by title: cms=1 go=3 laravel-go=1 zig=0", got, total)
		}
		if list[1].Title != "Go lang" || !list[1].Stored || list[0].Title != "Cms" || list[0].Stored || list[0].UpdatedAt != (time.Time{}) {
			t.Errorf("titles and stored: %+v", list)
		}
		list, _, _ = s.cms.Terms(ctx, "tags", skriveri.TermsOptions{Sort: "count", Desc: true, Limit: 2})
		if got := summaries(list); got != "go=3 cms=1" {
			t.Errorf("by count, most first, two = %s", got)
		}
		list, total, _ = s.cms.Terms(ctx, "tags", skriveri.TermsOptions{Search: "LANG"})
		if got := summaries(list); total != 1 || got != "go=3" {
			t.Errorf("search LANG = %s (%d), want go, by its title", got, total)
		}
		list, _, _ = s.cms.Terms(ctx, "tags", skriveri.TermsOptions{Search: "laravel-"})
		if got := summaries(list); got != "laravel-go=1" {
			t.Errorf("search by slug = %s", got)
		}
		if _, _, err := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{Sort: "date"}); err == nil || !strings.Contains(err.Error(), `"count"`) {
			t.Errorf("an unknown sort: %v", err)
		}
		if _, _, err := s.cms.Terms(ctx, "nope", skriveri.TermsOptions{}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Terms of an unknown taxonomy: %v", err)
		}

		// A term that entries use but that has no data is still a term.
		term, err := s.cms.Term(ctx, "tags", "laravel-go")
		if err != nil || term.DisplayTitle() != "Laravel Go" || !term.CreatedAt.IsZero() {
			t.Errorf("Term(laravel-go) = %+v, %v", term, err)
		}
		if _, err := s.cms.Term(ctx, "tags", "rust"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Term(rust) = %v, want not found", err)
		}
		if n, err := s.cms.TermUsage(ctx, "tags", "go"); err != nil || n != 3 {
			t.Errorf("TermUsage(go) = %d, %v; want 3", n, err)
		}
		if n, _ := s.cms.TermUsage(ctx, "tags", "zig"); n != 0 {
			t.Errorf("TermUsage(zig) = %d", n)
		}
	})
}

func TestATermTitleWithANulCharacterIsRefusedOnEveryDriver(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		_, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: "nul", Title: "a\x00b"})
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("SaveTerm = %v, want a *content.ValidationError", err)
		}
		if fe := verr.For(content.TermAttrTitle); fe == nil || fe.Rule != "nul_character" {
			t.Fatalf("errors = %v, want nul_character on the title", verr.Errors)
		}
		if _, err := s.cms.Term(s.ctx(), "tags", "nul"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("the refused term was stored: %v", err)
		}
	})
}

func TestSaveTermValidates(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		ctx := s.ctx()
		_, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "Not A Slug", Title: "two\nlines", Data: map[string]any{"summary": strings.Repeat("x", 51), "color": "red"}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("SaveTerm = %v, want a *content.ValidationError", err)
		}
		var fields []string
		for _, fe := range verr.Errors {
			fields = append(fields, fe.Field+":"+fe.Rule)
		}
		if got := strings.Join(fields, " "); got != "slug:slug title:single_line summary:max_length color:unknown" {
			t.Errorf("errors = %s", got)
		}
		if verr.Taxonomy != "tags" || verr.Blueprint != "tag" || !strings.Contains(err.Error(), `term "Not A Slug"`) || !strings.Contains(err.Error(), `taxonomy "tags"`) {
			t.Errorf("the error does not name the taxonomy, term, and blueprint: %v", err)
		}
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "nope", Slug: "go"}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("SaveTerm into an unknown taxonomy: %v", err)
		}
		saved, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Title: "  Go  ", Data: map[string]any{"summary": "Simple.", "content": ""}})
		if err != nil {
			t.Fatal(err)
		}
		if saved.Title != "Go" || saved.Data["summary"] != "Simple." || len(saved.Data) != 1 || saved.CreatedAt.IsZero() {
			t.Errorf("saved = %+v", saved)
		}
		if err := s.cms.ValidateTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Data: map[string]any{"summary": 3}}); err == nil {
			t.Errorf("ValidateTerm accepted a number as a summary")
		}
		schema, err := s.cms.TermSchema(ctx, "tags")
		if err != nil {
			t.Fatal(err)
		}
		props := schema["properties"].(map[string]any)
		if props["title"] == nil || props["summary"] == nil || props["content"] == nil || schema["title"] != "Tags term" {
			t.Errorf("TermSchema = %v", schema)
		}
	})
}

func TestRenameAndMergeTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		ctx := s.ctx()
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		a := s.tagged(t, "blog", "a", "", day, "go", "cms")
		b := s.tagged(t, "blog", "b", "", day, "golang", "go")
		p := s.tagged(t, "pages", "p", "", time.Time{}, "go")
		other := s.tagged(t, "blog", "other", "", day, "cms")
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go", Data: map[string]any{"summary": "Simple."}}); err != nil {
			t.Fatal(err)
		}
		topics := func(e *content.Entry) []string {
			t.Helper()
			got, err := s.cms.Entry(ctx, e.ID)
			if err != nil {
				t.Fatal(err)
			}
			list, _ := got.Data["topics"].([]string)
			return list
		}

		// The new slug is in use: renaming refuses, merging joins.
		if _, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); !errors.Is(err, skriveri.ErrExists) || !strings.Contains(err.Error(), "merge") {
			t.Fatalf("renaming onto a term in use: %v, want ErrExists saying to merge", err)
		}
		if _, err := s.cms.RenameTerm(ctx, "tags", "go", "Bad Slug", false); err == nil || !strings.Contains(err.Error(), `"bad-slug"`) {
			t.Errorf("renaming to an invalid slug: %v, want one suggesting bad-slug", err)
		}
		if _, err := s.cms.RenameTerm(ctx, "tags", "rust", "rustlang", false); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("renaming a term that does not exist: %v", err)
		}

		n, err := s.cms.RenameTerm(ctx, "tags", "go", "go-lang", false)
		if err != nil || n != 3 {
			t.Fatalf("RenameTerm(go, go-lang) = %d, %v; want 3 entries", n, err)
		}
		if got := topics(a); !reflect.DeepEqual(got, []string{"go-lang", "cms"}) {
			t.Errorf("a's topics = %v", got)
		}
		if got := topics(p); !reflect.DeepEqual(got, []string{"go-lang"}) {
			t.Errorf("the page's topics = %v: renaming reaches every collection", got)
		}
		if got := topics(other); !reflect.DeepEqual(got, []string{"cms"}) {
			t.Errorf("an entry without the term changed: %v", got)
		}
		moved, err := s.cms.Term(ctx, "tags", "go-lang")
		if err != nil || moved.Title != "Go" || moved.Data["summary"] != "Simple." {
			t.Errorf("the term's data did not move: %+v, %v", moved, err)
		}
		if _, err := s.cms.Term(ctx, "tags", "go"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("the old term is still there: %v", err)
		}

		// Merging keeps the target's data and one copy of the slug.
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "golang", Title: "Golang"}); err != nil {
			t.Fatal(err)
		}
		n, err = s.cms.RenameTerm(ctx, "tags", "go-lang", "golang", true)
		if err != nil || n != 3 {
			t.Fatalf("merge = %d, %v; want 3 entries", n, err)
		}
		if got := topics(b); !reflect.DeepEqual(got, []string{"golang"}) {
			t.Errorf("b held both; topics = %v, want golang once", got)
		}
		if term, _ := s.cms.Term(ctx, "tags", "golang"); term.Title != "Golang" {
			t.Errorf("merge replaced the target's data: %+v", term)
		}
		list, _, _ := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{})
		if got := summaries(list); got != "cms=2 golang=3" {
			t.Errorf("after the merge, terms = %s", got)
		}
		if n, err := s.cms.RenameTerm(ctx, "tags", "golang", "golang", false); err != nil || n != 0 {
			t.Errorf("renaming a term to itself = %d, %v", n, err)
		}
	})
}

func TestDeleteTerm(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		ctx := s.ctx()
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		a := s.tagged(t, "blog", "a", "", day, "go")
		b := s.tagged(t, "blog", "b", "", day, "go", "cms")
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "unused"}); err != nil {
			t.Fatal(err)
		}

		// Without removing it from entries, only the data goes.
		n, err := s.cms.DeleteTerm(ctx, "tags", "go", false)
		if err != nil || n != 0 {
			t.Fatalf("DeleteTerm(go, keep entries) = %d, %v", n, err)
		}
		if term, err := s.cms.Term(ctx, "tags", "go"); err != nil || term.Title != "" {
			t.Errorf("after deleting its data, go = %+v, %v; want a term without data", term, err)
		}
		n, err = s.cms.DeleteTerm(ctx, "tags", "go", true)
		if err != nil || n != 2 {
			t.Fatalf("DeleteTerm(go, from entries) = %d, %v; want 2", n, err)
		}
		got, _ := s.cms.Entry(ctx, a.ID)
		if _, ok := got.Data["topics"]; ok {
			t.Errorf("a's only topic was removed, but the field is still %v", got.Data["topics"])
		}
		got, _ = s.cms.Entry(ctx, b.ID)
		if !reflect.DeepEqual(got.Data["topics"], []string{"cms"}) {
			t.Errorf("b's topics = %v", got.Data["topics"])
		}
		if _, err := s.cms.DeleteTerm(ctx, "tags", "go", true); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("deleting a term that is gone: %v", err)
		}
		if n, err := s.cms.DeleteTerm(ctx, "tags", "unused", true); err != nil || n != 0 {
			t.Errorf("deleting a stored term no entry uses = %d, %v", n, err)
		}
		if _, err := s.cms.Term(ctx, "tags", "unused"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("unused is still there: %v", err)
		}
	})
}

func TestTermEntries(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		ctx := s.ctx()
		day := func(d int) time.Time { return time.Date(2024, 5, d, 0, 0, 0, 0, time.UTC) }
		s.tagged(t, "blog", "old", "", day(1), "go")
		s.tagged(t, "blog", "new", "", day(9), "go")
		s.tagged(t, "blog", "draft", content.StatusDraft, day(5), "go")
		s.tagged(t, "blog", "untagged", "", day(4), "cms")
		s.tagged(t, "pages", "page", "", time.Time{}, "go")
		slugsOf := func(list []*content.Entry) string {
			var out []string
			for _, e := range list {
				out = append(out, e.Slug)
			}
			return strings.Join(out, " ")
		}
		list, total, err := s.cms.TermEntries(ctx, "tags", "go", content.EntryQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if got := slugsOf(list); total != 4 || got != "new draft old page" {
			t.Errorf("TermEntries = %s (%d), want newest first, undated last: new draft old page (4)", got, total)
		}
		list, total, _ = s.cms.TermEntries(ctx, "tags", "go", content.EntryQuery{Limit: 2, Offset: 1})
		if got := slugsOf(list); total != 4 || got != "draft old" {
			t.Errorf("page 2 of 2 = %s (%d)", got, total)
		}
		list, total, _ = s.cms.TermEntries(ctx, "tags", "go", content.EntryQuery{Status: content.StatusPublished, Orders: []content.Order{{Field: "title"}}})
		if got := slugsOf(list); total != 3 || got != "new old page" {
			t.Errorf("published by title = %s (%d)", got, total)
		}
		list, _, _ = s.cms.TermEntries(ctx, "tags", "go", content.EntryQuery{Collection: "pages"})
		if got := slugsOf(list); got != "page" {
			t.Errorf("in pages only = %s", got)
		}
		if _, _, err := s.cms.TermEntries(ctx, "nope", "go", content.EntryQuery{}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("an unknown taxonomy: %v", err)
		}
	})
}

func TestTheServiceChecksTermPermissions(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	s.tagged(t, "blog", "a", "", day, "go")

	wantForbidden(t, "a writer lists terms", func() error { _, _, err := s.cms.Terms(s.as("writer"), "tags", skriveri.TermsOptions{}); return err }(), "view tags terms")
	wantAllowed(t, "a reader lists terms", func() error { _, _, err := s.cms.Terms(s.as("reader"), "tags", skriveri.TermsOptions{}); return err }())
	wantForbidden(t, "a reader saves a term", func() error {
		_, err := s.cms.SaveTerm(s.as("reader"), &content.Term{Taxonomy: "tags", Slug: "go"})
		return err
	}(), "edit tags terms")
	wantAllowed(t, "a tagger saves a term", func() error {
		_, err := s.cms.SaveTerm(s.as("tagger"), &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"})
		return err
	}())
	// The check comes before validation.
	wantForbidden(t, "a reader saves an invalid term", func() error {
		_, err := s.cms.SaveTerm(s.as("reader"), &content.Term{Taxonomy: "tags", Slug: "Bad Slug"})
		return err
	}(), "edit tags terms")
	wantForbidden(t, "a tagger deletes a term", func() error { _, err := s.cms.DeleteTerm(s.as("tagger"), "tags", "go", true); return err }(), "delete tags terms")
	wantForbidden(t, "a pruner renames a term", func() error { _, err := s.cms.RenameTerm(s.as("pruner"), "tags", "go", "golang", false); return err }(), "edit tags terms")
	// Renaming a used term changes the entries, so it needs the right to save them.
	wantForbidden(t, "a tagger renames a term a blog entry uses", func() error { _, err := s.cms.RenameTerm(s.as("tagger"), "tags", "go", "golang", false); return err }(), "edit blog entries")
	wantAllowed(t, "a retagger renames a term", func() error { _, err := s.cms.RenameTerm(s.as("retagger"), "tags", "go", "golang", false); return err }())
	wantAllowed(t, "a pruner, whose delete implies view, reads a term", func() error { _, err := s.cms.Term(s.as("pruner"), "tags", "golang"); return err }())
	wantForbidden(t, "a pruner removes a term from a blog entry", func() error { _, err := s.cms.DeleteTerm(s.as("pruner"), "tags", "golang", true); return err }(), "view blog entries")
	wantAllowed(t, "a pruner deletes a term's data", func() error { _, err := s.cms.DeleteTerm(s.as("pruner"), "tags", "golang", false); return err }())
	wantForbidden(t, "a tagger creates a taxonomy", s.cms.CreateTaxonomy(s.as("tagger"), &content.Taxonomy{Handle: "colors"}), "create taxonomies")

	// A writer types a new term into an entry with no term permission.
	saved, err := s.cms.SaveEntry(s.as("writer"), &content.Entry{Collection: "blog", Slug: "b", Data: map[string]any{"title": "B", "topics": []any{"Brand New"}}})
	if err != nil || !reflect.DeepEqual(saved.Data["topics"], []string{"brand-new"}) {
		t.Errorf("a writer tags an entry with a new term: %v, %v", saved, err)
	}

	list, err := s.cms.Taxonomies(s.as("writer"))
	if err != nil || len(list) != 0 {
		t.Errorf("a writer's taxonomies = %v, %v; want none", list, err)
	}
	if list, _ := s.cms.Taxonomies(s.as("reader")); len(list) != 1 {
		t.Errorf("a reader's taxonomies = %v", list)
	}
	if err := s.cms.Authorize(s.as("reader"), skriveri.TermAbility(content.TermEdit, "tags")); err == nil {
		t.Errorf("Authorize(edit tags terms) for a reader = nil")
	} else {
		var ferr *skriveri.ForbiddenError
		if !errors.As(err, &ferr) || ferr.Taxonomy != "tags" || ferr.Action != "edit" {
			t.Errorf("Authorize = %#v", err)
		}
	}
}

func TestCreateTaxonomy(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)
	ctx := s.ctx()
	if err := s.cms.CreateTaxonomy(ctx, &content.Taxonomy{Handle: "tags"}); !errors.Is(err, skriveri.ErrExists) {
		t.Errorf("creating an existing taxonomy: %v", err)
	}
	var cerr *content.ConfigError
	if err := s.cms.CreateTaxonomy(ctx, &content.Taxonomy{Handle: "colors", Blueprint: "color"}); !errors.As(err, &cerr) || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a missing blueprint: %v", err)
	}
	if err := s.cms.CreateTaxonomy(ctx, &content.Taxonomy{Handle: "colors", Route: "/colors"}); !errors.As(err, &cerr) || !strings.Contains(err.Error(), "{slug}") {
		t.Errorf("a route without {slug}: %v", err)
	}
	if err := s.cms.CreateTaxonomy(ctx, &content.Taxonomy{Handle: "colors", Title: "Colors", Route: "/colors/{slug}"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(s.dir, "taxonomies", "colors.yaml")); string(got) != "title: Colors\nroute: /colors/{slug}\n" {
		t.Errorf("taxonomy file = %q", got)
	}
}

func TestTheDoctorReportsTaxonomyProblems(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)
	writeFile(t, s.dir, "blueprints/page.yaml", "fields:\n  - handle: title\n    type: text\n  - handle: colors\n    type: terms\n    config: {taxonomy: colors}\n")
	writeFile(t, s.dir, "taxonomies/sizes.yaml", "route: /sizes\nblueprint: size\n")
	writeFile(t, s.dir, "taxonomies/kinds.yaml", "blueprint: kind\n")
	writeFile(t, s.dir, "blueprints/kind.yaml", "fields:\n  - handle: title\n    type: text\n")
	writeFile(t, s.dir, "taxonomies/tags/Bad Name.md", "---\ntitle: Bad\n---\n")

	var all []string
	for _, p := range s.cms.Problems(s.ctx()) {
		all = append(all, p.Path+": "+p.Message)
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{
		`field "colors" of blueprint "page" holds terms of taxonomy "colors", which does not exist`,
		`taxonomy "sizes" has route "/sizes" without {slug}`,
		`taxonomy "sizes" uses blueprint "size", which does not exist`,
		`field "title", but that is a term attribute`,
		`"Bad Name" is not a valid term slug`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no problem saying %q in:\n%s", want, text)
		}
	}
	out := s.Command("skriveri:doctor").AssertFailed()
	out.AssertOutputContains("taxonomies/sizes.yaml")
}

// Renaming or deleting a term rewrites a scheduled working copy of an
// entry it rewrites too, and rebases it on the rewritten entry, so the
// copy still publishes on time and carries the renamed term.
func TestTermRewritesKeepWorkingCopiesPublishable(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
		s.TravelTo(now)
		c, ctx := s.cms, s.ctx()
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		e := s.tagged(t, "blog", "a", content.StatusPublished, day, "go", "cms")
		draft := e.Clone()
		draft.Data["title"] = "Scheduled"
		due := now.Add(time.Hour)
		if _, err := c.SaveWorkingCopy(ctx, draft, c.WorkingCopyBase(e), due); err != nil {
			t.Fatal(err)
		}
		if _, err := c.RenameTerm(ctx, "tags", "go", "golang", false); err != nil {
			t.Fatal(err)
		}
		if _, err := c.DeleteTerm(ctx, "tags", "cms", true); err != nil {
			t.Fatal(err)
		}
		w, err := c.WorkingCopy(ctx, e.ID)
		if err != nil || w == nil {
			t.Fatalf("working copy = %v, %v", w, err)
		}
		if !reflect.DeepEqual(w.Entry.Data["topics"], []string{"golang"}) && !reflect.DeepEqual(w.Entry.Data["topics"], []any{"golang"}) {
			t.Errorf("working copy topics = %#v, want [golang]", w.Entry.Data["topics"])
		}
		s.TravelTo(due)
		if n, err := c.PublishDue(ctx); n != 1 || err != nil {
			t.Fatalf("PublishDue = %d, %v", n, err)
		}
		live, err := c.Entry(ctx, e.ID)
		if err != nil || live.Data["title"] != "Scheduled" || !reflect.DeepEqual(live.Data["topics"], []string{"golang"}) {
			t.Fatalf("published = %v, %v", live, err)
		}
	})
}

// Renaming or deleting a used term changes the entries that use it, so it
// needs the right to save each of them, as editing them would; a refusal
// changes nothing.
func TestTermRewritesNeedTheRightToSaveTheEntries(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	s.tagged(t, "blog", "a", content.StatusPublished, day, "go")
	s.tagged(t, "pages", "b", content.StatusDraft, time.Time{}, "go")

	_, err := s.cms.RenameTerm(s.as("tagger"), "tags", "go", "golang", false)
	wantForbidden(t, "a tagger renames a term entries use", err, "edit blog entries")
	_, err = s.cms.DeleteTerm(s.as("pruner"), "tags", "go", true)
	wantForbidden(t, "a pruner removes a term from entries", err, "view blog entries")
	if n, _ := s.cms.TermUsage(s.ctx(), "tags", "go"); n != 2 {
		t.Errorf("a refused rewrite changed the entries: %d use go, want 2", n)
	}
	_, err = s.cms.DeleteTerm(s.as("pruner"), "tags", "go", false)
	wantAllowed(t, "a pruner deletes a term's data without touching entries", err)
}
