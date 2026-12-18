package skriveri_test

import (
	"context"
	"errors"
	"github.com/caskstack/skriveri/storage/flatfile"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func treeSite(t *testing.T, pattern string, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	col := &content.Collection{Handle: "blog", Title: "Blog", Tree: true, Dated: true, Route: pattern}
	if err := content.SaveCollection(filepath.Join(dir, "collections", "blog.yaml"), col); err != nil {
		t.Fatal(err)
	}
	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.Authorize = func(r *web.Request) (bool, error) { return r.User[user]().IsAdmin, nil }
		cfg.User = func(r *web.Request) (skriveri.User, error) { return skriveri.User{ID: "7"}, nil }
	})
	t.Cleanup(func() { _ = cms.Close() })
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false", "CACHE_STORE": "memory"})}, with...)
	views := fstest.MapFS{
		"blog/show.html":  {Data: []byte(`{{range .Entry.Breadcrumbs}}[{{.Title}}:{{.URL}}]{{end}}`)},
		"blog/index.html": {Data: []byte(`{{range skriveriPageTree "blog"}}[{{.Label}}]{{range .Children}}[{{.URL}}]{{end}}{{end}}`)},
	}
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms}, Views: views,
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) { cms.Routes(route) }},
	}, with...)
	return &site{Client: client, cms: cms, dir: dir}
}

func TestTreeRoutesAndPublicPaths(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := treeSite(t, "/blog/{slug}", driver...)
		root := s.post(t, "guide", "Guide", content.StatusPublished)
		leaf := s.post(t, "start", "Start", content.StatusPublished)
		wantAllowed(t, "save tree", s.cms.SavePageTree(s.ctx(), &content.PageTree{Collection: "blog", Items: []content.PageTreeItem{{Entry: root.ID, Children: []content.PageTreeItem{{Entry: leaf.ID}}}}}))
		s.post(t, "about", "About", content.StatusPublished)
		duplicate := *leaf
		duplicate.Slug = "about"
		if _, err := s.cms.SaveEntry(s.ctx(), &duplicate); err == nil {
			t.Fatal("nested page reused a slug already held by a root page")
		} else if _, ok := errors.AsType[*storage.SlugTakenError](err); !ok {
			t.Fatal(err)
		}
		s.Get("/blog").AssertOK().AssertSee("[Guide][/blog/guide/start][About]")
		s.Get("/blog/guide/start").AssertOK().AssertSee("[Guide:/blog/guide][Start:/blog/guide/start]")
		s.Get("/blog/about").AssertOK()
		for _, path := range []string{"start", "wrong/start", "guide/start/start"} {
			s.Get("/blog/" + path).AssertNotFound()
			if _, err := s.cms.PublishedByPath(s.ctx(), "blog", path); !errors.Is(err, storage.ErrNotFound) {
				t.Errorf("path %q: %v", path, err)
			}
		}
		if got, err := s.cms.PublishedByPath(s.ctx(), "blog", "guide/start"); err != nil || got.ID != leaf.ID {
			t.Fatalf("nested path: %v, %v", got, err)
		}
		crumbs, err := s.cms.Breadcrumbs(s.ctx(), leaf)
		if err != nil || len(crumbs) != 2 || crumbs[0].ID != root.ID || crumbs[1].ID != leaf.ID {
			t.Fatalf("crumbs: %v, %v", crumbs, err)
		}
		wantAllowed(t, "move page", s.cms.MovePage(s.ctx(), "blog", leaf.ID, "", 0))
		s.Get("/blog/guide/start").AssertNotFound()
		s.Get("/blog/start").AssertOK().AssertSee("[Start:/blog/start]")
	})
}

func TestTreeHidesUnavailableAncestors(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := treeSite(t, "/{slug}", driver...)
		root := s.post(t, "guide", "Guide", content.StatusPublished)
		leaf := s.post(t, "start", "Start", content.StatusPublished)
		wantAllowed(t, "save tree", s.cms.SavePageTree(s.ctx(), &content.PageTree{Collection: "blog", Items: []content.PageTreeItem{{Entry: root.ID, Children: []content.PageTreeItem{{Entry: leaf.ID}}}}}))
		wantAllowed(t, "save menu", s.cms.SaveNavigation(s.ctx(), &content.Navigation{Handle: "main", Items: []content.NavigationItem{{Entry: leaf.ID}}}))
		s.Get("/guide/start").AssertOK()
		assertHidden := func() {
			t.Helper()
			s.Get("/guide/start").AssertNotFound()
			s.Get("/start").AssertNotFound()
			if got, err := s.cms.EntryURL(s.ctx(), leaf); err != nil || got != "" {
				t.Errorf("url = %q, %v", got, err)
			}
			if got, n, err := s.cms.Published(s.ctx(), content.NewQuery("blog").WithLimit(1)); err != nil || n != 0 || len(got) != 0 {
				t.Errorf("published: %v, %v, %v", got, n, err)
			}
			if got, err := s.cms.PublicNavigation(s.ctx(), "main"); err != nil || len(got) != 0 {
				t.Errorf("navigation: %v, %v", got, err)
			}
			if got, err := s.cms.PublicPageTree(s.ctx(), "blog"); err != nil || len(got) != 0 {
				t.Errorf("tree: %v, %v", got, err)
			}
		}
		root.Status = content.StatusDraft
		root = s.save(t, root)
		assertHidden()
		root.Status, root.Date = content.StatusPublished, time.Now().Add(24*time.Hour)
		root = s.save(t, root)
		assertHidden()
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		wantAllowed(t, "simulate external deletion", st.Entries().Delete(s.ctx(), root.ID))
		assertHidden()
	})
}

func TestTreePreviewUsesNestedUnsavedSlug(t *testing.T) {
	t.Parallel()
	s := treeSite(t, "/blog/{slug}")
	root := s.post(t, "guide", "Guide", content.StatusPublished)
	leaf := s.post(t, "start", "Start", content.StatusDraft)
	wantAllowed(t, "save tree", s.cms.SavePageTree(s.ctx(), &content.PageTree{Collection: "blog", Items: []content.PageTreeItem{{Entry: root.ID, Children: []content.PageTreeItem{{Entry: leaf.ID}}}}}))
	cp := s.cp()
	a := decodeAnswer(t, cp.PostJSON("/cp/preview", map[string]any{"collection": "blog", "entry": leaf.ID, "slug": "changed", "status": "draft", "data": map[string]any{"title": "Changed"}}).AssertOK())
	if a.URL == nil || !strings.HasPrefix(*a.URL, "/blog/guide/changed?") {
		t.Fatalf("preview = %+v", a)
	}
	assertPreviewed(t, "nested draft", cp.Get(*a.URL).AssertOK().AssertSee("[Changed:/blog/guide/changed]"))
	cp.Get(strings.Replace(*a.URL, "/guide/", "/other/", 1)).AssertNotFound()
	s.Get(*a.URL).AssertNotFound()
}

// pageTreeReads counts the page-tree reads of a store.
type pageTreeReads struct {
	storage.Store
	n *atomic.Int32
}

func (s pageTreeReads) PageTrees() storage.PageTreeRepository {
	return countedTrees{s.Store.PageTrees(), s.n}
}

type countedTrees struct {
	storage.PageTreeRepository
	n *atomic.Int32
}

func (c countedTrees) Find(ctx context.Context, collection, site string) (*content.PageTree, error) {
	c.n.Add(1)
	return c.PageTreeRepository.Find(ctx, collection, site)
}

func TestBatchURLsAndTrailsReadThePageTreeOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	col := &content.Collection{Handle: "blog", Title: "Blog", Tree: true, Dated: true, Route: "/blog/{slug}"}
	if err := content.SaveCollection(filepath.Join(dir, "collections", "blog.yaml"), col); err != nil {
		t.Fatal(err)
	}
	ff, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ff.Close() })
	reads := &atomic.Int32{}
	client, cms := newCMS(t, "/nonexistent/never/opened", func(cfg *skriveri.Config) { cfg.Store = pageTreeReads{ff, reads} }, local)
	s := &site{Client: client, cms: cms, dir: dir}
	root := s.post(t, "guide", "Guide", content.StatusPublished)
	var entries []*content.Entry
	var items []content.PageTreeItem
	for _, slug := range []string{"a", "b", "c", "d"} {
		e := s.post(t, slug, slug, content.StatusPublished)
		entries = append(entries, e)
		items = append(items, content.PageTreeItem{Entry: e.ID})
	}
	wantAllowed(t, "save tree", cms.SavePageTree(s.ctx(), &content.PageTree{Collection: "blog", Items: []content.PageTreeItem{{Entry: root.ID, Children: items}}}))

	reads.Store(0)
	for _, e := range entries {
		if _, err := cms.EntryURL(s.ctx(), e); err != nil {
			t.Fatal(err)
		}
	}
	if got := reads.Load(); got < 4 {
		t.Fatalf("control: per-entry EntryURL read the tree %d times, the count is not measuring", got)
	}

	reads.Store(0)
	urls, err := cms.EntryURLs(s.ctx(), entries)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/blog/guide/a", "/blog/guide/b", "/blog/guide/c", "/blog/guide/d"}; !slices.Equal(urls, want) {
		t.Fatalf("urls = %v, want %v", urls, want)
	}
	trails, err := cms.BreadcrumbTrails(s.ctx(), entries)
	if err != nil || len(trails) != 4 || len(trails[3]) != 2 || trails[3][1].URL != "/blog/guide/d" {
		t.Fatalf("trails = %v, %v", trails, err)
	}
	// One read for the URLs, one for the trails.
	if got := reads.Load(); got > 2 {
		t.Fatalf("page tree read %d times for 8 lookups, want at most 2", got)
	}
}
