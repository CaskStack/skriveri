package skriveri_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// site is a test application with content: the blog collection (dated,
// with every built-in field type) and the pages collection.
type site struct {
	*laraveltest.Client
	cms *skriveri.CMS
	dir string
}

// newSite builds an application, in the local environment, whose content
// directory holds the blog and pages collections and their blueprints.
func newSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()

	return newSiteWith(t, nil, with...)
}

// newSiteWith is newSite with extensions installed.
func newSiteWith(t *testing.T, exts []skriveri.Extension, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	client, cms := newExtendedCMS(t, dir, exts, nil, append([]laraveltest.Option{local}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// writeConfig writes the blog and page blueprints and the blog and pages
// collections to a content directory.
func writeConfig(t *testing.T, dir string) {
	t.Helper()
	for _, bp := range []*content.Blueprint{storagetest.BlogBlueprint(), storagetest.PageBlueprint()} {
		if err := content.SaveBlueprint(filepath.Join(dir, "blueprints", bp.Handle+".yaml"), bp); err != nil {
			t.Fatal(err)
		}
	}
	for _, col := range []*content.Collection{
		{Handle: "blog", Title: "Blog", Dated: true, Route: "/blog/{slug}"},
		{Handle: "pages", Title: "Pages", Blueprint: "page"},
	} {
		if err := content.SaveCollection(filepath.Join(dir, "collections", col.Handle+".yaml"), col); err != nil {
			t.Fatal(err)
		}
	}
}

// writeFile writes a file below dir.
func writeFile(t *testing.T, dir, path, data string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ctx returns a context carrying the site's application.
func (s *site) ctx() context.Context { return s.Context() }

// save saves an entry through the service and fails the test on error.
func (s *site) save(t *testing.T, e *content.Entry) *content.Entry {
	t.Helper()
	saved, err := s.cms.SaveEntry(s.ctx(), e)
	if err != nil {
		t.Fatalf("saving %s/%s: %v", e.Collection, e.Slug, err)
	}

	return saved
}

// post saves a blog post with a title and returns it.
func (s *site) post(t *testing.T, slug, title string, st content.Status) *content.Entry {
	t.Helper()

	return s.save(t, &content.Entry{Collection: "blog", Slug: slug, Status: st, Data: map[string]any{"title": title}})
}

// undated saves an entry through the store itself, so an entry of the
// dated blog collection can have no date, as a hand-written file may.
// SaveEntry would date it now.
func (s *site) undated(t *testing.T, e *content.Entry) *content.Entry {
	t.Helper()
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Entries().Save(s.ctx(), e); err != nil {
		t.Fatalf("saving %s/%s: %v", e.Collection, e.Slug, err)
	}
	saved, err := st.Entries().Find(s.ctx(), e.ID)
	if err != nil {
		t.Fatal(err)
	}

	return saved
}

// reloadStore rereads the site's content directory.
func reloadStore(t *testing.T, s *site) {
	t.Helper()
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	type reloader interface{ Reload() error }
	if err := st.(reloader).Reload(); err != nil {
		t.Fatal(err)
	}
}
