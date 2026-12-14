package skriveri_test

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func TestNavigationPermissionsAndReferences(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		roles := fakeRoles{
			"creator": {"create navigation", "view blog entries"},
			"editor":  {"edit main navigation"},
			"viewer":  {"view main navigation"},
		}
		s := newSiteWith(t, []skriveri.Extension{roles}, driver...)
		entry := s.post(t, "entry", "Example", content.StatusPublished)
		n := &content.Navigation{Handle: "main", Title: "Main", Items: []content.NavigationItem{{Entry: entry.ID}}}
		creator, editor, viewer := withRoles(s.ctx(), "creator"), withRoles(s.ctx(), "editor"), withRoles(s.ctx(), "viewer")
		wantForbidden(t, "create", s.cms.SaveNavigation(editor, n), "create navigation")
		wantAllowed(t, "create", s.cms.CreateNavigation(creator, n))
		n.Title = "Changed"
		if err := s.cms.CreateNavigation(creator, n); !errors.Is(err, skriveri.ErrExists) {
			t.Fatalf("duplicate create: %v", err)
		}
		wantForbidden(t, "edit", s.cms.SaveNavigation(creator, n), "edit main navigation")
		wantForbidden(t, "link restricted collection", s.cms.SaveNavigation(editor, n), "view blog entries")
		wantForbidden(t, "delete", s.cms.DeleteNavigation(viewer, "main"), "delete main navigation")
		links, err := s.cms.PublicNavigation(viewer, "main")
		if err != nil || len(links) != 0 {
			t.Fatalf("restricted links = %v, %v", links, err)
		}
		n.Items = []content.NavigationItem{{Label: "Shop", URL: "/shop", Children: []content.NavigationItem{{Entry: content.NewID()}}}}
		var invalid *content.ConfigError
		if err := s.cms.SaveNavigation(editor, n); !errors.As(err, &invalid) || !strings.Contains(err.Error(), "items.0.children.0.entry") {
			t.Fatalf("missing entry: %v", err)
		}
		wantAllowed(t, "create footer", s.cms.SaveNavigation(s.ctx(), &content.Navigation{Handle: "footer", Title: "Footer"}))
		list, err := s.cms.Navigations(viewer)
		if err != nil || len(list) != 1 || list[0].Handle != "main" || list[0].Title != "Main" {
			t.Fatalf("menus after rejected edits = %v, %v", list, err)
		}
		_, err = s.cms.Navigation(viewer, "footer")
		wantForbidden(t, "read", err, "view footer navigation")
		n.Items[0].Children = nil
		wantAllowed(t, "edit", s.cms.SaveNavigation(editor, n))
		wantAllowed(t, "delete", s.cms.DeleteNavigation(s.ctx(), "main"))
		if _, err := s.cms.Navigation(s.ctx(), "main"); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("deleted menu: %v", err)
		}
	})
}

func TestNavigationSiteIsolation(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSiteWith(t, []skriveri.Extension{fakeShelves{}}, driver...)
		b := fakeShelves{}.InSite(s.ctx(), "b")
		a := s.post(t, "alpha", "Alpha", content.StatusPublished)
		e, err := s.cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "beta", Status: content.StatusPublished, Data: map[string]any{"title": "Beta"}})
		if err != nil {
			t.Fatal(err)
		}
		n := &content.Navigation{Handle: "main", Title: "Default", Items: []content.NavigationItem{{Entry: a.ID}}}
		wantAllowed(t, "default", s.cms.SaveNavigation(s.ctx(), n))
		var invalid *content.ConfigError
		if err := s.cms.SaveNavigation(b, n); !errors.As(err, &invalid) {
			t.Fatalf("cross-site link: %v", err)
		}
		n.Title = "Other"
		n.Items[0].Entry = e.ID
		wantAllowed(t, "second site", s.cms.SaveNavigation(b, n))
		list, err := s.cms.Navigations(b)
		if err != nil || len(list) != 1 || list[0].Site != "b" || list[0].Title != "Other" {
			t.Fatalf("site menus = %v, %v", list, err)
		}
		if err := s.cms.SaveNavigation(s.ctx(), list[0]); !errors.As(err, &invalid) {
			t.Fatalf("cross-site write: %v", err)
		}
		links, err := s.cms.PublicNavigation(b, "main")
		if err != nil || len(links) != 1 || links[0].URL != "/b/blog/beta" {
			t.Fatalf("localized links = %v, %v", links, err)
		}
		// A hand-edited file can refer to an entry in a different site.
		store, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		n.Site = "b"
		n.Items[0].Entry = a.ID
		wantAllowed(t, "external change", store.Navigations().Save(b, n))
		if links, err := s.cms.PublicNavigation(b, "main"); err != nil || len(links) != 0 {
			t.Fatalf("cross-site links = %v, %v", links, err)
		}
		wantAllowed(t, "remove second menu", s.cms.DeleteNavigation(b, "main"))
		if remaining, err := s.cms.Navigation(s.ctx(), "main"); err != nil || remaining.Title != "Default" {
			t.Fatalf("default menu = %v, %v", remaining, err)
		}
	})
}
