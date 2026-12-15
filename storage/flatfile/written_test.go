package flatfile_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

func TestContentWritten(t *testing.T) {
	root, ctx := t.TempDir(), t.Context()
	var got [][]string
	s, err := flatfile.Open(root, flatfile.WithoutWatching(), flatfile.WithContentWritten(func(call context.Context, paths ...string) {
		if call != ctx {
			t.Error("lost caller context")
		}
		got = append(got, paths)
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check := func(err error, want ...string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range want {
			want[i] = filepath.Join(root, p)
		}
		if len(want) == 0 {
			if len(got) != 0 {
				t.Fatalf("unexpected writes %v", got)
			}
		} else if len(got) != 1 || !slices.Equal(got[0], want) {
			t.Fatalf("writes %v, want one call with %v", got, want)
		}
		got = nil
	}

	col := &content.Collection{Handle: "pages", Title: "Pages", Blueprint: "page"}
	check(s.Blueprints().Save(ctx, storagetest.PageBlueprint()), "blueprints/page.yaml")
	check(s.Collections().Save(ctx, col), "collections/pages.yaml")
	check(s.Collections().Save(ctx, col))
	e := &content.Entry{Collection: "pages", Slug: "about", Site: "fr", Data: map[string]any{"title": "About"}}
	check(s.Entries().Save(ctx, e), "collections/pages/fr/about.md")
	check(s.Entries().Save(ctx, e))
	e.Slug = "contact"
	check(s.Entries().Save(ctx, e), "collections/pages/fr/about.md", "collections/pages/fr/contact.md")
	if err := s.Collections().Delete(ctx, "pages"); err == nil {
		t.Fatal("deleted nonempty collection")
	}
	check(nil)
	check(s.Entries().Delete(ctx, e.ID), "collections/pages/fr/contact.md")
	check(s.Collections().Delete(ctx, "pages"), "collections/pages.yaml")
	check(s.Blueprints().Delete(ctx, "page"), "blueprints/page.yaml")

	check(s.Blueprints().(storage.BlueprintSources).SaveFieldset(ctx, &content.Blueprint{Handle: "seo", Fields: []content.Field{{Handle: "description", Type: "text"}}}), "fieldsets/seo.yaml")
	check(s.Taxonomies().Save(ctx, &content.Taxonomy{Handle: "tags", Title: "Tags"}), "taxonomies/tags.yaml")
	check(s.Terms().Save(ctx, &content.Term{Taxonomy: "tags", Slug: "red", Title: "Red"}), "taxonomies/tags/red.md")
	check(s.Terms().Delete(ctx, "tags", "red"), "taxonomies/tags/red.md")
	check(s.Taxonomies().Delete(ctx, "tags"), "taxonomies/tags.yaml")
	check(s.Blueprints().Save(ctx, storagetest.SiteBlueprint()), "blueprints/site.yaml")
	check(s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site"}), "globals/site.yaml")
	check(s.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Site: "fr", Data: map[string]any{"site_name": "Paris"}}), "globals/site/fr.yaml")
	check(s.Navigations().Save(ctx, &content.Navigation{Handle: "main", Title: "Menu", Site: "fr"}), "navigation/fr/main.yaml")
	check(s.Navigations().Delete(ctx, "main", "fr"), "navigation/fr/main.yaml")
	check(s.PageTrees().Save(ctx, &content.PageTree{Collection: "pages", Site: "fr"}), "trees/fr/pages.yaml")
	check(s.PageTrees().Delete(ctx, "pages", "fr"), "trees/fr/pages.yaml")
	f, err := content.ParseForm("contact", []byte("title: Contact\nfields: [{handle: name, type: text}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	check(s.Forms().Save(ctx, f), "forms/contact.yaml")
	check(s.Forms().Delete(ctx, "contact"), "forms/contact.yaml")

	write(t, filepath.Join(root, "collections", "notes.yaml"), "title: Notes\n")
	write(t, filepath.Join(root, "collections", "notes", "manual.md"), "---\ntitle: Manual\n---\n")
	check(s.Reload())
}
