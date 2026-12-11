package skriveri_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// tagWithReferencesYAML is a tag blueprint whose terms hold terms, a form,
// and assets, at the top level and in a grid.
const tagWithReferencesYAML = `fields:
  - {handle: summary, type: textarea}
  - {handle: related, type: terms, config: {taxonomy: tags}}
  - {handle: form, type: form}
  - {handle: photo, type: assets}
  - handle: more
    type: grid
    fields:
      - {handle: label, type: text}
      - {handle: related, type: terms, config: {taxonomy: tags}}
      - {handle: photo, type: assets}
`

// termDataSite is a nested site whose tags hold references in their data.
func termDataSite(t *testing.T, driver ...laraveltest.Option) *site {
	t.Helper()
	s := nestedSite(t, driver...)
	writeFile(t, s.dir, "blueprints/tag.yaml", tagWithReferencesYAML)

	return s
}

func (s *site) saveTerm(t *testing.T, slug string, data obj) {
	t.Helper()
	if _, err := s.cms.SaveTerm(s.ctx(), &content.Term{Taxonomy: "tags", Slug: slug, Data: data}); err != nil {
		t.Fatalf("saving term %s: %v", slug, err)
	}
}

func (s *site) termData(t *testing.T, slug string) map[string]any {
	t.Helper()
	term, err := s.cms.Term(s.ctx(), "tags", slug)
	if err != nil {
		t.Fatal(err)
	}

	return term.Data
}

// Renaming or deleting a term reaches the terms held in other terms' data,
// at any depth.
func TestRenamingAndDeletingATermReachesTermData(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termDataSite(t, driver...)
		s.saveTerm(t, "go", obj{"summary": "Go"})
		s.saveTerm(t, "zig", obj{"summary": "Zig"})
		s.saveTerm(t, "cms", obj{"related": []any{"go"}, "more": []any{obj{"label": "x", "related": []any{"go", "zig"}}}})
		ctx := s.ctx()

		if _, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); err != nil {
			t.Fatal(err)
		}
		wantData(t, "cms after the rename", s.termData(t, "cms"), obj{"related": []any{"golang"}, "more": []any{obj{"label": "x", "related": []any{"golang", "zig"}}}})
		if _, err := s.cms.DeleteTerm(ctx, "tags", "zig", true); err != nil {
			t.Fatal(err)
		}
		wantData(t, "cms after deleting zig", s.termData(t, "cms"), obj{"related": []any{"golang"}, "more": []any{obj{"label": "x", "related": []any{"golang"}}}})
		if _, err := s.cms.DeleteTerm(ctx, "tags", "golang", true); err != nil {
			t.Fatal(err)
		}
		wantData(t, "cms after deleting golang", s.termData(t, "cms"), obj{"more": []any{obj{"label": "x"}}})
	})
}

// A form held in a term's data that does not exist is a problem, as in an
// entry's.
func TestProblemsReportMissingFormsInTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termDataSite(t, driver...)
		s.saveTerm(t, "cms", obj{"form": "gone"})
		s.saveTerm(t, "go", obj{"form": "survey"})

		var text []string
		for _, p := range s.cms.Problems(s.ctx()) {
			text = append(text, p.Message)
		}
		all := strings.Join(text, "\n")
		if want := `field "form" of term "cms" of taxonomy "tags" names the form "gone"`; !strings.Contains(all, want) {
			t.Errorf("no problem saying %q in:\n%s", want, all)
		}
		if strings.Contains(all, `term "go"`) {
			t.Errorf("a form that exists was reported:\n%s", all)
		}
	})
}

// A file used only by a global set or a term shows a reference.
func TestAssetReferencesReachGlobalSetsAndTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := termDataSite(t, driver...)
		writeFile(t, s.dir, "blueprints/banner.yaml", `fields:
  - handle: hero
    type: group
    fields:
      - {handle: image, type: assets}
`)
		writeFile(t, s.dir, "globals/banner.yaml", "title: Banner\n")
		if _, err := s.cms.SaveGlobal(s.ctx(), "banner", obj{"hero": obj{"image": []any{"x.png"}}}); err != nil {
			t.Fatal(err)
		}
		s.saveTerm(t, "cms", obj{"photo": []any{"x.png"}, "more": []any{obj{"photo": []any{"y.png", "x.png"}}}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "a", Data: obj{"title": "A", "images": []any{"x.png"}}})

		refs, err := s.cms.AssetReferences(s.ctx(), "x.png")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range refs {
			got = append(got, fmt.Sprintf("%s %s/%s %s", r.Kind, r.Collection, r.Slug, r.Field))
		}
		want := []string{"entry blog/a images", "global banner/banner hero.image", "term tags/cms photo", "term tags/cms more.photo"}
		if strings.Join(got, "; ") != strings.Join(want, "; ") {
			t.Errorf("references = %q, want %q", got, want)
		}
		asJSON(s.Client).Get("/cp/assets/references?path=x.png").AssertOK().
			AssertJSONPath("references.1.edit_url", "/cp/globals/banner").
			AssertJSONPath("references.2.edit_url", "/cp/taxonomies/tags/cms").
			AssertJSONPath("references.2.kind", "term")
	})
}

// A rename or delete changes the entry as it is when the rewrite reaches
// it, not as it was when the entries were found: an edit made between is
// kept.
func TestATermRewriteKeepsEditsMadeAfterTheEntriesWereFound(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		for _, remove := range []bool{false, true} {
			// Each in its own subtest, so each has its own database.
			t.Run(fmt.Sprintf("remove=%v", remove), func(t *testing.T) {
				s := nestedSite(t, driver...)
				a := s.save(t, &content.Entry{Collection: "blog", Slug: "a", Data: obj{"title": "A", "blocks": []any{obj{"type": "text", "topics": []any{"go"}}}}})
				b := s.save(t, &content.Entry{Collection: "blog", Slug: "b", Data: obj{"title": "B", "blocks": []any{obj{"type": "text", "topics": []any{"go"}}}}})
				spy := spied(t, s)
				// While the first entry is saved, someone edits the other.
				done := false
				spy.beforeSave = func(e *content.Entry) {
					if done {
						return
					}
					done = true
					other := a.ID
					if e.ID == a.ID {
						other = b.ID
					}
					cur, err := spy.Store.Entries().Find(s.ctx(), other)
					if err != nil {
						t.Error(err)
						return
					}
					cur.Data["title"] = "Edited"
					if err := spy.Store.Entries().Save(s.ctx(), cur); err != nil {
						t.Error(err)
					}
				}
				var err error
				if remove {
					_, err = s.cms.DeleteTerm(s.ctx(), "tags", "go", true)
				} else {
					_, err = s.cms.RenameTerm(s.ctx(), "tags", "go", "golang", false)
				}
				if err != nil {
					t.Fatal(err)
				}
				titles := []any{s.entryData(t, a.ID)["title"], s.entryData(t, b.ID)["title"]}
				if !(titles[0] == "Edited" && titles[1] == "B" || titles[0] == "A" && titles[1] == "Edited") {
					t.Errorf("remove=%v: titles = %v, want one entry to keep the edit made during the rewrite", remove, titles)
				}
				if n, _ := s.cms.TermUsage(s.ctx(), "tags", "go"); n != 0 {
					t.Errorf("remove=%v: %d entries still hold go", remove, n)
				}
			})
		}
	})
}

// A scan that reads a collection in pages does not skip an entry when one
// is deleted between the pages.
func TestAScanDoesNotSkipWhenAnEntryIsDeletedMidway(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		const n = 230 // more than one page of 200
		for i := range n {
			s.save(t, &content.Entry{Collection: "blog", Slug: fmt.Sprintf("e%03d", i), Data: obj{"title": "E", "blocks": []any{obj{"type": "text", "topics": []any{"go"}}}}})
		}
		spy := spied(t, s)
		deleted := false
		spy.afterQuery = func(q content.EntryQuery, page []*content.Entry) {
			if deleted || len(page) < 200 {
				return
			}
			deleted = true
			if err := spy.Store.Entries().Delete(s.ctx(), page[0].ID); err != nil {
				t.Error(err)
			}
		}
		if _, err := s.cms.RenameTerm(s.ctx(), "tags", "go", "golang", false); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.cms.TermUsage(s.ctx(), "tags", "go"); got != 0 {
			t.Errorf("%d entries still hold go after the rename: the scan skipped them", got)
		}
		if got, _ := s.cms.TermUsage(s.ctx(), "tags", "golang"); got != n-1 {
			t.Errorf("TermUsage(golang) = %d, want %d", got, n-1)
		}
	})
}
