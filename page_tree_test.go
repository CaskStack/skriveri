package skriveri_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func editorialTreeSite(t *testing.T, driver []laraveltest.Option) *site {
	t.Helper()
	roles := fakeRoles{"viewer": {"view blog entries"}, "editor": {"edit blog entries"}}
	s := newSiteWith(t, []skriveri.Extension{roles, fakeShelves{}}, driver...)
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	col, err := st.Collections().Find(s.ctx(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	col.Tree = true
	if err := st.Collections().Save(s.ctx(), col); err != nil {
		t.Fatal(err)
	}
	return s
}

func treeItems(t *testing.T, s *site) []content.PageTreeItem {
	t.Helper()
	tree, err := s.cms.PageTree(s.ctx(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	return tree.Items
}

func invalidTreeChange(t *testing.T, err error) {
	t.Helper()
	var problem *content.ConfigError
	if !errors.As(err, &problem) || problem.Kind != content.KindPageTree {
		t.Fatalf("want page tree configuration error, got %v", err)
	}
}

func TestPageTreeEditingAndDeletion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := editorialTreeSite(t, driver)
		ctx := s.ctx()
		c := s.post(t, "charlie", "Charlie", content.StatusPublished)
		b := s.post(t, "bravo", "Bravo", content.StatusDraft)
		a := s.post(t, "alpha", "Alpha", content.StatusPublished)
		if items := treeItems(t, s); len(items) != 3 || items[0].Entry != a.ID || items[1].Entry != b.ID || items[2].Entry != c.ID {
			t.Fatalf("initial order = %+v", items)
		}
		tree := &content.PageTree{Collection: "blog", Items: []content.PageTreeItem{{Entry: c.ID}}}
		wantAllowed(t, "set first page", s.cms.SavePageTree(ctx, tree))
		if len(tree.Items) != 3 || tree.Items[1].Entry != a.ID || tree.Items[2].Entry != b.ID {
			t.Fatalf("unlisted pages = %+v", tree.Items)
		}
		wantAllowed(t, "move within root", s.cms.MovePage(ctx, "blog", c.ID, "", 2))
		if items := treeItems(t, s); items[0].Entry != a.ID || items[1].Entry != b.ID || items[2].Entry != c.ID {
			t.Fatalf("root move = %+v", items)
		}
		wantAllowed(t, "nest", s.cms.MovePage(ctx, "blog", c.ID, b.ID, 0))
		wantAllowed(t, "move branch", s.cms.MovePage(ctx, "blog", b.ID, a.ID, 0))
		invalidTreeChange(t, s.cms.MovePage(ctx, "blog", a.ID, c.ID, 0))
		invalidTreeChange(t, s.cms.MovePage(ctx, "blog", a.ID, a.ID, 0))
		invalidTreeChange(t, s.cms.MovePage(ctx, "blog", c.ID, b.ID, -1))
		invalidTreeChange(t, s.cms.MovePage(ctx, "blog", c.ID, b.ID, 1))
		invalidTreeChange(t, s.cms.DeleteEntry(ctx, a.ID))
		invalidTreeChange(t, s.cms.DeleteEntry(ctx, b.ID))
		if items := treeItems(t, s); len(items) != 1 || items[0].Entry != a.ID || len(items[0].Children) != 1 || items[0].Children[0].Entry != b.ID || len(items[0].Children[0].Children) != 1 || items[0].Children[0].Children[0].Entry != c.ID {
			t.Fatalf("failed edits changed the tree: %+v", items)
		}
		wantAllowed(t, "delete leaf", s.cms.DeleteEntry(ctx, c.ID))
		wantAllowed(t, "delete former parent", s.cms.DeleteEntry(ctx, b.ID))
		if items := treeItems(t, s); len(items) != 1 || len(items[0].Children) != 0 {
			t.Fatalf("stale pages = %+v", items)
		}
		d := s.post(t, "aardvark", "New page", content.StatusDraft)
		if items := treeItems(t, s); len(items) != 2 || items[1].Entry != d.ID {
			t.Fatalf("new page not appended = %+v", items)
		}
	})
}

func TestPageTreeAuthorisationAndScope(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := editorialTreeSite(t, driver)
		ctx := s.ctx()
		main := s.post(t, "one", "One", content.StatusPublished)
		b := fakeShelves{}.InSite(ctx, "b")
		other, err := s.cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "one", Data: map[string]any{"title": "Other"}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.cms.PageTree(withRoles(ctx), "blog")
		wantForbidden(t, "read", err, "view blog entries")
		viewer := withRoles(ctx, "viewer")
		tree, err := s.cms.PageTree(viewer, "blog")
		if err != nil || len(tree.Items) != 1 || tree.Items[0].Entry != main.ID {
			t.Fatalf("read = %+v, %v", tree, err)
		}
		wantForbidden(t, "replace", s.cms.SavePageTree(viewer, tree), "edit blog entries")
		wantForbidden(t, "move", s.cms.MovePage(viewer, "blog", main.ID, "", 0), "edit blog entries")
		wantAllowed(t, "edit", s.cms.SavePageTree(withRoles(ctx, "editor"), tree))
		_, err = s.cms.PageTree(context.WithValue(b, fakeLockedKey{}, true), "blog")
		wantForbidden(t, "site", err, "use shelf b")
		_, err = s.cms.PageTree(ctx, "pages")
		invalidTreeChange(t, err)
		invalidTreeChange(t, s.cms.SavePageTree(b, tree))
		tree.Items[0].Entry = other.ID
		invalidTreeChange(t, s.cms.SavePageTree(ctx, tree))
		wantAllowed(t, "site b", s.cms.SavePageTree(b, tree))
		if tree.Site != "b" {
			t.Fatalf("stored site = %q", tree.Site)
		}
		invalidTreeChange(t, s.cms.SavePageTree(ctx, tree))
		invalidTreeChange(t, s.cms.MovePage(ctx, "blog", main.ID, other.ID, 0))
	})
}

func TestPageTreeDoesNotPromoteOrphans(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := editorialTreeSite(t, driver)
		ctx := s.ctx()
		a := s.post(t, "alpha", "Alpha", content.StatusPublished)
		b := s.post(t, "bravo", "Bravo", content.StatusPublished)
		c := s.post(t, "charlie", "Charlie", content.StatusPublished)
		wantAllowed(t, "nest", s.cms.MovePage(ctx, "blog", b.ID, a.ID, 0))
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Entries().Delete(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.Entry(ctx, a.ID); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("expected missing parent: %v", err)
		}
		items := treeItems(t, s)
		if len(items) != 1 || items[0].Entry != c.ID {
			t.Fatalf("orphan promoted = %+v", items)
		}
		tree := &content.PageTree{Collection: "blog", Items: items}
		invalidTreeChange(t, s.cms.SavePageTree(ctx, tree))
		invalidTreeChange(t, s.cms.MovePage(ctx, "blog", c.ID, "", 0))
		tree.Items[0].Children = []content.PageTreeItem{{Entry: b.ID}}
		wantAllowed(t, "explicit repair", s.cms.SavePageTree(ctx, tree))
		if items := treeItems(t, s); len(items) != 1 || len(items[0].Children) != 1 || items[0].Children[0].Entry != b.ID {
			t.Fatalf("repaired tree = %+v", items)
		}
	})
}
