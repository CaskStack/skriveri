# Rendering your site

Skriveri doesn't take over your application's routes. You declare the pages that show content in `routes/web.go`, with handlers Skriveri provides, and render them with your own views (or your own Inertia pages).

To serve selected entry fields as JSON, register the [Content API](content-api.md).

See [Static caching](static-caching.md) to reuse public HTML on anonymous requests and check when a page refreshes.

## What the public site shows

Every helper on this page shows only **public** entries:

- the entry is published (or has no status), and
- its date, if it has one, is not in the future. A dated entry with a future date is *scheduled*: it appears by itself once its date passes, with no change to the entry. The time comes from the application's clock, so `client.TravelTo` moves it in tests.

Drafts are never shown, whatever options you pass. To show scheduled entries too (for a preview site, say), pass `skriveri.IncludeFuture()`. The one exception is a [live preview](#live-preview), which shows a draft, a scheduled entry, or an entry that has never been saved on its own page, only to an editor signed in to the control panel.

The same rule is in the service layer as `(*CMS).Published(ctx, query)` and `(*CMS).PublishedBySlug(ctx, collection, slug)`, for handlers of your own.

## Routes

```go
// routes/web.go
route.Get("/blog", skriveri.Index("blog", "blog.index"))
route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show"))
```

- `Show(collection, view, options...)` renders `view` with the entry whose slug the route's `{slug}` names. A missing slug, a draft, or a scheduled entry answers `404`. If the route also has `{id}`, `{year}`, `{month}`, `{day}`, or a data field such as `{category}`, each must match the entry, so an entry has one URL. Other wildcards, such as a `{lang}` in a router prefix, name nothing on the entry and are ignored. It sets the page's title to the entry's title and, when the entry has a `description`, `excerpt`, or `summary` field, its description (see [Head metadata](#head-metadata)).
- `Index(collection, view, options...)` renders `view` with a page of the collection's entries in its default order (the collection's `sort`, or newest first for a dated collection). The page comes from `?page=`, 20 entries to a page. A page past the last one answers `404`; page 1 of an empty collection is still a page. Its title is the collection's title.

Laravel matches routes before it serves files from `public/`, so a route such as `/{slug}` would hide `public/robots.txt` or `public/favicon.ico`. `Show` takes care of that: when no entry matches, it serves the file from `public/` at the request's path, if there is one, before answering `404`. For the same reason, don't put a `Where` constraint on a `{slug}` that shares the top level with files: a path that fails a constraint answers `404` before `Show` runs. (`Show` checks slugs itself.)

View names use dots for directories, as `web.View` does: `blog.show` is `resources/views/blog/show.html`. (`blog/show` works too.)

### Options

| Option | Effect |
| --- | --- |
| `skriveri.PerPage(10)` | Entries on an index page (default 20). |
| `skriveri.WithQuery(func(q content.EntryQuery) content.EntryQuery { ... })` | Narrows the entries, such as `q.Where("featured", content.Eq, true)`. It can't show drafts. |
| `skriveri.WithData(func(r *web.Request) (map[string]any, error) { ... })` | Data of your own: `.Extra` in the view, extra props in an Inertia page. |
| `skriveri.IncludeFuture()` | Shows scheduled entries too. |
| `skriveri.WithHead(func(r *web.Request, e *skriveri.SiteEntry) head.Head { ... })` | Replaces the head metadata `Show` sets. |
| `skriveri.WithoutHead()` | Sets no head metadata at all. |

### Every routed collection at once

When a collection's YAML has a route, such as `route: /blog/{slug}`, `(*CMS).Routes` can mount it for you:

```go
// bootstrap/app.go
cms := skriveri.New()

return laravel.Options{
	Packages: []laravel.Package{cms},
	Routes: laravel.Routes{
		Web: func(route *routing.Router, cfg *config.Config) {
			routes.Web(route, cfg)
			cms.Routes(route)
		},
	},
	// ...
}
```

`cms.Routes` **replaces** hand-written routes for the same collection; it doesn't add to them. Use one or the other for each collection: if `routes/web.go` already has `route.Get("/blog/{slug}", ...)` and the blog collection's `route` is `/blog/{slug}`, both claim the same pattern, and the application stops at startup with a route pattern conflict. Delete the hand-written routes when you switch to `cms.Routes`, or leave a collection's `route` for URLs only and keep mounting it by hand without calling `cms.Routes`.

For each collection whose route pattern has `{slug}`, it adds a `Show` route rendering `<collection>.show`, named `skriveri.site.<collection>.show`. When the pattern is a fixed path followed by `/{slug}` (`/blog/{slug}`), it also adds an `Index` route at that path (`/blog`) rendering `<collection>.index`, named `skriveri.site.<collection>.index`; it answers `404` until you create that view. `/{slug}` gets no index, since `/` is your home page. Options you pass apply to every route.

`Routes` reads the collections when the application builds its routes, so **adding a collection or changing a collection's `route` needs a restart**. Entries don't: they show up as soon as they're saved, or, with the flat-file store, as soon as their file changes. `Routes` opens the content store at startup, and stops the application from starting if the collections can't be read.

Mount `Show` and `Index` yourself for other view names, per-collection options, or Inertia pages.

### Featured posts

To list only some entries, narrow the query with `WithQuery`. A route for featured posts, given a `featured` toggle in the blog's blueprint:

```go
route.Get("/featured", skriveri.Index("blog", "blog.index",
	skriveri.WithQuery(func(q content.EntryQuery) content.EntryQuery {
		return q.Where("featured", content.Eq, true)
	}),
))
```

In a view of a page that has its own handler, such as the home page, filter in the template instead:

```html
{{range skriveriEntries "blog"}}{{if .Get "featured"}}
    <a href="{{.URL}}">{{.Title}}</a>
{{end}}{{end}}
```

`skriveriEntries` with a number takes the first entries before the filter, so leave the number out when you filter.

## Views

`Show` renders its view with a `skriveri.ShowData`, and `Index` with a `skriveri.IndexData`:

| `ShowData` | |
| --- | --- |
| `.Entry` | The entry, a `*skriveri.SiteEntry`. |
| `.Collection` | Its collection: `.Handle`, `.Title`, `.Route`, `.Dated`. |
| `.Extra` | What `WithData` added. |

| `IndexData` | |
| --- | --- |
| `.Entries` | The entries on this page, `[]*skriveri.SiteEntry`. |
| `.Collection` | The collection. |
| `.Paginator` | The framework's `*pagination.Paginator`: `CurrentPage`, `LastPage`, `Total`, `PreviousPageURL`, `NextPageURL`, and `Links`. |
| `.Extra` | What `WithData` added. |

A `SiteEntry` has:

| Field or method | |
| --- | --- |
| `.ID`, `.Slug`, `.Collection` | The entry's ULID, slug, and collection handle. |
| `.Title` | The `title` field, or the slug. |
| `.URL` | The entry's path from its collection's route pattern, such as `/blog/hello-world`; empty without a route. `{slug}`, `{id}`, a data field such as `{category}`, and `{year}`, `{month}`, `{day}` from the date are filled in. Use `{{url .URL}}` for a full URL. |
| `.Status`, `.Date`, `.UpdatedAt` | As stored; `.Date` is zero when the entry has none. |
| `.Data` | The field values by handle, normalised (text, `int64`, `bool`, `time.Time`, lists). |
| `.Get "handle"` | One field's (or attribute's) value, or nothing. |
| `.HTML "handle"` | A markdown field rendered to HTML; any other field escaped as text. |
| `.Content` | `.HTML "content"`. |
| `.Related "handle"` | The public entries an `entries` field links to, in order, skipping ones that are gone or not public. |
| `.Form "handle"` | The form a `form` field names, ready for `{{template "skriveri::form" .}}`, or nothing, so `with` skips it, when the field is empty or the form is gone; see [Forms](#forms). |
| `.Terms "handle"` | The terms a `terms` field holds, in order, as `SiteTerm` values with `Slug`, `Title`, and `URL`; see [Taxonomies](#taxonomies). |

The views below share a layout, as the framework's templates guide describes. A new application has no `layout` view, and a view that renders one that doesn't exist fails with `500` ("no such template \"layout\""), so create `resources/views/layout.html` first:

```html
<!DOCTYPE html>
<html lang="en">
    <head>
        <meta charset="utf-8">
        {{head}}
    </head>
    <body>
        <main>
            {{block "content" .}}{{end}}
        </main>
    </body>
</html>
```

`{{head}}` writes the page's `<title>` and description, which the handlers set (see [Head metadata](#head-metadata)). Add your stylesheet after it, such as `{{vite "resources/css/app.css"}}` when your application builds one with Vite.

`resources/views/blog/show.html`:

```html
{{template "layout" .}}

{{define "content"}}
<article>
    <h1>{{.Entry.Title}}</h1>
    {{if not .Entry.Date.IsZero}}
        <time datetime="{{date "2006-01-02" .Entry.Date}}">{{date "January 2, 2006" .Entry.Date}}</time>
    {{end}}

    {{.Entry.Content}}

    {{with .Entry.Get "tags"}}<p>Tagged {{join ", " .}}</p>{{end}}

    {{with .Entry.Related "related"}}
        <h2>Related</h2>
        <ul>{{range .}}<li><a href="{{.URL}}">{{.Title}}</a></li>{{end}}</ul>
    {{end}}
</article>
{{end}}
```

`resources/views/blog/index.html`:

```html
{{template "layout" .}}

{{define "content"}}
<h1>{{.Collection.Title}}</h1>

{{range .Entries}}
    <article>
        <h2><a href="{{.URL}}">{{.Title}}</a></h2>
        <p>{{forHumans .Date}}</p>
        {{.HTML "summary"}}
    </article>
{{else}}
    <p>Nothing here yet.</p>
{{end}}

{{template "pagination::links" .Paginator}}
{{end}}
```

`pagination::links` is the framework's view, and its links use Tailwind CSS classes: an application without Tailwind, or whose stylesheet doesn't name those classes (see the framework's pagination guide), shows them unstyled. To style paging your own way, use the paginator directly:

```html
{{with .Paginator}}{{if gt .LastPage 1}}
<nav aria-label="Pagination">
    {{with .PreviousPageURL}}<a href="{{.}}" rel="prev">Newer</a>{{end}}
    <span>Page {{.CurrentPage}} of {{.LastPage}}</span>
    {{with .NextPageURL}}<a href="{{.}}" rel="next">Older</a>{{end}}
</nav>
{{end}}{{end}}
```

The layout calls `{{head}}` in its `<head>`, so the titles and descriptions the handlers set appear.

### Head metadata

`Show` merges `head.Head{Title: entry title, Description: ...}` with `head.Merge`, and `Index` merges the collection's title, so `{{head}}` renders `Hello world · Acme`. Your application's title template and defaults still apply. Replace it with `WithHead`, or turn it off with `WithoutHead` and merge your own in a middleware.

## View functions

Any view can read content without a handler of its own:

```html
<h2>Latest posts</h2>
<ul>
    {{range skriveriEntries "blog" 5}}
        <li><a href="{{.URL}}">{{.Title}}</a></li>
    {{end}}
</ul>

{{with skriveriEntry "pages" "about"}}
    <section>{{.Content}}</section>
{{end}}

{{skriveriMarkdown .Notice}}
```

| Function | Returns |
| --- | --- |
| `skriveriEntries "blog" 5` | The collection's public entries in its default order, at most 5 (leave the number out for all). |
| `skriveriEntry "pages" "about"` | The public entry with that slug, or nothing, so `with` skips it. |
| `skriveriMarkdown text` | Markdown rendered to HTML, with the same safety setting as fields. |
| `skriveriAssetURL "images/logo.png"` | The public URL of an asset, by its path relative to the assets root. A path that isn't a safe relative path, or a disk without public URLs, fails the render. |
| `skriveriTerms "tags"` | The taxonomy's terms that public entries use, by title, each with its `Count`. With a number (`skriveriTerms "tags" 10`), the most used that many, the most used first. |
| `skriveriTerm "tags" "go"` | One term with its `Count`, or nothing, so `with` skips it, when it has no stored data and no public entry uses it. |

An unknown collection fails the render, so a typo shows up in your tests.

## Globals

`skriveriGlobal` reads a global set's values (see [Global sets](../README.md#global-sets)), so a layout can show the site's name and footer on every page:

```html
{{- $site := skriveriGlobal "site" -}}
<header>
    {{with $site.Asset "logo"}}<img src="{{.URL}}" alt="">{{end}}
    <a href="/">{{$site.Get "site_name"}}</a>
    {{if $site.Has "tagline"}}<p>{{$site.Get "tagline"}}</p>{{end}}
</header>
...
<footer>{{$site.HTML "footer"}}</footer>
```

It returns a `*skriveri.SiteGlobal`, whose methods match `SiteEntry`'s:

| Field or method | Returns |
| --- | --- |
| `.Handle`, `.Title`, `.UpdatedAt`, `.Data` | The set's handle and title, when its values last changed (zero before the first save), and the values by field handle. |
| `.Get "field"` | A field's value, or nothing. |
| `.Has "field"` | Whether the field has a value. Empty values are never stored, so a value is never `""` or an empty list. |
| `.HTML "field"` | A `markdown` field rendered to HTML, with the same safety setting and cache as an entry's (keyed by set, field, and update time); any other field's value escaped as text. |
| `.Assets "field"`, `.Asset "field"` | An `assets` field's assets with their public URLs, as on an entry. |
| `.Related "field"` | The public entries an `entries` field links to, in order, leaving out drafts, scheduled entries, and entries that no longer exist. |
| `.Form "field"` | The form a `form` field names, or nothing, as on an entry. |
| `.Group "field"`, `.Rows "field"`, `.Blocks "field"` | A group, grid, or replicator field's values; see [Structured content](#structured-content). |

A set with no values yet renders as empty, so a layout works before anyone has saved one. An unknown set fails the render, so a typo shows up in your tests.

It is cheap enough to call on every request: each render reads a set once, however often the template asks for it (the result is kept for the rest of that render), the flat-file driver serves it from its in-memory index, and the database driver reads one row. A change shows on the next render; there is no cache to clear.

## Assets

An `assets` field holds paths relative to the assets root (`SKRIVERI_ASSETS_PATH` on the `SKRIVERI_ASSETS_DISK` disk), such as `images/cover.jpg`. A `SiteEntry` turns them into links:

```html
{{with .Entry.Asset "cover"}}
    {{if .IsImage}}<img class="cover" src="{{.URL}}" alt="">{{end}}
{{end}}

<ul>
    {{range .Entry.Assets "downloads"}}
        <li><a href="{{.URL}}">{{.Name}}</a> ({{.MIME}})</li>
    {{end}}
</ul>
```

| Method | Returns |
| --- | --- |
| `.Assets "field"` | The field's assets as `SiteAsset` values, in the field's order. |
| `.Asset "field"` | The field's first asset, or nothing, so `with` skips it. |

A `SiteAsset` has `Path`, `Name`, `URL`, `MIME`, `Kind` (`image`, `video`, `audio`, `document`, or `other`), and `IsImage`. They come from the path alone: rendering reads no files and makes no requests to the disk, so a page stays fast on S3, and an asset deleted since the entry was saved still gives a URL (which then answers `404`). A path that isn't a safe relative path, such as one with `..`, is skipped. Outside an entry, `{{skriveriAssetURL "images/logo.png"}}` gives an asset's URL.

The public disk serves its files at `/storage/...` itself; see the README's [Assets](../README.md#assets) section.

## Structured content

Three field types nest other fields: a `group` (one object of child fields, such as an address), a `grid` (a list of rows with the same fields, such as a cast), and a `replicator` (a list of blocks, each of one of several kinds of set, such as a page's text and image blocks). Their children can be any field type, to four levels deep. The stored values are plain data (`.Get` returns them as maps and lists), but a template reads them with the same methods it reads an entry's own fields with.

An entry, a global set, a term, and each group, row, and block all offer these methods, by the handle of a field inside them:

| Method | Returns |
| --- | --- |
| `.Get "field"` | The field's value, or nothing. |
| `.Has "field"` | Whether the field has a value. |
| `.HTML "field"` | A `markdown` field rendered to HTML, with the entry's safety setting; any other field's value escaped as text. |
| `.Assets "field"`, `.Asset "field"` | An `assets` field's assets with their public URLs. |
| `.Related "field"` | The public entries an `entries` field links to. |
| `.Terms "field"` | The terms a `terms` field holds. |
| `.Form "field"` | The form a `form` field names, or nothing. |
| `.Group "field"` | A `group` field's values, or nothing when it is empty, so `with` skips it. |
| `.Rows "field"` | A `grid` field's rows, in order. |
| `.Blocks "field"` | A `replicator` field's blocks, in order, without the sets that are switched off. |

`.Group`, each of `.Rows`, and each of `.Blocks` is a `*skriveri.SiteValues`: it has the methods above, and the fields below. Everything works the same at any depth, so a block's grid's row has `.HTML` and `.Asset` too.

| Field | Holds |
| --- | --- |
| `.Type` | A block's set handle, such as `image`; empty for a group or a row. |
| `.Index` | The position among the rows, or among the enabled blocks, from 0. |
| `.First`, `.Last` | Whether it is the first or the last of the rows or the enabled blocks. |
| `.Path` | Where the values are in the entry's data, such as `address` or `blocks.2`. A block's position counts the sets that are switched off. |
| `.Data` | The values by field handle. Don't change it. |
| `.Entry`, `.Owner` | The entry the values are in (nothing for a global set or a term), and the entry, global set, or term. |
| `.Extra` | The data `skriveriBlocks` was given, or nothing. |

### Groups and grids

```yaml
# content/blueprints/show.yaml
title: Show
fields:
  - {handle: title, type: text, required: true}
  - handle: address
    type: group
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text}
  - handle: cast
    type: grid
    fields:
      - {handle: actor, type: text}
      - {handle: bio, type: markdown}
```

```html
{{with .Entry.Group "address"}}
    <address>{{.Get "street"}}, {{.Get "city"}}</address>
{{end}}

<ul>
    {{range .Entry.Rows "cast"}}
        <li>{{.Get "actor"}}{{.HTML "bio"}}</li>
    {{end}}
</ul>
```

`.Group` gives nothing for a group with no values, so `with` skips it. A grid that is empty ranges zero times.

### Blocks

A replicator stores each block as its set's handle under `type` (and `enabled: false` for a set that an editor switched off, which stays in the file but never reaches the site). `.Blocks` returns the enabled blocks, so one template can handle each kind:

```html
{{range .Entry.Blocks "blocks"}}
    {{if eq .Type "text"}}
        <section class="text">{{.HTML "body"}}</section>
    {{else if eq .Type "image"}}
        <figure>{{with .Asset "photo"}}<img src="{{.URL}}" alt="">{{end}}</figure>
    {{end}}
{{end}}
```

### Rendering blocks through views

Go templates can't call a template by a computed name, so the `skriveriBlocks` view function does it: it renders each block with the application's view for its set, `blocks/<set handle>`, and joins the results in order. With this blueprint:

```yaml
# content/blueprints/page.yaml
title: Page
fields:
  - {handle: title, type: text, required: true}
  - handle: blocks
    type: replicator
    sets:
      - handle: text
        display: Text
        fields:
          - {handle: body, type: markdown}
      - handle: image
        display: Image
        fields:
          - {handle: photo, type: assets, config: {max_items: 1}}
          - {handle: caption, type: text}
```

write a view for each set, which receives the block as its data:

```html
<!-- resources/views/blocks/text.html -->
<section class="text">{{.HTML "body"}}</section>
```

```html
<!-- resources/views/blocks/image.html -->
<figure>
    {{with .Asset "photo"}}<img src="{{.URL}}" alt="">{{end}}
    {{with .Get "caption"}}<figcaption>{{.}}</figcaption>{{end}}
</figure>
```

and one line in the page's view:

```html
{{skriveriBlocks (.Entry.Blocks "blocks")}}
```

A block's view has everything a view has, such as `route`, `url`, `csrfField`, and `shared`, and the block as its data (`.Get`, `.HTML`, `.Type`, `.Index`, and the rest), plus `.Entry` and `.Owner` for the entry it is in: `{{.Entry.Title}}`. It can't see the page's own data (such as `.Collection`), because a view function receives none; pass what a block needs as the third argument.

`skriveriBlocks` takes the blocks (from `.Blocks` of an entry, a global set, a term, or any group, row, or block), then optionally the directory of views and a map of extra data:

```html
{{skriveriBlocks (.Entry.Blocks "blocks")}}
{{skriveriBlocks (.Entry.Blocks "sidebar") "sidebar"}}
{{skriveriBlocks (.Entry.Blocks "blocks") "landing/blocks" (dict "Compact" true)}}
```

The directory defaults to `blocks`; the second line uses `resources/views/sidebar/<set handle>.html`, so two replicators on a site can have different looks. The map arrives as `.Extra` in each block's view. A block inside a block renders the same way: call `skriveriBlocks` in the block's own view.

A block whose set has no view is a mistake you want to hear about in development and not on a published page:

- In the `local` environment the render fails, naming the file to create (`resources/views/blocks/signup.html`).
- Elsewhere the block renders nothing and the page keeps working. Skriveri logs a warning the first time, and `CMS.Problems` (which `skriveri:doctor`, the control panel, and the agents' problems tool show) lists the missing file.

### Markdown, caching, and safety

`.HTML "field"` on a nested field is cached like a top-level one: the rendered Markdown is kept in memory by entry, value path (`blocks.2.body`), and update time (see [Markdown and safety](#markdown-and-safety)), so a page of thirty text blocks renders each block's Markdown once, not on every request, and an updated entry renders afresh. Raw HTML in Markdown is left out unless you turned it on, and every other value is escaped, at any depth.

A group, a grid, and a replicator have no HTML of their own. `{{.Entry.HTML "address"}}` would otherwise print a Go map, so it is an error in the `local` environment ("use Group, Rows, or Blocks...") and, elsewhere, a logged warning that renders nothing. Calling `.Group` on a grid, or asking for a field the blueprint does not have, is treated the same way.

Content that does not match the blueprint, such as a hand-edited file with a number where a block should be, never fails a page: Skriveri logs a warning and leaves out what it cannot read. A block whose `type` the field does not have is left out too.

### Structured content in Inertia pages

`ShowPage` and `IndexPage` send nested values in `data`, with dates formatted as for top-level fields, and rendered Markdown in `html`. The sets that are switched off are left out of both, so they never reach a public page. `html` holds each nested markdown field that has a value under its path in the `data` that is sent:

```jsonc
{
  "data": {
    "title": "The show",
    "address": { "city": "Oslo", "note": "A **bold** note" },
    "blocks": [
      { "type": "text", "body": "First *block*" },
      { "type": "image", "photo": ["images/night.png"], "caption": "The Night Manager" }
    ]
  },
  "html": {
    "intro": "",                               // top-level markdown fields are always present
    "address.note": "<p>A <strong>bold</strong> note</p>\n",
    "blocks.0.body": "<p>First <em>block</em></p>\n"
  }
}
```

Because the disabled sets are left out, `blocks.1` is the second block that is sent, not the second one in the file. Read `html["blocks." + index + ".body"]` with the index from `data.blocks.map(...)`.

## Taxonomies

A taxonomy, such as `content/taxonomies/tags.yaml`, groups terms; an entry's `terms` field holds term slugs:

```yaml
# content/taxonomies/tags.yaml
title: Tags
route: /tags/{slug}
blueprint: tag        # optional: fields a term has besides its title
```

```yaml
# content/blueprints/blog.yaml
fields:
  - handle: tags
    type: terms
    config:
      taxonomy: tags
```

With `cms.Routes`, a taxonomy whose `route` has `{slug}` gets a term page rendering `<taxonomy>.show` (`resources/views/tags/show.html`), named `skriveri.site.taxonomies.<taxonomy>.show`, and, when the route is a fixed path followed by `/{slug}`, an index at that path (`/tags`) rendering `<taxonomy>.index`, named `skriveri.site.taxonomies.<taxonomy>.index`. Both answer `404` until you create the view. Mount them yourself for other names:

```go
route.Get("/tags", skriveri.TermIndex("tags", "tags.index"))
route.Get("/tags/{slug}", skriveri.ShowTerm("tags", "tags.show", skriveri.PerPage(10)))
```

`ShowTerm` renders its view with a `TermData`: `.Term`, `.Taxonomy` (`Handle`, `Title`, `Route`), `.Entries` (a page of the public entries that use the term, from every collection whose blueprint has a terms field of the taxonomy, the newest first), `.Paginator`, and `.Extra`. A term no public entry uses answers `404`, unless it has stored data (a title or fields saved in the panel), when its page renders empty. `PerPage`, `WithQuery` (applied to the entries, so `q.Collection = "blog"` keeps one collection's), `WithData`, `IncludeFuture`, and `WithoutHead` apply; the page's title is the term's title, and its description the term's `description`, `excerpt`, or `summary` field.

`TermIndex` renders a `TermIndexData`: `.Taxonomy`, `.Terms` (the terms public entries use, by title, each with its `Count`), and `.Extra`.

```html
{{/* resources/views/tags/show.html */}}
{{template "layout" .}}
{{define "content"}}
    <h1>{{.Term.Title}}</h1>
    {{.Term.Content}}
    <ul>
        {{range .Entries}}<li><a href="{{.URL}}">{{.Title}}</a></li>{{end}}
    </ul>
    {{template "pagination::links" .Paginator}}
{{end}}
```

```html
{{/* in blog/show.html */}}
{{range .Entry.Terms "tags"}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
```

| `SiteTerm` field or method | |
| --- | --- |
| `.Taxonomy`, `.Slug` | The taxonomy's handle and the term's slug. |
| `.Title` | The term's title, or its slug made readable (`laravel-go` is "Laravel Go"). |
| `.URL` | The term's page, from the taxonomy's route; empty without one. |
| `.Count` | How many public entries use it. The term pages, `skriveriTerms`, and `skriveriTerm` count; `.Entry.Terms` leaves it 0. |
| `.Data`, `.Get "handle"` | The values of the taxonomy blueprint's fields. |
| `.HTML "handle"`, `.Content` | A field as HTML, as on an entry. |

Only public entries count: published, and not dated in the future (with `IncludeFuture`, the future-dated too). Counting reads no entries: the database driver runs one grouped query per terms field.

For an Inertia frontend, `ShowTermPage` and `TermIndexPage` send the props `term` (`slug`, `title`, `url`, `count`, `data`, `html`), `taxonomy` (`handle`, `title`, `route`), `entries` and `pagination` (as `IndexPage` sends them), or `taxonomy` and `terms`.

## Forms

A form is drawn by one partial, from a form file (see [Forms](forms.md)):

```html
{{template "skriveri::form" (skriveriForm "contact")}}
```

`skriveriForm "contact"` returns a `*skriveri.SiteForm` for the form and for this request. An unknown handle fails the render, so a typo shows up in your tests. An empty handle (nil or `""`) returns nil, so `{{with}}` draws nothing.

To let an editor choose the form, give the blueprint a `form` field (see [Putting a form on a page](forms.md#putting-a-form-on-a-page)) and draw its value with the entry's or global set's `Form` method:

```html
{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}
{{with (skriveriGlobal "site").Form "contact_form"}}{{template "skriveri::form" .}}{{end}}
```

`Form` returns nil, so nothing is drawn and the page is no error page, when the field is empty, forms are turned off (`SKRIVERI_FORMS_ENABLED=false`), or the form it names was deleted. A deleted form is logged as a warning and reported by `skriveri:doctor`. A form the visitor may not use now (closed, full, or sign-in only) draws its message, as it does anywhere. The partial draws the fields, the visitor's earlier answers, and the errors, and posts to Skriveri's own route: you write no handler. Put the form on any page, as often as you like, even several forms on one.

The partial carries the CSRF token, a hidden `_form` input, and the honeypot, and loads `form.js` once per page. The script only adds things: it shows and hides fields by their conditions, gives ranking move buttons and rating stars, and moves focus to the error summary. Without it the form still works, and the server decides every condition.

### The submit route

`POST {SKRIVERI_FORMS_PATH}/{form}`, `/skriveri/forms/contact` by default, named `skriveri.forms.submit`. It is in the `web` group, so sessions and CSRF protection apply, and it is registered at start by `Register`, not by `cms.Routes`: a new form file needs no restart. `SKRIVERI_FORMS_ENABLED=false` removes it. It takes URL-encoded and multipart posts, and JSON (any other type answers `415`).

| Outcome | A browser | A client that sends `Accept: application/json` |
| --- | --- | --- |
| Accepted, or caught as spam | Redirects to the form's `redirect`, or back to the page the form was on, at the form's anchor `#skriveri-form-<handle>`, with the success message flashed | `201 {message}` |
| Invalid | Redirects back with the errors and what was typed | `422 {message, errors}` |
| Closed, full, or sign-in only | Redirects back with the form's message | `403 {message, code}` |
| No such form | `404` | `404`, code `form_not_found` |
| Not delivered (`store: false`) | `503` | `503`, code `form_delivery_failed` |

The page a visitor goes back to is the path of the `Referer`, when it names your own host; without one it is `/`. The route never redirects anywhere else.

What the redirect leaves in the session, which the partial reads:

- the success message under `skriveri.form.<handle>`,
- the errors in the error bag `skriveri-<handle>`, a field's under its handle and the form's own, such as a closed form's message, under `_form`,
- the visitor's input under `skriveri.form_input.<handle>`.

A file never comes back: a visitor chooses uploads again.

### Changing the markup

Every field type has a view, `skriveri::form.fields.<type>`, and the partial is `skriveri::form`. To change one, put a file of the same path under your application's `resources/views/vendor/skriveri/`:

```
resources/views/vendor/skriveri/form.html                 the whole form
resources/views/vendor/skriveri/form/fields/select.html   one field type
```

To draw a field type of your own (see [Extensions](extensions.md#forms)), the view is `resources/views/skriveri/form/fields/<type>.html`; a render that finds none fails and names that file.

The built-in markup uses `skriveri-form` classes (`skriveri-form__field`, `__label`, `__input`, `__error`, `__submit`, and the like) and no stylesheet, so style them in your own. To write the markup by hand, range over `.Sections` (each has `.Fields`) or `.Fields` in a template of your own, with the data below.

| `SiteForm` | |
| --- | --- |
| `.Handle`, `.Title`, `.ID` | The form's handle and title, and the `id` of its element. |
| `.Action`, `.SubmitLabel`, `.Multipart` | Where it posts, the button's text, and whether it needs `enctype="multipart/form-data"`. |
| `.Honeypot` | The honeypot input's name, or `""` for none. |
| `.Sections`, `.Fields` | The fields, in sections and all together. A `SiteFormField` has `.Handle`, `.Type`, `.Label`, `.Instructions`, `.Name`, `.ID`, `.Required`, `.Value` (what the visitor last typed), `.Error`, `.Options`, `.Config`, `.Fields` (a group's), `.Attrs` (the control's HTML attributes, escaped), and `.HTML`, which draws it. |
| `.Submitted`, `.Success` | Whether the visitor has just submitted it, and the message. |
| `.Restricted`, `.RestrictionMessage` | Whether it is closed, full, or sign-in only, and what to tell the visitor. |
| `.Errors`, `.Problems` | The form's own errors, and a summary of the fields' (`.Label`, `.Message`, `.Anchor`). |

A hand-written form posts the fields by their names, the `_token` (`{{csrfField}}`), `_form` set to `skriveri-<handle>`, and the honeypot input left empty and hidden from people.

### Inertia

`cms.FormProps(r, "contact")` returns the same data as JSON keys, with the success, errors, and old input of the last post, for an Inertia page. The page posts to `action` with the `_token` and the field names, and reads errors from the error bag `skriveri-<handle>`.

### Showing submissions

`skriveriSubmissions "form" 5` returns the form's newest submitted submissions, spam left out: at most that many (10 unless set, 100 at most).

```html
{{range skriveriSubmissions "guestbook" 20}}
    <p><strong>{{.Get "name"}}</strong> on {{date "January 2, 2006" .Date}}</p>
    <p>{{.Get "message"}}</p>
{{end}}
```

A `SiteSubmission` has `.ID`, `.Date`, `.Fields` (each with `.Handle`, `.Label`, `.Type`, `.Display`, and `.Value`), and `.Get "handle"`, a field's answer in words. This publishes what visitors typed, and it doesn't ask who may view submissions: show only fields you would print. An upload field's `.Value` is nil and its `.Display` names the files; neither links to them, as uploads are private.

## Live preview

While an editor works on an entry in the control panel, the panel can show the entry's real public page beside the form, with the values in the form instead of the saved ones. The page is rendered by your own route, handler, and views, so whatever your views do with the entry, the preview does. The panel sends the form's values to the server, which keeps them for 30 minutes under a token and gives back the entry's own address with `?skriveri_preview=<token>` added; the panel loads that address in an iframe. Nothing is saved: a preview writes no entry, records no revision, and creates no file. An agent can start one too (the [`preview_entry`](agents.md#previewing-a-change) tool) and so can `skriveri:entry:preview`, so a person can look at a proposed change before anything is stored.

A preview works for an entry in a collection that has a `route`, whose pattern gives the entry an address. It shows a draft, a scheduled entry, and an entry that has never been saved on its own page.

A preview holds an editor's unsaved values in the application's cache, for 30 minutes, at most 1 MiB of values (`skriveri.MaxPreviewBytes`; a larger one is refused with `preview_too_large`, which says the size and the limit), and at most 8 previews for one person at a time (`skriveri.MaxPreviewsPerOwner`; starting a ninth ends the oldest). When a process other than the web server starts a preview (`skriveri:entry:preview`, or `skriveri:mcp` over standard input and output), the cache must be one the web server shares, such as `CACHE_STORE=database` or `redis`; with the default `memory` store the command refuses with `preview_cache_not_shared` rather than print a link that would show the ordinary page. The architecture notes say what an operator should know about the cache holding unsaved content, and about pruning.

### Skriveri's own handlers need nothing

`Show`, `ShowPage`, `Index`, `IndexPage`, `ShowTerm`, `ShowTermPage`, `TermIndex`, and `TermIndexPage` show previews with no setup, whether you mount them by hand or with `cms.Routes`. A preview is shown only to someone who is signed in to the control panel and may save the entry; to everyone else the parameter means nothing, and the page is the one visitors see, with no error to say a preview exists. Previews need the control panel on (`SKRIVERI_CP_ENABLED`) and, outside the `local` environment, `Config.Authorize` set, since it is the panel's own gate that decides who sees one.

### Your own routes

A route whose handler is not Skriveri's, such as a home page that reads entries with the view functions, shows previews only when you add `skriveri.PreviewMiddleware{}` to it. Say the home page is an entry, and the site's front page is a route of your own that draws it with the posts beneath. Give the collection the route `/`, so the editor's preview loads the front page itself:

```yaml
# content/collections/home.yaml
title: Home
route: /
```

```go
// routes/web.go
route.View("/", "home", nil).Middleware(skriveri.PreviewMiddleware{})
```

```html
<!-- resources/views/home.html -->
{{with skriveriEntry "home" "home"}}
    <h1>{{.Title}}</h1>
    {{.Content}}
{{end}}
<ul>
    {{range skriveriEntries "blog" 3}}
        <li><a href="{{.URL}}">{{.Title}}</a></li>
    {{end}}
</ul>
```

The middleware reads the token once, when the request arrives, and every view function and `Published` call in that request then sees the previewed entry. Put it after the middleware that signs users in if you add it to a group, since a preview is shown only to a request that passes the panel's gate. A request that has no `skriveri_preview` parameter, or whose method is not `GET` or `HEAD`, goes through untouched.

**A route of your own cannot preview a draft, a scheduled entry, or an entry that has never been saved.** It finds entries with `skriveriEntry`, `skriveriEntries`, and `Published`, which return only public entries and keep the stored list's members and order, so it shows a preview only for an entry whose stored version is already public. For a draft, a scheduled entry, or a new one, the page is exactly what visitors see: the preview is not in it, and the response is not marked as a preview (no `X-Skriveri-Preview`, no `no-store`, no `frame-ancestors`), because nothing in it came from a preview. That is by design: a list that gained a draft would show an editor a page no visitor could ever see. For an entry like that, point the collection's `route` at a page that `Show` serves (Skriveri's own handler shows any previewed entry on its own page), using `WithData` for what the page needs besides the entry.

### What a preview changes

The previewed entry takes the place of its stored version wherever the site would have shown that: its own page, an index, a related entry on another page, a term page, a view function's list, and the entries of a global set. It is swapped in place. So a preview does not change:

- **Which entries a list has, or their order.** A list keeps the order and members it has in storage: a new entry appears only on its own page, a draft is not added to an index, and an entry whose date or terms the editor changed stays where it was and under the terms it has. A published entry that the preview marks as a draft still shows in lists, with its previewed values.
- **Other drafts and scheduled entries.** They stay hidden, preview or no preview.
- **The entry's old address.** If the editor changes the slug, the old address stops showing the preview and the new one shows it.

### The response, and your caches, CDN, and headers

A response that shows a preview carries these headers, so that it is neither kept nor indexed, and your own pages can frame it:

| Header | Value | Means |
| --- | --- | --- |
| `Cache-Control` | `no-store` | Replaces any value your handler set. No cache keeps the response. |
| `X-Robots-Tag` | `noindex, nofollow` | A search engine that reaches the address does not index it. |
| `X-Skriveri-Preview` | `1` | Marks the response, for tests and tools. Nothing is added to the page's markup. |
| `Content-Security-Policy` | `frame-ancestors 'self'` | Added beside any policy your application sends, unless your application forbids framing (see [below](#frame-ancestors)). A browser applies every policy it is sent, so a stricter one of yours still wins. |
| `X-Frame-Options` | your own, unchanged | Never removed or replaced. |
| `X-Skriveri-Preview-Frame` | `blocked` | Only when your application forbids framing: the split view will be blank. See [below](#frame-ancestors). |

Only a response the preview changed is marked: a request that carries a token for another entry, or for an entry the page doesn't show (such as a draft on a route of your own), is answered and marked as for a visitor.

<a name="frame-ancestors"></a>
#### Framing

The split view needs the panel to frame the page, from the same origin. A preview never loosens what your application says about framing, and never removes a header it set:

| Your application sends | The preview response has |
| --- | --- |
| nothing about framing | `Content-Security-Policy: frame-ancestors 'self'`: the panel's origin may frame it, and no one else. |
| `X-Frame-Options: SAMEORIGIN` | `SAMEORIGIN` unchanged, and the `frame-ancestors 'self'` policy added (it says the same). |
| a `Content-Security-Policy` without `frame-ancestors` | your policy unchanged, and a second policy with `frame-ancestors 'self'` added. |
| a `Content-Security-Policy` with `frame-ancestors` for other origins | your policy unchanged, and `frame-ancestors 'self'` added. Both apply, so a page is framed only by an origin that both allow: if your list does not include the site's own origin, the split view is blank. |
| `X-Frame-Options: DENY`, or a policy with `frame-ancestors 'none'` | **unchanged, with nothing added**, and `X-Skriveri-Preview-Frame: blocked`. Browsers that understand `frame-ancestors` ignore `X-Frame-Options`, so adding the policy to a page that says `DENY` would quietly undo it; your application said it on purpose, so the preview obeys. |

Skriveri marks the response inside your handler's middleware, so it sees the headers your handler and the middleware inside it set, and not those a middleware outside it adds afterwards (a group's security-headers middleware, a reverse proxy). Laravel's own `SecurityHeaders` adds `X-Frame-Options: SAMEORIGIN` to a response that has none, which agrees with the preview. A middleware of yours that sets `X-Frame-Options: DENY` unconditionally on the way out, after the preview is marked, is not seen: a browser then obeys `frame-ancestors 'self'` and ignores the `DENY`, so the page can be framed by its own origin. To forbid framing for previews too, send `Content-Security-Policy: frame-ancestors 'none'` from that middleware as well, or instead: a browser applies every policy it is sent, so `'none'` and Skriveri's `'self'` together allow no one.

Nobody but a person signed in to the control panel who may save the entry ever gets a previewed response, so allowing the site's own origin to frame it is no step for anyone else. **If your application forbids framing everywhere, the split view is blank for it.** To use the split view, let your own pages frame themselves: send `X-Frame-Options: SAMEORIGIN` or `frame-ancestors 'self'` instead of `DENY` or `'none'`, at least when the request carries `skriveri_preview` (`skriveri.PreviewParameter`). The control panel can't read an iframe's headers, so it can't tell the editor why the frame is blank by itself; [the contract](control-panel-contract.md#when-the-page-cannot-be-framed) describes how the panel finds out (a same-origin `HEAD` request reads `X-Skriveri-Preview-Frame`) and offers "open in a new tab", which always works for the signed-in editor, since the page opened on its own is not framed.

What this asks of you:

- **A page cache or CDN in front of the site** must not serve or store a request whose query has `skriveri_preview`: bypass it on that parameter (`skriveri.PreviewParameter`), and don't strip or ignore query strings for it, or the editor sees the stored page. The `no-store` header keeps the preview itself out of any cache that honours it.
- **A page cache of your own** (cached rendered pages in your application) must skip requests with the parameter, both when it looks a page up and when it saves one; otherwise a preview shows stale content, or visitors see a preview.
- **The panel and the site must share an origin** for the split view. The iframe sends the panel's session cookie, which is how the request passes the panel's gate, and `frame-ancestors 'self'` lets only the site's own origin frame the page. A site whose public pages are on another origin than the control panel can't be previewed beside the form. Opening the preview's address in a new tab still works on the same origin, for the editor who is signed in there.
- **A header policy of your own** must allow `'self'` to frame the page, as [above](#frame-ancestors).

## Extensions

An extension can change where content is and what its pages carry (see [Extensions](extensions.md#the-public-site)): `cms.Routes` can register the routes once per site, an entry's `.URL` and `cms.EntryURL` can carry a prefix or host, and `Show` and `ShowPage` can add to a page's head or props. Without one, everything on this page is exactly as described. Skriveri Pro's several sites use this for per-site routes, `hreflang` links, and a language switcher; its docs describe the routes and view functions it adds.

## Inertia pages

If your site is an Inertia frontend, use `ShowPage` and `IndexPage`, which take a page component instead of a view. They take the same options; your web middleware needs `inertia.Middleware`.

```go
route.Get("/blog", skriveri.IndexPage("blog", "Blog/Index"))
route.Get("/blog/{slug}", skriveri.ShowPage("blog", "Blog/Show"))
```

`ShowPage` sends the props `entry` and `collection`; `IndexPage` sends `entries`, `collection`, and `pagination`. Props from `WithData` are added, but can't replace these.

```jsonc
// entry, and each item of entries
{
  "id": "01HZY3N7Q8V9W0X1Y2Z3A4B5C6",
  "collection": "blog",
  "slug": "hello-world",
  "url": "/blog/hello-world",          // null when the collection has no route
  "title": "Hello world",
  "status": "published",
  "date": "2024-05-01T12:00:00Z",      // or null
  "updated_at": "2024-05-02T08:30:00Z",
  "data": { "title": "Hello world", "content": "Some *Markdown*", "views": 3 },
  "html": { "content": "<p>Some <em>Markdown</em></p>\n" }   // every markdown field of the blueprint, "" when empty
}

// collection
{ "handle": "blog", "title": "Blog", "dated": true, "route": "/blog/{slug}", "blueprint": "blog" }

// pagination: the framework's paginator JSON without its data
{
  "current_page": 2, "last_page": 3, "per_page": 20, "total": 45, "from": 21, "to": 40,
  "path": "...", "first_page_url": "...", "last_page_url": "...",
  "prev_page_url": "...", "next_page_url": "...", "links": [ ... ]
}
```

`data` holds dates as `YYYY-MM-DD` (or RFC 3339 for a date field with `time`), as the control panel reads them; a group, grid, or replicator's values are nested in it, without the sets that are switched off, and `html` also holds the nested markdown fields by path (`"blocks.0.body"`; see [Structured content in Inertia pages](#structured-content-in-inertia-pages)). Render `html` with `dangerouslySetInnerHTML`; it is safe by default, as the next section explains.

## Markdown and safety

Markdown fields render with [goldmark](https://github.com/yuin/goldmark) and GitHub Flavored Markdown (tables, strikethrough, autolinks, task lists).

Content may be written by agents or by editors you don't fully trust, so **raw HTML in Markdown is not rendered**: it is replaced by an HTML comment, and links with dangerous schemes such as `javascript:` are dropped. If everyone who writes content is trusted and you want raw HTML, turn it on:

```ini
SKRIVERI_MARKDOWN_UNSAFE_HTML=true
```

or in code, `cfg.UnsafeMarkdownHTML = true`. With it on, anyone who can edit an entry can put script on your site.

Rendered HTML is cached in memory per entry, field (or value path, for a field inside a group, grid, or replicator), update time, and the SHA-256 digest of the Markdown (the last 1,024 values, at most 32 MiB), so pages don't render the same Markdown on every request; an updated entry renders afresh, and a render is only ever reused for the very same text. A request showing a live preview renders its Markdown without reading or filling the cache.

## Testing your site

Test your pages with `laraveltest`, against the content in your repository or a copy of it. A few settings make the results predictable:

- Run the tests in the `testing` environment (`APP_ENV=testing`). In production Laravel answers only requests for the host in your `APP_URL` and its subdomains, and the test client's requests would get a `400`; if a test does run as production, set `APP_URL` to the host the client uses.
- Set `APP_NAME`: titles are rendered with it (`Hello world · Acme`), so assertions on a title depend on it.
- Use `client.TravelTo` to test scheduled entries: the site reads the time from the application's clock.

The example application's `tests/tests.go` builds the application this way for every test.
