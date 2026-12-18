# Page trees

A tree gives one collection an ordered hierarchy. A navigation menu can combine pages from different collections with fixed URLs. Use both when a header should link to a few pages and a sidebar should show the entire section.

## Enable a tree

Back up the content directory and any entry database. For an existing collection, keep the current route prefix and add `tree: true` to its definition. For example, `content/collections/docs.yaml` can contain the following.

```yaml
title: Documentation
tree: true
route: /docs/{slug}
```

A tree route uses a static prefix followed by `/{slug}`, or just `/{slug}`. Omit the route for a collection with no public pages. Restart the application after changing route definitions. With automatic routes, Skriveri registers the wildcard. When mounting handlers yourself, capture the full slug path.

```go
route.Get("/docs/{slug...}", skriveri.Show("docs", "docs.show"))
```

Collections without a tree keep their existing routes. Enabling a tree leaves unplaced pages at the root. Before moving published pages, plan redirects from their previous URLs. Skriveri does not create redirects automatically.

## Arrange and publish

Open **Page tree** from the collection. Drag to reorder or tab to Move up, Move down, Indent or Outdent and press Enter. To make a page a child, place it after its intended parent and indent it. A move carries the whole branch. Choose **Save tree** to publish the arrangement immediately. You need permission to view and edit entries in the collection. Placing a published page under a draft, scheduled or missing ancestor hides it, and moving it out shows it again. Either change also needs permission to publish in the collection.

- An entry ID can appear once. Cycles and nesting deeper than 16 levels are rejected. Slugs remain unique throughout the collection on a site, even across different parents.
- Draft, scheduled and missing ancestors hide their descendants from the public tree, listings and nested routes. Restore a missing parent or explicitly place each stranded page in a full replacement tree.
- Move children before deleting their parent. Restoring a deleted leaf can recover its previous position until the next tree save.
- New entries follow the saved roots in slug order. Saving the full tree replaces the previous order. Reload before editing if another editor may have saved changes.

## Render a sidebar and trail

`skriveriPageTree` returns public links in tree order. Reuse the recursive partial from [Navigation](navigation.md).

```html
{{with skriveriPageTree "docs"}}
  <nav aria-label="Documentation">{{template "partials.menu" .}}</nav>
{{end}}

{{$page := .Entry}}
{{with $page.Breadcrumbs}}
  <nav aria-label="Breadcrumb">
    {{range .}}
      {{if eq .ID $page.ID}}<span aria-current="page">{{.Title}}</span>
      {{else}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
    {{end}}
  </nav>
{{end}}
```

In Go, use `cms.PublishedByPath(ctx, "docs", "guide/install")` for a public lookup beneath the route prefix. `cms.EntryURL`, `cms.Breadcrumbs` and `cms.PublicPageTree` return the current path, trail and hierarchy. Entry references in menus follow moves. Fixed URL links keep the exact path you supplied. For a list of entries, such as a sitemap or a feed, use `cms.EntryURLs` and `cms.BreadcrumbTrails`: they read each page tree once, where a loop over `EntryURL` or `Breadcrumbs` reads it once per entry.

For writes, use the same service calls as the control panel and the agent tools:

- `cms.PageTree(ctx, collection)` returns the active site's tree, drafts included. Its version is `storage.PageTreeVersion` of that tree.
- `cms.SavePageTree(ctx, tree)` replaces the whole tree. Build it from the tree you read, keep the items you do not change, and pass that version with `skriveri.WithExpectedVersion` so a stale copy fails with a `*storage.VersionConflictError`. A save without a version is last-write-wins.
- `cms.MovePage(ctx, collection, entryID, parentID, index)` moves a branch to a zero-based index among the new siblings. An empty parent means the root. It takes the same version option as `SavePageTree`.

Both writes need view and edit access to the collection. Publishing as well is required when the change hides or shows a published page.

## Automate changes

```sh
go run . skriveri:tree docs --json
go run . skriveri:page:move docs "$CHILD_ID" --parent="$PARENT_ID" --index=0 --json
go run . skriveri:tree:save docs --items="$ITEMS_JSON" --json
```

Use actual entry IDs. Index zero inserts the page first after removing it from its previous position. Omit the parent to move to the root. For a full save, supply the nested `items` array returned by the read command. Unlisted pages return to the root. The [MCP tools](agents.md) are `get_page_tree`, `save_page_tree` and `move_page`.

## Upgrade and rollback

Both drivers keep tree definitions in `content/trees/{collection}.yaml` or `content/trees/{site}/{collection}.yaml`. Import and export include them. Entry files stay in place. No entry schema migration is required. Custom stores must implement [PageTrees and Navigations](extensions.md#page-trees).

After upgrading from v0.3.2, check the existing flat URLs before enabling a tree. After moving a page, check its new route, breadcrumb, menu and any external links. To return to flat paths, remove the tree flag and restore the previous route registration. Keep the tree file for later reuse. To roll back the application itself, restore the previous content configuration, dependency versions and application build together.
