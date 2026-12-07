package flatfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// TestSiteLayout checks where sites put files: the default site's entries
// stay directly in the collection's directory, another site's are in a
// directory named after it, the origin is written after the id (and only
// when set), the site never is, and a global set's values in another
// site are <site>.yaml beside values.yaml. A new store reads them back.
func TestSiteLayout(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := t.Context()
	orig := &content.Entry{ID: idA, Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}}
	if err := s.Entries().Save(ctx, orig); err != nil {
		t.Fatal(err)
	}
	loc := &content.Entry{ID: idB, Collection: "pages", Site: "no", Origin: idA, Slug: "om", Status: content.StatusDraft, Data: map[string]any{"title": "Om oss"}}
	if err := s.Entries().Save(ctx, loc); err != nil {
		t.Fatal(err)
	}
	want := "---\nid: " + idA + "\nstatus: published\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\ntitle: About\n---\n"
	if got := read(t, filepath.Join(dir, "collections", "pages", "about.md")); got != want {
		t.Errorf("default site's file:\n%s\nwant:\n%s", got, want)
	}
	want = "---\nid: " + idB + "\norigin: " + idA + "\nstatus: draft\ncreated_at: 2024-06-01T12:00:00Z\nupdated_at: 2024-06-01T12:00:00Z\ntitle: Om oss\n---\n"
	if got := read(t, filepath.Join(dir, "collections", "pages", "no", "om.md")); got != want {
		t.Errorf("site no's file:\n%s\nwant:\n%s", got, want)
	}

	if err := s.Blueprints().Save(ctx, &content.Blueprint{Handle: "site", Fields: []content.Field{{Handle: "tagline", Type: "text"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site", Sites: []string{"en", "no"}}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "globals", "site.yaml")); got != "sites:\n  - en\n  - \"no\"\n" {
		t.Errorf("global set definition with sites:\n%s", got)
	}
	for _, v := range []*content.GlobalValues{{Handle: "site", Data: map[string]any{"tagline": "Hello"}}, {Handle: "site", Site: "no", Data: map[string]any{"tagline": "Hei"}}} {
		if err := s.Globals().Save(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	if got := read(t, filepath.Join(dir, "globals", "site", "values.yaml")); got != "tagline: Hello\n" {
		t.Errorf("values.yaml: %q", got)
	}
	if got := read(t, filepath.Join(dir, "globals", "site", "no.yaml")); got != "tagline: Hei\n" {
		t.Errorf("no.yaml: %q", got)
	}
	if got, want := s.GlobalSiteValuesPath("site", "no"), filepath.Join(dir, "globals", "site", "no.yaml"); got != want {
		t.Errorf("GlobalSiteValuesPath = %s, want %s", got, want)
	}

	// A new store reads every site back, and reports no problems.
	again, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got, err := again.Entries().FindBySlugInSite(ctx, "pages", "no", "om")
	if err != nil || got.ID != idB || got.Origin != idA || got.Site != "no" {
		t.Errorf("reopened: %+v, %v", got, err)
	}
	if v, err := again.Globals().FindInSite(ctx, "site", "no"); err != nil || v.Data["tagline"] != "Hei" || v.Site != "no" {
		t.Errorf("reopened values in site no: %+v, %v", v, err)
	}
	if p := again.Problems(); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}

	// A hand-written file in a site directory is read into that site, and
	// a file whose origin is not an ID is unreadable.
	write(t, filepath.Join(dir, "collections", "pages", "sv", "om-oss.md"), "---\ntitle: Om oss\norigin: "+idA+"\n---\n")
	write(t, filepath.Join(dir, "collections", "pages", "sv", "bad.md"), "---\ntitle: Bad\norigin: nope\n---\n")
	write(t, filepath.Join(dir, "globals", "site", "Bad Site.yaml"), "tagline: x\n")
	if err := again.Reload(); err != nil {
		t.Fatal(err)
	}
	got, err = again.Entries().FindBySlugInSite(ctx, "pages", "sv", "om-oss")
	if err != nil || got.Origin != idA || got.Site != "sv" {
		t.Errorf("hand-written localisation: %+v, %v", got, err)
	}
	problems := map[string]bool{}
	for _, p := range again.Problems() {
		problems[filepath.Base(p.Path)] = true
	}
	if !problems["bad.md"] || !problems["Bad Site.yaml"] || len(problems) != 2 {
		t.Errorf("problems = %v, want bad.md and Bad Site.yaml", problems)
	}

	// Moving an entry between sites moves its file.
	got.Site = "no"
	if err := again.Entries().Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "no", "om-oss.md")); err != nil {
		t.Errorf("moved file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "collections", "pages", "sv", "om-oss.md")); !os.IsNotExist(err) {
		t.Errorf("old file still there: %v", err)
	}
	if _, err := again.Entries().FindBySlugInSite(ctx, "pages", "sv", "om-oss"); err == nil || !isNotFound(err) {
		t.Errorf("found in the old site: %v", err)
	}
}

func isNotFound(err error) bool {
	_, ok := err.(*storage.NotFoundError)
	return ok
}
