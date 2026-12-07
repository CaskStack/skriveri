package skriveri_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// A global set whose blueprint has a terms field: its values are slugified
// as an entry's are, the panel's global page gets the field's term
// options, and renaming or deleting a term reaches the set's values.
func TestAGlobalSetHoldsTerms(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		bp := &content.Blueprint{Handle: "home", Fields: []content.Field{
			{Handle: "headline", Type: "text"},
			{Handle: "featured_tags", Type: content.TermsFieldType, Display: "Featured tags", Config: map[string]any{"taxonomy": "tags"}},
		}}
		if err := content.SaveBlueprint(filepath.Join(s.dir, "blueprints", "home.yaml"), bp); err != nil {
			t.Fatal(err)
		}
		writeFile(t, s.dir, "globals/home.yaml", "title: Home page\n")
		ctx := s.ctx()
		first := s.tagged(t, "blog", "first", "", time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "cms")

		g, err := s.cms.SaveGlobal(ctx, "home", map[string]any{"headline": "Hi", "featured_tags": []any{"Laravel Go", "cms", "CMS"}})
		if err != nil {
			t.Fatal(err)
		}
		if got := g.Data["featured_tags"]; !reflect.DeepEqual(got, []string{"laravel-go", "cms"}) {
			t.Fatalf("saved featured_tags = %#v, want slugified and de-duplicated", got)
		}

		asInertia(s.Client).Get("/cp/globals/home").
			AssertOK().
			AssertInertia("Globals/Edit").
			AssertProp("blueprint.fields.1.type", "terms").
			AssertProp("values.featured_tags", []string{"laravel-go", "cms"}).
			AssertProp("options.terms.featured_tags.taxonomy.handle", "tags").
			AssertProp("options.terms.featured_tags.taxonomy.access", "ok").
			AssertProp("options.terms.featured_tags.selected.laravel-go.title", "Laravel Go")

		// A rename changes the entry and the global set.
		if n, err := s.cms.RenameTerm(ctx, "tags", "cms", "content", false); err != nil || n != 1 {
			t.Fatalf("RenameTerm = %d, %v", n, err)
		}
		g, _ = s.cms.Global(ctx, "home")
		if got := g.Data["featured_tags"]; !reflect.DeepEqual(got, []string{"laravel-go", "content"}) {
			t.Errorf("featured_tags after the rename = %#v", got)
		}

		// A delete removes it from both; the other values stay.
		if n, err := s.cms.DeleteTerm(ctx, "tags", "content", true); err != nil || n != 1 {
			t.Fatalf("DeleteTerm = %d, %v", n, err)
		}
		g, _ = s.cms.Global(ctx, "home")
		if got := g.Data["featured_tags"]; !reflect.DeepEqual(got, []string{"laravel-go"}) || g.Data["headline"] != "Hi" {
			t.Errorf("values after the delete = %#v", g.Data)
		}
		if e, _ := s.cms.Entry(ctx, first.ID); e.Data["topics"] != nil {
			t.Errorf("first's topics after the delete = %#v", e.Data["topics"])
		}
	})
}
