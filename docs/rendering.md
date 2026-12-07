# Rendering your site

Skriveri doesn't take over your application's routes. You declare the pages that show content in `routes/web.go`, with handlers Skriveri provides, and render them with your own views (or your own Inertia pages).

## What the public site shows

Every helper on this page shows only **public** entries:

- the entry is published (or has no status), and
- its date, if it has one, is not in the future. A dated entry with a future date is *scheduled*: it appears by itself once its date passes, with no change to the entry. The time comes from the application's clock, so `client.TravelTo` moves it in tests.

Drafts are never shown, whatever options you pass. To show scheduled entries too (for a preview site, say), pass `skriveri.IncludeFuture()`.

The same rule is in the service layer as `(*CMS).Published(ctx, query)` and `(*CMS).PublishedBySlug(ctx, collection, slug)`, for handlers of your own.

## Routes

```go
// routes/web.go
route.Get("/blog", skriveri.Index("blog", "blog.index"))
route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show"))
```

- `Show(collection, view, options...)` renders `view` with the entry whose slug the route's `{slug}` names. A missing slug, a draft, or a scheduled entry answers `404`. If the route also has `{id}`, `{year}`, `{month}`, or `{day}`, they must match the entry. It sets the page's title to the entry's title and, when the entry has a `description`, `excerpt`, or `summary` field, its description (see [Head metadata](#head-metadata)).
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

## Sites

With several sites in `content/sites.yaml` (see [multi-site.md](multi-site.md)), `cms.Routes` registers each collection and taxonomy once per site it is in, under the site's path prefix or for its host. Register routes of your own once per site with `cms.SiteRoutes`:

```go
cms.SiteRoutes(route, func(route *routing.Router, site *content.Site) {
	route.View("/", "home", nil).Name("home")
	route.Get("/blog", skriveri.Index("blog", "blog.index")).Name("blog.index")
	route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show")).Name("blog.show")
})
```

The callback runs once per site, in the order `sites.yaml` lists them. Its router adds the site's prefix (`/no/blog/{slug}`) or host, and runs each request in that site. Route names outside the default site begin with the site's handle (`no.blog.show`). With one site at `/`, it runs once with `route` itself, so the routes are exactly as without `SiteRoutes`.

In a site's routes, the handlers and view functions read that site's content: `Show` finds the slug in the site, `Index` and `skriveriEntries` list its entries, `skriveriGlobal` reads its global values, and term pages count its entries. An entry with no public version in the site answers 404.

| In a view | Gives |
| --- | --- |
| `{{skriveriLang}}` | The site's locale, for `<html lang>`. |
| `{{skriveriSite}}` | The current `*content.Site`: `.Handle`, `.Title`, `.Locale`, `.Language()`, `.URL`. |
| `{{range skriveriSites}}` | Each site's home page: `.Site`, `.Title`, `.Locale`, `.Language`, `.URL`, `.Current`. |
| `{{range .Entry.Localizations}}` | The entry's versions the site shows (published, not in the future, in a routed site), in the same shape, the entry's own with `.Current`. Empty when no other site has one. |
| `{{.Entry.Site}}` | The handle of the entry's site. |

`Show` adds to the page's head an alternate link per version (`<link rel="alternate" hreflang="nb-NO" href="https://…/no/blog/hello">`), one with `hreflang="x-default"` for the default site's, and `og:locale`, with absolute URLs; `WithoutHead` leaves them out. `ShowPage` sends the versions as the prop `localizations`. `.URL` and `cms.EntryURL` include the site's prefix or host.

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

`data` holds dates as `YYYY-MM-DD` (or RFC 3339 for a date field with `time`), as the control panel reads them. Render `html` with `dangerouslySetInnerHTML`; it is safe by default, as the next section explains.

## Markdown and safety

Markdown fields render with [goldmark](https://github.com/yuin/goldmark) and GitHub Flavored Markdown (tables, strikethrough, autolinks, task lists).

Content may be written by agents or by editors you don't fully trust, so **raw HTML in Markdown is not rendered**: it is replaced by an HTML comment, and links with dangerous schemes such as `javascript:` are dropped. If everyone who writes content is trusted and you want raw HTML, turn it on:

```ini
SKRIVERI_MARKDOWN_UNSAFE_HTML=true
```

or in code, `cfg.UnsafeMarkdownHTML = true`. With it on, anyone who can edit an entry can put script on your site.

Rendered HTML is cached in memory per entry, field, and update time (the last 1,024 values), so pages don't render the same Markdown on every request; an updated entry renders afresh.

## Testing your site

Test your pages with `laraveltest`, against the content in your repository or a copy of it. A few settings make the results predictable:

- Run the tests in the `testing` environment (`APP_ENV=testing`). In production Laravel answers only requests for the host in your `APP_URL` and its subdomains, and the test client's requests would get a `400`; if a test does run as production, set `APP_URL` to the host the client uses.
- Set `APP_NAME`: titles are rendered with it (`Hello world · Acme`), so assertions on a title depend on it.
- Use `client.TravelTo` to test scheduled entries: the site reads the time from the application's clock.

The example application's `tests/tests.go` builds the application this way for every test.
