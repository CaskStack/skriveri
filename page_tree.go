package skriveri

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func treeProblem(collection, format string, args ...any) error {
	return &content.ConfigError{Kind: content.KindPageTree, Handle: collection, Problems: []string{fmt.Sprintf(format, args...)}}
}

// PageTree returns the active site's ordered pages, including drafts. Pages
// not yet placed follow the saved roots in slug order. A missing parent
// hides its branch, so a broken reference never promotes its children.
func (c *CMS) PageTree(ctx context.Context, collection string) (*content.PageTree, error) {
	return c.pageTree(ctx, collection, nil, nil)
}

// SavePageTree replaces the active site's tree. A caller needs view and
// edit on the collection, and publish as well when the new tree hides a
// published page under a draft, scheduled or missing ancestor, or shows
// one again. Unlisted pages are appended as roots in slug order. A version
// from [WithExpectedVersion] limits the save to the tree [CMS.PageTree]
// returned, as [storage.PageTreeVersion] fingerprints it; otherwise it
// fails with a *VersionConflictError.
func (c *CMS) SavePageTree(ctx context.Context, tree *content.PageTree) error {
	if err := content.ValidatePageTree(tree); err != nil {
		return err
	}
	saved, err := c.pageTree(ctx, tree.Collection, tree, nil)
	if err == nil {
		*tree = *saved
	}
	return err
}

// MovePage moves an entire branch to a zero-based index among the target
// siblings after removing the branch. An empty parent means the root level.
// It needs the permissions SavePageTree does, and checks a version from
// [WithExpectedVersion] as SavePageTree does.
func (c *CMS) MovePage(ctx context.Context, collection, entry, parent string, index int) error {
	_, err := c.pageTree(ctx, collection, nil, func(tree *content.PageTree) error {
		siblings, at := pagePosition(&tree.Items, entry)
		if siblings == nil {
			return treeProblem(collection, "entry: choose an existing page in this tree")
		}
		item := (*siblings)[at]
		*siblings = slices.Delete(*siblings, at, at+1)
		dest := &tree.Items
		if parent != "" {
			group, i := pagePosition(&tree.Items, parent)
			if group == nil {
				return treeProblem(collection, "parent: choose a page outside the branch being moved")
			}
			dest = &(*group)[i].Children
		}
		if index < 0 || index > len(*dest) {
			return treeProblem(collection, "index: choose a position between 0 and %d after removing the page", len(*dest))
		}
		*dest = slices.Insert(*dest, index, item)
		return nil
	})
	return err
}

func pagePosition(items *[]content.PageTreeItem, entry string) (*[]content.PageTreeItem, int) {
	for i := range *items {
		item := &(*items)[i]
		if item.Entry == entry {
			return items, i
		}
		if group, j := pagePosition(&item.Children, entry); group != nil {
			return group, j
		}
	}
	return nil, -1
}

// pageTree resolves permissions before taking the lock, then reads and
// optionally changes one consistent tree within this CMS.
func (c *CMS) pageTree(ctx context.Context, collection string, replacement *content.PageTree, move func(*content.PageTree) error) (*content.PageTree, error) {
	site, err := c.scopeSite(ctx, "")
	if err != nil {
		return nil, err
	}
	col, err := c.Collection(ctx, collection)
	if err != nil {
		return nil, err
	}
	if !col.Tree {
		return nil, treeProblem(collection, "enable tree: true on this collection before arranging pages")
	}
	writing := replacement != nil || move != nil
	if writing {
		if err := c.allowEntries(ctx, content.ActionEdit, collection); err != nil {
			return nil, err
		}
	}
	if replacement != nil && replacement.Site != "" && replacement.Site != site {
		return nil, treeProblem(collection, "site: save the tree on the active site")
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	c.pageTreeMu.Lock()
	defer c.pageTreeMu.Unlock()
	tree, err := s.PageTrees().Find(ctx, collection, site)
	if errors.Is(err, storage.ErrNotFound) {
		tree = &content.PageTree{Collection: collection, Site: site}
	} else if err != nil {
		return nil, err
	}
	entries, err := s.Entries().Query(ctx, content.NewQuery(collection).WithSite(site).OrderBy(content.AttrSlug, content.Asc))
	if err != nil {
		return nil, err
	}
	var covered map[string]bool
	if writing {
		if _, protected := storage.ExpectedVersion(ctx); protected {
			// The version is of the tree as [CMS.PageTree] reads it.
			view := tree.Clone()
			if err := completePageTree(view, entries, nil, false); err != nil {
				return nil, err
			}
			if err := storage.CheckVersion(ctx, storage.PageTreeVersion(view)); err != nil {
				return nil, err
			}
			ctx = storage.WithoutExpectedVersion(ctx)
		}
		covered = coveredPages(ctx, tree.Items, entries)
	}
	if err := completePageTree(tree, entries, replacement, writing); err != nil {
		return nil, err
	}
	if move != nil {
		if err := move(tree); err != nil {
			return nil, err
		}
	}
	if writing {
		if err := content.ValidatePageTree(tree); err != nil {
			return nil, err
		}
		// Placing a published page under a hidden ancestor takes it off
		// the public site, and lifting it out puts it back: both are a
		// change of publication, whatever the entry's own status says.
		if !maps.Equal(covered, coveredPages(ctx, tree.Items, entries)) {
			if err := c.allowEntries(ctx, content.ActionPublish, collection); err != nil {
				return nil, err
			}
		}
		if err := s.PageTrees().Save(ctx, tree); err != nil {
			return nil, err
		}
	}
	return tree, nil
}

// coveredPages returns the published pages of a tree that an ancestor
// hides from the public site: one that is missing, a draft, or dated in
// the future, as the public tree, listings and nested routes read it.
func coveredPages(ctx context.Context, items []content.PageTreeItem, entries []*content.Entry) map[string]bool {
	now := clockNow(ctx)
	shown := make(map[string]bool, len(entries))
	published := make(map[string]bool, len(entries))
	for _, e := range entries {
		published[e.ID] = e.Status == "" || e.Status == content.StatusPublished
		shown[e.ID] = published[e.ID] && (e.Date.IsZero() || !e.Date.After(now))
	}
	covered := map[string]bool{}
	var walk func([]content.PageTreeItem, bool)
	walk = func(items []content.PageTreeItem, hidden bool) {
		for _, item := range items {
			if hidden && published[item.Entry] {
				covered[item.Entry] = true
			}
			walk(item.Children, hidden || !shown[item.Entry])
		}
	}
	walk(items, false)

	return covered
}

// completePageTree distinguishes new entries from descendants stranded by
// an external deletion. Only an explicit placement can repair a stranded page.
func completePageTree(tree *content.PageTree, entries []*content.Entry, replacement *content.PageTree, writing bool) error {
	live := make(map[string]bool, len(entries))
	for _, e := range entries {
		live[e.ID] = true
	}
	orphan := map[string]bool{}
	var prune func([]content.PageTreeItem, bool) []content.PageTreeItem
	prune = func(items []content.PageTreeItem, missing bool) []content.PageTreeItem {
		out := make([]content.PageTreeItem, 0, len(items))
		for _, item := range items {
			hidden := missing || !live[item.Entry]
			item.Children = prune(item.Children, hidden)
			if !hidden {
				out = append(out, item)
			} else if live[item.Entry] {
				orphan[item.Entry] = true
			}
		}
		return out
	}
	tree.Items = prune(tree.Items, false)
	if replacement != nil {
		tree.Items = replacement.Clone().Items
	}
	var mark func([]content.PageTreeItem) error
	mark = func(items []content.PageTreeItem) error {
		for _, item := range items {
			if !live[item.Entry] {
				return treeProblem(tree.Collection, "entry %q: choose a page in this collection on the active site", item.Entry)
			}
			delete(live, item.Entry)
			if err := mark(item.Children); err != nil {
				return err
			}
		}
		return nil
	}
	if err := mark(tree.Items); err != nil {
		return err
	}
	for _, e := range entries {
		if !live[e.ID] {
			continue
		}
		if orphan[e.ID] {
			if writing {
				return treeProblem(tree.Collection, "restore the missing parent or explicitly place page %q before saving", e.ID)
			}
			continue
		}
		tree.Items = append(tree.Items, content.PageTreeItem{Entry: e.ID})
	}
	return nil
}

// deletePageEntry preserves a deleted leaf's position for restoration until
// the next tree save. Never remove a parent while it has live descendants.
func (c *CMS) deletePageEntry(ctx context.Context, s storage.Store, e *content.Entry) error {
	col, err := s.Collections().Find(ctx, e.Collection)
	if err != nil {
		return err
	}
	if !col.Tree {
		return s.Entries().Delete(ctx, e.ID)
	}
	c.pageTreeMu.Lock()
	defer c.pageTreeMu.Unlock()
	tree, err := s.PageTrees().Find(ctx, e.Collection, e.Site)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err == nil {
		group, i := pagePosition(&tree.Items, e.ID)
		if group != nil && len((*group)[i].Children) > 0 {
			entries, err := s.Entries().Query(ctx, content.NewQuery(e.Collection).WithSite(e.Site))
			if err != nil {
				return err
			}
			live := make(map[string]bool, len(entries))
			for _, child := range entries {
				live[child.ID] = true
			}
			if livePageBelow((*group)[i].Children, live) {
				return treeProblem(e.Collection, "move or delete the children of %q before deleting it", e.Slug)
			}
		}
	}
	return s.Entries().Delete(ctx, e.ID)
}

func livePageBelow(items []content.PageTreeItem, live map[string]bool) bool {
	for _, item := range items {
		if live[item.Entry] || livePageBelow(item.Children, live) {
			return true
		}
	}
	return false
}

// repairRestoredPage runs after a deleted page is recreated. A deleted
// parent keeps its node in the tree, so a page restored while its parent is
// still deleted would sit under a missing page: hidden, and blocking every
// move. It is lifted to its parent's place instead, repeatedly while the
// parent is missing. Restoring the parent first needs no repair: the page is
// still under its node. Repair is best effort; the page is already restored,
// and a save of the tree places it explicitly.
func (c *CMS) repairRestoredPage(ctx context.Context, s storage.Store, e *content.Entry) {
	col, err := s.Collections().Find(ctx, e.Collection)
	if err != nil || !col.Tree {
		return
	}
	c.pageTreeMu.Lock()
	defer c.pageTreeMu.Unlock()
	tree, err := s.PageTrees().Find(ctx, e.Collection, e.Site)
	if err != nil {
		return
	}
	entries, err := s.Entries().Query(ctx, content.NewQuery(e.Collection).WithSite(e.Site))
	if err != nil {
		return
	}
	live := make(map[string]bool, len(entries))
	for _, other := range entries {
		live[other.ID] = true
	}
	changed := false
	for liftBeforeMissingParent(&tree.Items, e.ID, live) {
		changed = true
	}
	if changed {
		_ = s.PageTrees().Save(ctx, tree)
	}
}

// liftBeforeMissingParent moves the page, with its branch, to just before
// its parent when that parent is not live, and reports whether it did.
func liftBeforeMissingParent(items *[]content.PageTreeItem, id string, live map[string]bool) bool {
	for i := range *items {
		item := &(*items)[i]
		for j, child := range item.Children {
			if child.Entry != id {
				continue
			}
			if live[item.Entry] {
				return false
			}
			item.Children = slices.Delete(item.Children, j, j+1)
			*items = slices.Insert(*items, i, child)
			return true
		}
		if liftBeforeMissingParent(&item.Children, id, live) {
			return true
		}
	}
	return false
}
