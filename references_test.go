package skriveri_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// nestedBlogYAML is a blog blueprint with every reference type at the top
// level, inside a group, a grid, and the sets of a replicator, and one two
// groups deep ("meta.deep.topics").
const nestedBlogYAML = `title: Blog
fields:
  - {handle: title, type: text}
  - {handle: topics, type: terms, config: {taxonomy: tags}}
  - {handle: images, type: assets}
  - {handle: related, type: entries}
  - {handle: form, type: form}
  - handle: meta
    type: group
    display: Meta
    fields:
      - {handle: topics, type: terms, config: {taxonomy: tags}}
      - {handle: images, type: assets}
      - {handle: related, type: entries}
      - {handle: form, type: form}
      - handle: deep
        type: group
        fields:
          - {handle: topics, type: terms, config: {taxonomy: tags}}
  - handle: rows
    type: grid
    fields:
      - {handle: label, type: text}
      - {handle: topics, type: terms, config: {taxonomy: tags}}
      - {handle: when, type: date}
  - handle: blocks
    type: replicator
    display: Blocks
    sets:
      - handle: text
        fields:
          - {handle: body, type: markdown}
          - {handle: topics, type: terms, config: {taxonomy: tags}}
      - handle: gallery
        fields:
          - {handle: photos, type: assets, display: Photos}
          - {handle: related, type: entries}
      - handle: signup
        fields:
          - {handle: form, type: form}
`

// nestedSite is taxonomySite whose blog blueprint is nestedBlogYAML (its
// pages collection keeps its top-level topics field), with a survey form.
func nestedSite(t *testing.T, driver ...laraveltest.Option) *site {
	t.Helper()
	s := taxonomySite(t, append([]laraveltest.Option{laraveltest.FakeDisk("public")}, driver...)...)
	writeFile(t, s.dir, "blueprints/blog.yaml", nestedBlogYAML)
	writeFile(t, s.dir, "forms/survey.yaml", surveyYAML)

	return s
}

// entryData returns an entry's stored data in plain form.
func (s *site) entryData(t *testing.T, id string) map[string]any {
	t.Helper()
	e, err := s.cms.Entry(s.ctx(), id)
	if err != nil {
		t.Fatal(err)
	}

	return e.Data
}

// wantData fails the test unless got and want hold the same values.
func wantData(t *testing.T, what string, got, want map[string]any) {
	t.Helper()
	if !content.SameData(got, want) {
		t.Errorf("%s = %#v\nwant %#v", what, content.PlainData(got), content.PlainData(want))
	}
}

type obj = map[string]any

// termsSite saves the entries the term tests share and returns them:
// a holds "go" at every depth, b only in a text block, c is a draft with
// top-level topics, d is a page.
func termsSite(t *testing.T, s *site) (a, b, c, d *content.Entry) {
	t.Helper()
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	a = s.save(t, &content.Entry{Collection: "blog", Slug: "a", Date: day, Data: obj{
		"title":  "A",
		"topics": []any{"go"},
		"meta": obj{
			"topics": []any{"go", "cms"},
			"deep":   obj{"topics": []any{"go"}},
		},
		"rows": []any{
			obj{"topics": []any{"go"}},
			obj{"label": "Second", "topics": []any{"cms"}},
		},
		"blocks": []any{
			obj{"type": "text", "topics": []any{"go"}},
			obj{"type": "text", "enabled": false, "topics": []any{"go", "zig"}},
			obj{"type": "signup", "form": "survey"},
		},
	}})
	b = s.save(t, &content.Entry{Collection: "blog", Slug: "b", Date: day, Data: obj{
		"title":  "B",
		"blocks": []any{obj{"type": "text", "topics": []any{"cms"}}},
	}})
	c = s.save(t, &content.Entry{Collection: "blog", Slug: "c", Status: content.StatusDraft, Date: day, Data: obj{
		"title": "C", "topics": []any{"go"},
	}})
	d = s.save(t, &content.Entry{Collection: "pages", Slug: "d", Data: obj{"title": "D", "topics": []any{"go"}}})

	return a, b, c, d
}

// Counts and usage see terms at every depth: an entry counts once,
// however many terms fields hold the slug, a disabled set still holds its
// terms, and Terms and TermUsage agree.
func TestTermCountsAndUsageSeeNestedTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		termsSite(t, s)
		ctx := s.ctx()

		list, total, err := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{})
		if err != nil {
			t.Fatal(err)
		}
		// go: a, c, and d. cms: a and b. zig: a's disabled set.
		if got := summaries(list); total != 3 || got != "cms=2 go=3 zig=1" {
			t.Errorf("Terms = %s (%d), want cms=2 go=3 zig=1", got, total)
		}
		for slug, want := range map[string]int{"go": 3, "cms": 2, "zig": 1, "rust": 0} {
			for _, sum := range list {
				if sum.Slug == slug && sum.Count != want {
					t.Errorf("Terms count of %s = %d, want %d", slug, sum.Count, want)
				}
			}
			if n, err := s.cms.TermUsage(ctx, "tags", slug); err != nil || n != want {
				t.Errorf("TermUsage(%s) = %d, %v; want %d", slug, n, err, want)
			}
		}
		if _, err := s.cms.Term(ctx, "tags", "zig"); err != nil {
			t.Errorf("Term(zig), held only by a disabled set: %v", err)
		}
		// TermEntries lists the entries once each, wherever the term is.
		entries, n, err := s.cms.TermEntries(ctx, "tags", "cms", content.EntryQuery{})
		if err != nil || n != 2 || len(entries) != 2 {
			t.Fatalf("TermEntries(cms) = %d entries (%d), %v; want 2", len(entries), n, err)
		}
		entries, n, err = s.cms.TermEntries(ctx, "tags", "go", content.NewQuery("blog").WithLimit(1))
		if err != nil || n != 2 || len(entries) != 1 {
			t.Errorf("TermEntries(go, blog, limit 1) = %d entries (%d), %v; want 1 of 2", len(entries), n, err)
		}
	})
}

// Renaming a term changes every occurrence, in the one entry that holds it
// at the top level and nested, and nothing else.
func TestRenamingATermRewritesNestedTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		a, b, c, d := termsSite(t, s)
		ctx := s.ctx()
		before := s.entryData(t, b.ID)

		n, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false)
		if err != nil || n != 3 {
			t.Fatalf("RenameTerm = %d, %v; want 3 entries (a, c, d)", n, err)
		}
		wantData(t, "a", s.entryData(t, a.ID), obj{
			"title":  "A",
			"topics": []any{"golang"},
			"meta": obj{
				"topics": []any{"golang", "cms"},
				"deep":   obj{"topics": []any{"golang"}},
			},
			"rows": []any{
				obj{"topics": []any{"golang"}},
				obj{"label": "Second", "topics": []any{"cms"}},
			},
			"blocks": []any{
				obj{"type": "text", "topics": []any{"golang"}},
				obj{"type": "text", "enabled": false, "topics": []any{"golang", "zig"}},
				obj{"type": "signup", "form": "survey"},
			},
		})
		wantData(t, "b, untouched", s.entryData(t, b.ID), before)
		wantData(t, "c", s.entryData(t, c.ID), obj{"title": "C", "topics": []any{"golang"}})
		wantData(t, "d", s.entryData(t, d.ID), obj{"title": "D", "topics": []any{"golang"}})
		if n, _ := s.cms.TermUsage(ctx, "tags", "go"); n != 0 {
			t.Errorf("TermUsage(go) after the rename = %d", n)
		}

		// A second rename onto a slug that exists needs merge, and then an
		// entry holding both keeps the new slug once, at every depth.
		if _, err := s.cms.RenameTerm(ctx, "tags", "cms", "golang", false); err == nil {
			t.Error("renaming onto a term nested entries use did not fail")
		}
		if n, err := s.cms.RenameTerm(ctx, "tags", "cms", "golang", true); err != nil || n != 2 {
			t.Fatalf("merging = %d, %v; want a and b", n, err)
		}
		got := s.entryData(t, a.ID)
		wantData(t, "a merged", got, obj{
			"title":  "A",
			"topics": []any{"golang"},
			"meta": obj{
				"topics": []any{"golang"},
				"deep":   obj{"topics": []any{"golang"}},
			},
			"rows": []any{
				obj{"topics": []any{"golang"}},
				obj{"label": "Second", "topics": []any{"golang"}},
			},
			"blocks": []any{
				obj{"type": "text", "topics": []any{"golang"}},
				obj{"type": "text", "enabled": false, "topics": []any{"golang", "zig"}},
				obj{"type": "signup", "form": "survey"},
			},
		})
	})
}

// Deleting a term removes it everywhere it is held; what that empties
// leaves no empty group or row behind, and a disabled set stays disabled.
func TestDeletingATermRemovesNestedTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		a, b, _, _ := termsSite(t, s)
		ctx := s.ctx()

		if n, err := s.cms.DeleteTerm(ctx, "tags", "go", true); err != nil || n != 3 {
			t.Fatalf("DeleteTerm(go) = %d, %v; want 3", n, err)
		}
		wantData(t, "a", s.entryData(t, a.ID), obj{
			"title": "A",
			"meta":  obj{"topics": []any{"cms"}},
			"rows":  []any{obj{"label": "Second", "topics": []any{"cms"}}},
			"blocks": []any{
				obj{"type": "text"},
				obj{"type": "text", "enabled": false, "topics": []any{"zig"}},
				obj{"type": "signup", "form": "survey"},
			},
		})
		if n, err := s.cms.DeleteTerm(ctx, "tags", "zig", true); err != nil || n != 1 {
			t.Fatalf("DeleteTerm(zig), held by a disabled set = %d, %v; want 1", n, err)
		}
		got := s.entryData(t, a.ID)
		blocks, _ := got["blocks"].([]any)
		if len(blocks) != 3 || blocks[1].(obj)["enabled"] != false {
			t.Errorf("blocks after deleting zig = %#v, want the set kept and still disabled", got["blocks"])
		}
		if n, _ := s.cms.TermUsage(ctx, "tags", "zig"); n != 0 {
			t.Errorf("TermUsage(zig) = %d", n)
		}
		wantData(t, "b", s.entryData(t, b.ID), obj{"title": "B", "blocks": []any{obj{"type": "text", "topics": []any{"cms"}}}})
	})
}

// A scan reads a collection a page at a time and finds entries on every
// page, once each.
func TestScansReadEveryPageOfACollection(t *testing.T) {
	t.Parallel()
	s := nestedSite(t)
	const n = 230 // more than one page of 200
	for i := range n {
		tag := "go"
		if i%2 == 1 {
			tag = "cms"
		}
		s.save(t, &content.Entry{Collection: "blog", Slug: fmt.Sprintf("e%03d", i), Data: obj{
			"title":  "E",
			"blocks": []any{obj{"type": "text", "topics": []any{tag}}},
		}})
	}
	ctx := s.ctx()
	if got, err := s.cms.TermUsage(ctx, "tags", "go"); err != nil || got != n/2 {
		t.Errorf("TermUsage(go) = %d, %v; want %d", got, err, n/2)
	}
	if got, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); err != nil || got != n/2 {
		t.Errorf("RenameTerm = %d, %v; want %d", got, err, n/2)
	}
	if got, _ := s.cms.TermUsage(ctx, "tags", "golang"); got != n/2 {
		t.Errorf("TermUsage(golang) = %d", got)
	}
}

// An entry with 500 sets, the most a list holds, is scanned, rewritten, and
// saved in a time a person would not notice.
func TestAnEntryWith500SetsIsRewrittenQuickly(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		sets := make([]any, 500)
		for i := range sets {
			sets[i] = obj{"type": "text", "body": fmt.Sprintf("Set %d", i), "topics": []any{"go", "cms"}}
		}
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "big", Data: obj{"title": "Big", "blocks": sets}})
		ctx := s.ctx()

		start := time.Now()
		list, _, err := s.cms.Terms(ctx, "tags", skriveri.TermsOptions{})
		if err != nil || summaries(list) != "cms=1 go=1" {
			t.Fatalf("Terms = %s, %v", summaries(list), err)
		}
		if n, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); err != nil || n != 1 {
			t.Fatalf("RenameTerm = %d, %v", n, err)
		}
		if n, err := s.cms.DeleteTerm(ctx, "tags", "cms", true); err != nil || n != 1 {
			t.Fatalf("DeleteTerm = %d, %v", n, err)
		}
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("counting, renaming, and deleting a term of a 500-set entry took %v", took)
		} else {
			t.Logf("counting, renaming, and deleting a term of a 500-set entry took %v", took)
		}
		blocks, _ := s.entryData(t, e.ID)["blocks"].([]any)
		if len(blocks) != 500 || !slices.Equal(content.PlainValue(blocks[499].(obj)["topics"]).([]string), []string{"golang"}) {
			t.Errorf("the entry kept %d sets, the last with topics %#v", len(blocks), blocks[len(blocks)-1])
		}
	})
}

// A global set's values are rewritten at every depth too, and a term
// blueprint with a group takes its values and reports a nested error with
// its path.
func TestGlobalSetsAndTermsHoldNestedFields(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		writeFile(t, s.dir, "blueprints/home.yaml", `fields:
  - handle: hero
    type: group
    fields:
      - {handle: headline, type: text, required: true}
      - {handle: tags, type: terms, config: {taxonomy: tags}}
      - {handle: image, type: assets}
  - {handle: tags, type: terms, config: {taxonomy: tags}}
`)
		writeFile(t, s.dir, "globals/home.yaml", "title: Home\n")
		writeFile(t, s.dir, "blueprints/tag.yaml", `fields:
  - handle: seo
    type: group
    fields:
      - {handle: title, type: text, required: true}
      - {handle: image, type: assets}
`)
		ctx := s.ctx()

		_, err := s.cms.SaveGlobal(ctx, "home", obj{"hero": obj{"tags": []any{"go"}}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "hero.headline" {
			t.Fatalf("SaveGlobal without the required nested field = %v, want an error for hero.headline", err)
		}
		if _, err := s.cms.SaveGlobal(ctx, "home", obj{"hero": obj{"headline": "Hi", "tags": []any{"go", "cms"}}, "tags": []any{"go"}}); err != nil {
			t.Fatal(err)
		}
		s.save(t, &content.Entry{Collection: "pages", Slug: "p", Data: obj{"title": "P", "topics": []any{"go"}}})

		if n, err := s.cms.RenameTerm(ctx, "tags", "go", "golang", false); err != nil || n != 1 {
			t.Fatalf("RenameTerm = %d, %v", n, err)
		}
		g, err := s.cms.Global(ctx, "home")
		if err != nil {
			t.Fatal(err)
		}
		wantData(t, "the global set after the rename", g.Data, obj{"hero": obj{"headline": "Hi", "tags": []any{"golang", "cms"}}, "tags": []any{"golang"}})
		if _, err := s.cms.DeleteTerm(ctx, "tags", "golang", true); err != nil {
			t.Fatal(err)
		}
		g, _ = s.cms.Global(ctx, "home")
		wantData(t, "the global set after the delete", g.Data, obj{"hero": obj{"headline": "Hi", "tags": []any{"cms"}}})

		term, err := s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "cms", Title: "CMS", Data: obj{"seo": obj{"title": "About the CMS"}}})
		if err != nil {
			t.Fatal(err)
		}
		wantData(t, "the term", term.Data, obj{"seo": obj{"title": "About the CMS"}})
		_, err = s.cms.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "cms", Title: "CMS", Data: obj{"seo": obj{"image": []any{"a.png"}}}})
		if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "seo.title" {
			t.Errorf("SaveTerm without seo.title = %v, want an error for seo.title", err)
		}
	})
}

// Asset references are found in an entry at every depth, one for each
// assets field, with the field's definition path.
func TestAssetReferencesAreFoundAtEveryDepth(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		a := s.save(t, &content.Entry{Collection: "blog", Slug: "a", Data: obj{
			"title":  "A",
			"images": []any{"x.png"},
			"meta":   obj{"images": []any{"y.png", "x.png"}},
			"blocks": []any{
				obj{"type": "gallery", "photos": []any{"x.png"}},
				obj{"type": "text", "body": "x.png"},
				obj{"type": "gallery", "enabled": false, "photos": []any{"z.png", "x.png"}},
			},
		}})
		b := s.save(t, &content.Entry{Collection: "blog", Slug: "b", Data: obj{"title": "B", "blocks": []any{obj{"type": "gallery", "photos": []any{"x.png.bak"}}}}})
		s.save(t, &content.Entry{Collection: "pages", Slug: "p", Data: obj{"title": "P"}})

		refs, err := s.cms.AssetReferences(s.ctx(), "x.png")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range refs {
			if r.ID != a.ID || r.Collection != "blog" {
				t.Errorf("reference %+v is not to blog entry a", r)
			}
			got = append(got, r.Field+" ("+r.FieldDisplay+")")
		}
		want := []string{"images (images)", "meta.images (Meta / images)", "blocks.gallery.photos (Blocks / Photos)"}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("references = %v, want %v", got, want)
		}
		if refs, _ := s.cms.AssetReferences(s.ctx(), "z.png"); len(refs) != 1 || refs[0].Field != "blocks.gallery.photos" {
			t.Errorf("references to z.png, held by a disabled set = %+v", refs)
		}
		if refs, _ := s.cms.AssetReferences(s.ctx(), "x.png.bak"); len(refs) != 1 || refs[0].ID != b.ID {
			t.Errorf("references to x.png.bak = %+v", refs)
		}
	})
}

// Problems name the entry and the field's path for a missing form, and the
// blueprint and path for a missing taxonomy, wherever the field sits.
func TestProblemsNameNestedFieldPaths(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := nestedSite(t, driver...)
		writeFile(t, s.dir, "blueprints/banner.yaml", `fields:
  - handle: hero
    type: group
    fields:
      - {handle: form, type: form}
      - {handle: colors, type: terms, config: {taxonomy: colors}}
`)
		writeFile(t, s.dir, "globals/banner.yaml", "title: Banner\n")
		writeFile(t, s.dir, "blueprints/tag.yaml", `fields:
  - handle: look
    type: grid
    fields:
      - {handle: sizes, type: terms, config: {taxonomy: sizes}}
`)
		ctx := s.ctx()
		s.save(t, &content.Entry{Collection: "blog", Slug: "x", Data: obj{
			"title": "X", "form": "gone",
			"meta":   obj{"form": "survey"},
			"blocks": []any{obj{"type": "text"}, obj{"type": "signup", "form": "nope"}},
		}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "y", Data: obj{"title": "Y", "meta": obj{"form": "missing"}}})
		if _, err := s.cms.SaveGlobal(ctx, "banner", obj{"hero": obj{"form": "lost"}}); err != nil {
			t.Fatal(err)
		}

		var text []string
		for _, p := range s.cms.Problems(ctx) {
			text = append(text, p.Message)
		}
		all := strings.Join(text, "\n")
		for _, want := range []string{
			`field "form" of entry "x" of collection "blog" names the form "gone"`,
			`field "blocks.1.form" of entry "x" of collection "blog" names the form "nope"`,
			`field "meta.form" of entry "y" of collection "blog" names the form "missing"`,
			`field "hero.form" of global set "banner" names the form "lost"`,
			`field "hero.colors" of blueprint "banner" holds terms of taxonomy "colors"`,
			`field "look.sizes" of blueprint "tag" holds terms of taxonomy "sizes"`,
		} {
			if !strings.Contains(all, want) {
				t.Errorf("no problem saying %q in:\n%s", want, all)
			}
		}
		if strings.Contains(all, `"meta.form" of entry "x"`) {
			t.Errorf("a form that exists was reported:\n%s", all)
		}
	})
}

// An import over unchanged entries reports them unchanged, nested dates
// and all, and a change in a nested date is an update.
func TestImportDetectsUnchangedNestedValues(t *testing.T) {
	t.Parallel()
	files := nestedSite(t)
	when := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	files.save(t, &content.Entry{Collection: "blog", Slug: "n", Data: obj{
		"title": "N",
		"rows":  []any{obj{"label": "one", "when": when}, obj{"label": "two", "when": when.AddDate(0, 0, 1)}},
	}})
	files.save(t, &content.Entry{Collection: "blog", Slug: "m", Data: obj{"title": "M", "meta": obj{"topics": []any{"go"}}}})

	client, cms := newCMS(t, files.dir, nil, onDatabase()...)
	dbSite := &site{Client: client, cms: cms, dir: files.dir}
	dbSite.Command("skriveri:import " + files.dir).AssertSuccessful()
	again := decode[importReport](t, dbSite.Command("skriveri:import "+files.dir+" --json").AssertSuccessful())
	if again.Entries.Unchanged != 2 || again.Entries.Updated != 0 || again.Entries.Created != 0 {
		t.Fatalf("a second import = %+v, want both entries unchanged", again.Entries)
	}

	// A nested date changed in the database is an update from the files.
	e, err := cms.EntryBySlug(dbSite.ctx(), "blog", "n")
	if err != nil {
		t.Fatal(err)
	}
	rows := e.Data["rows"].([]any)
	rows[1].(obj)["when"] = when.AddDate(0, 0, 2)
	dbSite.save(t, e)
	again = decode[importReport](t, dbSite.Command("skriveri:import "+files.dir+" --json").AssertSuccessful())
	if again.Entries.Unchanged != 1 || again.Entries.Updated != 1 {
		t.Errorf("an import after a nested date changed = %+v, want one unchanged and one updated", again.Entries)
	}
}

// A revision read back and restored holds compound values in canonical
// form: a nested date is a time again, whatever the revision store keeps.
func TestRestoredRevisionsHoldCanonicalCompoundValues(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionSite(t, nil, driver...)
		writeFile(t, s.dir, "blueprints/blog.yaml", nestedBlogYAML)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		e := s.save(t, &content.Entry{Collection: "blog", Slug: "r", Data: obj{"title": "R", "rows": []any{obj{"label": "one", "when": day}}}})
		e.Data["rows"] = []any{obj{"label": "one", "when": day.AddDate(0, 0, 3)}}
		e = s.save(t, e)
		first := s.revisions(t, content.EntrySubject("blog", e.ID))[1]

		rev, err := s.cms.Revision(s.ctx(), first.ID)
		if err != nil {
			t.Fatal(err)
		}
		rows, _ := rev.Data["rows"].([]any)
		if len(rows) != 1 || rows[0].(obj)["when"] != day {
			t.Errorf("the revision's rows = %#v, want a time.Time of %v", rev.Data["rows"], day)
		}
		res, err := s.cms.RestoreRevision(s.ctx(), first.ID)
		if err != nil {
			t.Fatal(err)
		}
		rows, _ = res.Entry.Data["rows"].([]any)
		if len(rows) != 1 || rows[0].(obj)["when"] != day {
			t.Errorf("the restored entry's rows = %#v", res.Entry.Data["rows"])
		}
	})
}
