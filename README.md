# Skriveri

A content management system for [Laravel Go](https://laravel.com/go) applications: flat-file or database content, blueprints with structured fields (groups, grids, and blocks), a control panel with asset uploads and a live preview of unsaved changes, forms with submissions, public rendering helpers, and an MCP server for AI agents, installed as one package.

> **Skriveri 1.0.0-rc.3 is a release candidate.** [Practice the editor workflow](docs/editor-handbook.md), [review the outstanding accessibility and usability checks](docs/coverage.md#editor-workflow-evidence) or [report a problem](https://github.com/CaskStack/skriveri/issues). [Report security concerns privately](SECURITY.md). [Evaluate RC.3](docs/rc3.md) on a copy before upgrading. Laravel Go is also in beta, so Skriveri pins a specific framework version.

Skriveri is not affiliated with or endorsed by Laravel.

- [Working roadmap to v1.0](docs/plans/roadmap.md)
- [Compatibility and stability](docs/compatibility.md)
- [Documentation by task](docs/README.md)
- [Choose a starter kit and publish a page](docs/starter-kits.md)
- [Install](#install)
- [Quick start](#quick-start)
- [Settings](#settings)
- [Who can use the control panel](#who-can-use-the-control-panel)
- [Extensions](#extensions)
- [Content files](#content-files)
- [Blueprint editor and fieldsets](docs/structure.md)
- [Structured content](#structured-content)
- [Visual Markdown editing](docs/visual-editing.md)
- [Live preview](#live-preview)
- [Navigation](#navigation)
- [Page trees](#page-trees)
- [Taxonomies](#taxonomies)
- [Global sets](#global-sets)
- [Revisions](#revisions)
- [Working copies and scheduling](docs/working-copies.md)
- [Storage drivers](#storage-drivers)
- [Content API](docs/content-api.md)
- [Static caching](docs/static-caching.md)
- [Git integration](docs/git-integration.md)
- [Full-text search](docs/full-text-search.md)
- [Assets](#assets)
- [Forms](#forms)
- [Console commands](#console-commands)
- [Rendering your site](#rendering-your-site)
- [Agents](#agents)
- [Using content from Go](#using-content-from-go)
- [Developing](#developing)

## Install

Skriveri needs Go 1.27.1 or later and a Laravel Go application. `database/sql` in Go 1.27.0 can hang forever once a query's rows have closed, which the database driver can run into, so `go.mod` declares `go 1.27.1` and the Go command refuses to build Skriveri with 1.27.0 (`go.mod` also carries `toolchain go1.27.5`, so a Go that fetches toolchains builds Skriveri's own module with that one).

```bash
go get github.com/caskstack/skriveri@v1.0.0-rc.3
```

List the package in `bootstrap/app.go`:

```go
import "github.com/caskstack/skriveri"

func Options() laravel.Options {
    return laravel.Options{
        Packages: []laravel.Package{skriveri.New()},
        // ...
    }
}
```

Run `go mod tidy` **after** adding the import so Go keeps the dependency and records the required checksums. For a complete example with sign-in and views, follow the [starter walkthrough](starter/README.md#install-and-run).

## Quick start

Run these from your application's directory: Skriveri finds its content in `content/` there.

1. Make a collection. This writes `content/collections/blog.yaml` and a starter blueprint, `content/blueprints/blog.yaml`, with a required `title` and a Markdown `content` field:

   ```bash
   laravel skriveri:make:collection blog --dated --route '/blog/{slug}'
   ```

   `--route` is the pattern of the collection's entry URLs. Skriveri fills it in to give each entry its URL (`{{.URL}}` in a view, such as `/blog/hello-world`), and `cms.Routes` mounts it for you if you use it. Without a route, entries have no URL, and links to them are empty. You can add or change `route:` in `content/collections/blog.yaml` later.

2. Start your application with `APP_ENV=local` (`laravel serve`) and open `/cp`. Write a post and publish it.

3. Show it on your site. Add routes in `routes/web.go` (import `github.com/caskstack/skriveri`), and two views:

   ```go
   route.Get("/blog", skriveri.Index("blog", "blog.index"))
   route.Get("/blog/{slug}", skriveri.Show("blog", "blog.show"))
   ```

   ```html
   <!-- resources/views/blog/index.html -->
   <h1>{{.Collection.Title}}</h1>
   <ul>
       {{range .Entries}}<li><a href="{{.URL}}">{{.Title}}</a></li>{{end}}
   </ul>
   ```

   ```html
   <!-- resources/views/blog/show.html -->
   <h1>{{.Entry.Title}}</h1>
   {{.Entry.Content}}
   ```

   Open `/blog` (`laravel dev` rebuilds the application when you save `routes/web.go`; with `laravel serve`, restart it): each title links to its post. These views are bare HTML to keep the example short; [docs/rendering.md](docs/rendering.md) shows them inside a layout, and covers pagination and mounting every routed collection at once.

## Settings

| Variable | Default | What it does |
| --- | --- | --- |
| `SKRIVERI_CP_ENABLED` | `true` | Turns the control panel's routes on or off. Live previews are shown only to people who may use the panel, so they go off with it. |
| `SKRIVERI_CP_PATH` | `/cp` | The path the control panel answers at. |
| `SKRIVERI_DRIVER` | `flatfile` | Where entries are stored: `flatfile` (Markdown files) or `database` (your application's database). See [Storage drivers](#storage-drivers). |
| `SKRIVERI_DB_CONNECTION` | (none) | With the database driver, the named database connection (one of `config.Database.Connections`) to store entries in, instead of the default database. |
| `SKRIVERI_CONTENT_PATH` | `content` | The directory that holds collections and blueprints, and with the flat-file driver the entries too. A relative path is resolved against your application's base path (the directory with `go.mod` while you develop, or `APP_BASE_PATH`). |
| `SKRIVERI_REDIRECTS_ENABLED` | `false` | Validate the [redirects global](docs/redirects-seo.md) and apply exact local redirects on CMS.Routes. |
| `SKRIVERI_STATIC_CACHE_SECONDS` | `0` | [Cache public HTML](docs/static-caching.md) from CMS.Routes for anonymous visitors. Enable only for shared pages. Each process keeps its own cache. |
| `SKRIVERI_GIT_ENABLED` | `false` | Record local [Git commits](docs/git-integration.md) with the editor as author. Requires the built-in flat-file store and a writable checkout. |
| `SKRIVERI_WATCH` | `true` | Watches the content directory, so files changed outside the application (a `git pull`, an editor, an agent) show up without a restart. Turn it off in tests. |
| `SKRIVERI_MARKDOWN_UNSAFE_HTML` | `false` | Lets raw HTML in Markdown fields through to your public pages. Turn it on only when everyone who writes content is trusted. |
| `SKRIVERI_REVISIONS_PATH` | `storage/skriveri/revisions` | With the flat-file driver, the directory that keeps revisions (the history of entries and global sets that have them on), outside the content directory. See [Revisions](#revisions). |
| `SKRIVERI_ASSETS_DISK` | `public` | The storage disk (one of `config.Filesystems.Disks`) that holds uploaded assets. It must give public URLs. See [Assets](#assets). |
| `SKRIVERI_ASSETS_PATH` | `assets` | The directory on that disk that is the assets root; asset paths such as `images/cover.jpg` are relative to it. |
| `SKRIVERI_ASSET_MAX_SIZE` | `16777216` (16 MiB) | The most bytes one uploaded file may have. The upload route's request limit follows from it. |
| `SKRIVERI_FORMS_ENABLED` | `true` | Turns the route that takes form submissions on or off. See [Forms](#forms). |
| `SKRIVERI_FORMS_PATH` | `/skriveri/forms` | The path the submit route is below: a form posts to `/skriveri/forms/{form}`. |
| `SKRIVERI_FORMS_RATE_LIMIT` | `10` | Submissions a client may post a minute, to all forms; `0` turns the limit off. |
| `SKRIVERI_SUBMISSIONS_PATH` | `storage/skriveri/submissions` | With the flat-file driver, the directory that keeps form submissions, outside the content directory. |
| `SKRIVERI_MCP_ENABLED` | `false` | Turns the MCP server's HTTP route on. The `skriveri:mcp` command works either way. |
| `SKRIVERI_MCP_PATH` | `/skriveri/mcp` | The path the MCP server's HTTP route answers at. |
| `SKRIVERI_MCP_TOKEN` | (none) | The bearer token every MCP HTTP request must send. Required, at least 32 characters, when the route is on. |
| `SKRIVERI_MCP_READONLY` | `false` | Leaves out the MCP tools that change content. |
| `SKRIVERI_MCP_RATE_LIMIT` | `300` | Requests a client may make to the MCP HTTP route per minute; `0` turns the limit off. |

Each has a field in `skriveri.Config`. To set a value in code, pass a function to `skriveri.New`:

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.ControlPanelPath = "/admin"
})
```

Ten settings exist only in code:

- `Authorize` decides who may use the control panel (see below).
- `User` describes the signed-in user to Skriveri: their ID, name, and email, which the panel shows and revisions record (see below).
- `Store` supplies a content store of your own (any `storage.Store`) instead of the one `SKRIVERI_DRIVER` chooses. Skriveri uses it as given and never closes it.
- `FieldTypes` adds field types (`content.FieldType` values) to the built-in ones. A type with a built-in type's name replaces it.
- `AssetExtensions` lists the file extensions that may be uploaded (default `content.DefaultAssetExtensions`; see [Assets](#assets)).
- `Revisions` supplies a revision store of your own (any `storage.RevisionRepository`) instead of the one the driver chooses.
- `Submissions` does the same for form submissions (any `storage.SubmissionRepository`).
- `FormFieldTypes`, `FormConnectors`, and `FormExporters` add form field types, places to send submissions, and export formats (see [Extensions](docs/extensions.md#forms)).

Forms have more settings (spam retention, uploads, CSV export); they are in [docs/forms.md](docs/forms.md#settings).

Skriveri checks its settings when your application starts: an unknown driver, a database connection your application doesn't define, an empty content path, a content path that is a file, an invalid field type, an empty assets disk, an invalid assets path or maximum size, or an MCP route without a long enough token stops the application with an error that says what to set. It opens the content directory, and the database, the first time something reads content, not at startup.

## Who can use the control panel

Out of the box, the control panel is open to everyone in the `local` environment and closed to everyone in every other environment, so a deploy that forgets to configure access answers `403 Forbidden` rather than opening the panel.

To decide who may use it, set `Authorize`. Skriveri then sends guests to sign in first, through your application's route named `login` (as `auth.Authenticate` does; without that route they get a `401`), and lets a signed-in user in only when `Authorize` returns true. Anyone else gets a `403`. It needs the `auth.Session` middleware in your `web` group, which new applications have:

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.Authorize = func(r *web.Request) (bool, error) {
        return r.User[models.User]().IsAdmin, nil
    }
})
```

`Authorize` replaces the default in every environment, `local` included. An error it returns fails the request as a server error. The panel's assets under `/vendor/skriveri/` are public static files and are served to anyone.

To show who is signed in, and to record who made each change in the history, set `User`:

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.User = func(r *web.Request) (skriveri.User, error) {
        u := r.User[models.User]()
        return skriveri.User{ID: strconv.FormatUint(uint64(u.ID), 10), Name: u.Name, Email: u.Email}, nil
    }
})
```

Everyone `Authorize` lets in may do everything. To decide what each may do, install an extension that authorizes calls, such as Skriveri Pro's roles (see [Extensions](#extensions)).

## Extensions

An extension changes what Skriveri does from the inside: who may do what, which part of the content a call works in, and what the panel, the console, the MCP server, and the public site show. It implements hooks of the service layer, so a rule it adds holds for the panel, the console, agents, and your own code alike. `cms.Extend(ext)` installs one. See [docs/extensions.md](docs/extensions.md) for the hooks and a worked example.

[Skriveri Pro](docs/extensions.md#skriveri-pro), a commercial module, is built on the same hooks. It adds roles and permissions (`roles.yaml`, per collection, taxonomy, global set, and asset action, with a role for agents), and several sites, such as languages, in one installation (`sites.yaml`, linked translations, per-site routes with `hreflang` links, and a site switcher in the panel).

## Content files

Collections and blueprints are always YAML files under the content directory, whichever driver stores the entries, so your content model lives in Git. With the flat-file driver, entries are files there too:

```text
content/
├── blueprints/
│   └── blog.yaml          the fields a blog entry has
└── collections/
    ├── blog.yaml          the blog collection's settings
    └── blog/
        └── hello-world.md one entry per file; the file name is the slug
```

A collection names its blueprint (its own handle unless set), and may be dated, have a URL pattern, and a default sort:

```yaml
# content/collections/blog.yaml
title: Blog
route: /blog/{slug}
dated: true
```

A blueprint lists the fields in order. The built-in field types are `text`, `textarea`, `markdown`, `email`, `toggle`, `select`, `date`, `integer`, `slug`, `entries` (links to other entries), `assets` (file paths), `terms` (tags; see [Taxonomies](#taxonomies)), `form` (the form a page shows; see [Putting a form on a page](docs/forms.md#putting-a-form-on-a-page)), and three that hold other fields, `group`, `grid`, and `replicator` (see [Structured content](#structured-content)):

```yaml
# content/blueprints/blog.yaml
title: Blog post
fields:
  - handle: title
    type: text
    display: Title
    required: true
    config:
      max_length: 120
  - handle: category
    type: select
    config:
      options: [news, tips]
  - handle: content
    type: markdown
```

An entry is Markdown with YAML front matter. The `content` field is the file's body. Skriveri writes the keys in a fixed order, so saves make clean diffs, and a file you write without an `id` or timestamps gets them added on load. Adding them rewrites the front matter in that fixed order, so comments in it are dropped; a save that changes nothing leaves a file exactly as it is:

```markdown
---
id: 01HZY3N7Q8V9W0X1Y2Z3A4B5C6
status: published
date: 2024-05-01
created_at: 2024-05-01T09:12:00Z
updated_at: 2024-05-02T16:40:00Z
title: Hello, world
category: news
---

The first post.
```

Run `skriveri:doctor` to list content problems, and what to fix in each: files Skriveri could not read, which are skipped and not on your site (`unreadable`), files it read that have values their blueprint doesn't allow, which are still shown (`invalid`), and a content directory it can't find (`missing`), which usually means the application was started from another directory. The control panel's dashboard lists the same problems.

Skriveri never creates the content directory just by looking for it: a missing directory is empty content, and the first collection, blueprint, or entry you save creates it.

## Structured content

A `group` holds a set of fields (an address), a `grid` a list of rows that have the same fields (a cast), and a `replicator` a list of blocks, each one of several kinds you define, so editors compose a page from text, images, and quotes. Their fields can be of any type, to four levels deep. List the fields under `fields`, or the kinds of block under `sets`:

```yaml
# in content/blueprints/page.yaml
  - handle: address
    type: group
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text, required: true}
  - handle: blocks
    type: replicator
    sets:
      - handle: text
        fields:
          - {handle: body, type: markdown}
      - handle: image
        fields:
          - {handle: photo, type: assets, config: {max_items: 1}}
          - {handle: caption, type: text}
```

An entry holds the values as plain YAML, a block's kind under `type`:

```yaml
address:
  street: 123 Main Street
  city: Oslo
blocks:
  - type: text
    body: Let's talk about the show.
  - type: image
    photo:
      - night-manager.jpg
    caption: The Night Manager
```

A page draws all its blocks with one line, and each block with the view named for its kind, here `resources/views/blocks/text.html` and `resources/views/blocks/image.html`:

```html
{{skriveriBlocks (.Entry.Blocks "blocks")}}
```

A block with `enabled: false` stays in the file and never reaches the site. Text between blocks is a `markdown` block: there is no rich-text editor. Both drivers store structured values the same way, and Skriveri writes their keys in blueprint order, so diffs stay small. Terms, assets, and forms inside them are found when you rename a term or look for an asset's uses. A query cannot filter or sort on a value inside them, though the search of an entry list (the panel's, `skriveri:entries --search`, and the agents' `list_entries`) finds text inside them, hidden blocks included. A list holds at most 500 rows or blocks, and a revision's diff compares them by content, so removing one block of ten shows one removed block, and a block that only moved shows as moved. A block whose type a developer removed from the blueprint is kept as it is, shown read-only in the panel and never on the site, until an editor removes it; `skriveri:doctor` lists it as a warning. An agent can change one value inside a structured field, such as one caption, with `patch_entry` (or `skriveri:entry:patch`) instead of sending the whole field back. The JSON Schema agents read describes every level, and validation errors name the failing value, such as `blocks.2.caption`. In the control panel, an editor adds, moves, duplicates, collapses, and switches off blocks, and copies a block or a grid row to paste it into another entry (the browser keeps one copied item, and which blocks were collapsed, between pages). See [docs/rendering.md](docs/rendering.md#structured-content) for the template methods, [docs/agents.md](docs/agents.md#structured-content) for agents, and [docs/architecture.md](docs/architecture.md#structured-content) for the model and its limits.

## Live preview

An editor can see an entry's real public page, with the values in the form instead of the saved ones, before saving. In the control panel, the entry editor has a **Preview** button for entries in a collection that has a `route`: on a wide screen the page splits, form on the left and your own page on the right, and it follows the form as the editor types (a short moment after the last change); on a narrow one it covers the form. The toolbar shows the page at phone, tablet, and full width, reloads it, and opens it in a new tab. Nothing is saved: a preview records no revision, writes no file, and is never shown to visitors.

The page is rendered by your own route, handler, and views, so whatever they do with an entry, the preview does, blocks included. Skriveri's own handlers (`Show`, `ShowPage`, `Index`, `IndexPage`, and the term pages) show previews with no setup. A route of your own, such as a home page that reads entries with the view functions, adds one middleware:

```go
route.View("/", "home", nil).Middleware(skriveri.PreviewMiddleware{})
```

A preview is shown only to someone signed in to the control panel who may save the entry; to everyone else the page is the one visitors see. A previewed response says so in its headers (`Cache-Control: no-store`, `X-Robots-Tag: noindex, nofollow`, `X-Skriveri-Preview: 1`, and `frame-ancestors 'self'` unless your application forbids framing with `DENY` or `'none'`, which it keeps, leaving the split view blank), which your caches, CDN, and security headers need to allow for, and the panel and the site must share an origin. A preview lives 30 minutes in the application's cache, at most 1 MiB of values and 8 previews for one person (set `CACHE_STORE=database` or `redis` when more than one process serves the site, and for previews started by a command or a standard-input agent, which refuse otherwise), and lists keep the order and members they have in storage. Agents can start one with the `preview_entry` tool and `skriveri:entry:preview`, to show a person a proposed change before saving it. [docs/rendering.md](docs/rendering.md#live-preview) has the details for site developers, [docs/agents.md](docs/agents.md#previewing-a-change) for agents, and [docs/architecture.md](docs/architecture.md#live-preview) for how it works and its limits.

## Navigation

Editors can arrange nested menus of entry references and URLs in the panel, with the console or through MCP. Use `{{range skriveriNavigation "main"}}<a href="{{.URL}}">{{.Label}}</a>{{end}}` for the top level. See [navigation menus](docs/navigation.md) for nested rendering, item metadata and permissions.

## Page trees

Add `tree: true` to a collection with a route such as `/docs/{slug}`. Choose **Page tree** in the collection to arrange pages. A child named `install` under `guide` now lives at `/docs/guide/install`. Existing collections remain flat by default.

Use `{{range .Entry.Breadcrumbs}}` for the path to a page and `{{range skriveriPageTree "docs"}}` for an ordered sidebar. See [page trees](docs/page-trees.md) before enabling nested routes on a live site.

## Taxonomies

A taxonomy groups entries by terms, such as tags. Define one with `skriveri:make:taxonomy tags --route=/tags/{slug}`, which writes a YAML file, and give a blueprint a `terms` field:

```yaml
# content/taxonomies/tags.yaml
title: Tags
route: /tags/{slug}
blueprint: tag      # optional: fields for each term, such as a description
```

```yaml
# in content/blueprints/blog.yaml
  - handle: tags
    type: terms
    config:
      taxonomy: tags
      max_items: 5
```

An entry stores the terms' slugs, `tags: [laravel-go, cms]`, and typing a new one creates it: in the panel's tag field, which suggests existing terms as you type, from the console, or through the MCP server. A term needs no file until it has a title or fields of its own; then it is `content/taxonomies/tags/{slug}.md` (or a row of `skriveri_terms` with the database driver). The panel's Taxonomies section lists each taxonomy's terms with how many entries use them, edits a term, and renames, merges, or deletes one across every entry that uses it. `cms.Routes` adds a page for each term, listing its published entries, and an index of the terms, rendered with your views `tags/show.html` and `tags/index.html`; `.Terms "tags"` and `skriveriTerms` read them in any view. See [docs/rendering.md](docs/rendering.md#taxonomies).

A global set's blueprint may have a `terms` field too; renaming or deleting a term changes its values as well as the entries. Taxonomies are flat (no parent terms) and shared by every collection.

## Global sets

A global set holds site-wide values edited in one place: the site's name, a footer, social links. Like a collection, it is a definition file that names a blueprint (its own handle unless set), so its values are validated with the same field types as entries:

```yaml
# content/globals/site.yaml
title: Site settings
```

```yaml
# content/blueprints/site.yaml
title: Site settings
fields:
  - handle: site_name
    type: text
    required: true
  - handle: footer
    type: markdown
  - handle: logo
    type: assets
    config:
      max_items: 1
```

Its values are content, so they live wherever the driver keeps entries. With flat files they are a plain YAML file beside the definition, in the blueprint's order, so a change makes a clean diff:

```yaml
# content/globals/site/values.yaml
site_name: Skriveri
footer: |-
  Made with **Skriveri**.
logo:
  - images/logo.png
```

With the database driver they are a row of the `skriveri_globals` table. A set whose values were never saved reads as empty.

Edit them under **Globals** in the control panel, with `skriveri:global:set site site_name "My site" --if-version "$version"`, or through the MCP server's `update_global` tool; create a set with `skriveri:make:global`. Read them in any view with `skriveriGlobal`:

```html
<footer>{{(skriveriGlobal "site").HTML "footer"}}</footer>
```

See [docs/rendering.md](docs/rendering.md#globals). In Go, `cms.Global(ctx, "site")` returns the values, and `cms.SaveGlobal` and `cms.UpdateGlobal` validate and store them. Global values are the same in every environment, keep a history when the set has `revisions: true` (see [Revisions](#revisions)), and are not translated.

## Revisions

Turn on history for a collection or a global set in its file:

```yaml
# content/collections/blog.yaml
title: Blog
revisions: true
revisions_keep: 50   # the newest 50 of each entry; 0 keeps all
```

Every change then records a revision: a snapshot of the entry (or the set's values) with what happened (`created`, `updated`, `published`, `unpublished`, `restored`, or `deleted`), who did it (the panel user, `MCP`, or `console`), when, and an optional message saying why. A save that changes nothing records nothing.

In the control panel, the edit page gets a **What changed?** field and a **History** panel. Open a revision to see, field by field, how it differs from the current version or the one before it (long text line by line, lists such as terms item by item), and restore it. Renaming or deleting a term records a revision of each entry and global set it changes, with a message such as `Term "workflow" renamed to "git-workflow"`. A collection's **Deleted entries** page brings deleted entries back with their ID. A restore is saved like any edit: it is validated with the current blueprint, needs the same permissions, leaves out fields the blueprint no longer has (and says so), and is itself recorded, so it can be undone. From the console: `skriveri:revisions blog hello-world`, `skriveri:revision {id} --diff`, `skriveri:revision:restore {id}`, and `skriveri:revisions:prune`, and `skriveri:entries:deleted blog` for the entries to bring back; agents have `list_revisions`, `list_deleted_entries`, `get_revision`, and `restore_revision`.

**Where they are kept.** With the database driver, in the `skriveri_revisions` table (`migrate` creates it). With flat files, as one YAML file per revision under `storage/skriveri/revisions` (`SKRIVERI_REVISIONS_PATH`), outside the content directory: your content files stay the plain, reviewable files you commit, and Git remains their history. Keep that directory out of Git and on persistent disk, as you do `storage/`. `skriveri:export --with-revisions` and `skriveri:import --with-revisions` move revisions between drivers; without the flag they stay where they are. If a revision can't be recorded (a full disk, say), the change is still saved, and `skriveri:doctor` reports the gap.

## Storage drivers

| Driver | Entries live in | Suits |
| --- | --- | --- |
| `flatfile` (default) | Markdown files under `content/collections/` | Sites whose content belongs in Git: reviewed in pull requests, edited by hand or by an agent. |
| `database` | The `skriveri_entries` table (with `skriveri_terms` for terms with a title or fields, and `skriveri_globals` for global values) of your application's database (SQLite, PostgreSQL, MySQL 8, or MariaDB 10.11+) | Larger sites, or content edited only through the panel and the API. |

An application that uses only flat files needs no database at all. Skriveri registers the migration for its entries table either way, so `migrate` creates the table in any application that has a database, and switching drivers later needs no code change. So an application with flat-file content and a database gets an unused, empty `skriveri_entries` table when you run `migrate`; leave it, and it is there if you switch. Run `migrate` after upgrading Skriveri too (then `skriveri:search:reindex`, which makes searches inside blocks fast again for entries saved before): a migration may add a column, such as the one search uses.

With the database driver, filters, sorting, paging, counts, and search run in the database, so a page of a large collection reads only that page. A query falls back to loading the collection's matching entries and finishing in Go only when SQL can't match Skriveri's rules exactly: on a field type your application registered, on an order by a list field, or when an entry holds a value in a form Skriveri doesn't write (after a blueprint change or a hand edit, say). Search defaults to case-insensitive substring matching. Turn on [full-text search](docs/full-text-search.md) to find whole words across fields.

To move from flat files to the database:

```bash
# 1. In .env: SKRIVERI_DRIVER=database
laravel migrate                          # 2. create the skriveri_entries table
laravel skriveri:import content --dry-run  # 3. see what would change
laravel skriveri:import content          # 4. copy the entries into the database
```

The entry files stay where they are; with the database driver Skriveri no longer reads them, so delete them once you're happy. To go back, or to snapshot the database as files you can commit, export:

```bash
laravel skriveri:export content-export
```

The optional `forms`, `navigations` and `page_trees` counts in transfer JSON report definitions copied between directories, including planned copies on a dry run. Submissions and asset files need separate backups.

Export writes every collection, blueprint, reusable fieldset, form definition, and entry to the directory, creating it if needed, so it is a complete content directory; to return to flat files, export to `content` (with the database driver active), then set `SKRIVERI_DRIVER=flatfile`. Import copies another directory's collections and blueprints too, replacing those with the same handles (the active content directory's own files are never rewritten), and refuses, changing nothing, when an entry's slug is already used by a different entry; it names both. Both keep each entry's ID, slug, status, date, data, and `created_at`, but **`updated_at` becomes the time of the copy** for every entry written. Entries in the destination that the source lacks are left alone.

Run the dry run on a working copy of the source. Invalid values, unreadable files and identity conflicts now stop the import before any destination write. A later storage error can leave a partial copy. Check the phase and counts in the JSON error and [recover the interrupted transfer](docs/transfer-recovery.md) before resuming edits. To preserve working copies, uploads and pending jobs, take a [complete backup](docs/operations.md#back-up-the-site).

## Assets

Images, PDFs, and other files are uploaded in the control panel's Assets page, or picked and uploaded right from an `assets` field, and also with `skriveri:asset:add` and the MCP server's `upload_asset` tool. An `assets` field stores paths relative to the assets root, such as `images/cover.jpg`, so files you add through Git work the same way.

**Where files go.** Assets live on one of your application's Laravel Go storage disks, `public` unless `SKRIVERI_ASSETS_DISK` names another, under the `assets` directory of it (`SKRIVERI_ASSETS_PATH`). The framework's `public` disk is the directory `storage/app/public`, and **Laravel Go serves it at `/storage` itself**, so `images/cover.jpg` is at `/storage/assets/images/cover.jpg`. There is no `storage:link` step: the framework mounts the disk, with `X-Content-Type-Options: nosniff` and a sandboxing `Content-Security-Policy`. A route of your own at the same path wins over the mount, so don't route `/storage/...`. Keep `storage/` out of Git (`.gitignore` it) and on persistent disk in production; uploads are content too, so back them up.

To keep assets in S3 or Laravel Cloud Object Storage, set `SKRIVERI_ASSETS_DISK` to that disk (such as `s3`); its files then have the bucket's public URLs, so the bucket must allow public reads. Skriveri's own tests do not run against S3, and listing assets costs one request per file there, so treat S3 as untested until you have checked it in your deployment (see [Known limits](docs/architecture.md#known-limits)). A disk without public URLs (a private bucket, a local disk without `Mount` and `Public`) can't be used for assets: the panel says so and refuses uploads, and `skriveri:doctor` reports it.

**What may be uploaded.** By default: jpg, jpeg, png, gif, webp, avif, pdf, txt, csv, md, mp3, wav, ogg, m4a, mp4, webm, mov, zip, doc, docx, xls, xlsx, ppt, and pptx, up to 16 MiB each. SVG, HTML, JavaScript, and other active content are left out on purpose: uploads are served from your site's own origin, where a script inside such a file would run with your visitors' cookies. Add an extension with `cfg.AssetExtensions = append(cfg.AssetExtensions, "svg")` only if everyone who uploads is trusted. Images, PDFs, audio, and video must also really be what their extension says, so an HTML file renamed `photo.png` is refused.

**Names.** File names are kept but made safe (`Café Menu.PDF` becomes `cafe-menu.pdf`), and a name that is taken gets `-2`, `-3`, and so on: a new upload gets a separate path. Open a file in **Assets** to edit shared alt text and a caption. To rename or move the file, enter an unused **New path** with the same extension and select **Move file**. Skriveri updates live `assets` fields in entries, global sets and terms, including nested fields. Check hard-coded links and historical revisions separately. Deleting a file still leaves broken references.

**Resizing.** For a JPEG or PNG, `{{skriveriAssetVariant "images/cover.jpg" 960 540}}` returns a cached URL for a copy that fits inside 960 × 540. See [image limits and cache behaviour](docs/public-beta.md#image-limits-and-cache-behaviour).

**In your views:** `{{skriveriAssetURL "images/logo.png"}}` gives a URL, and `{{with .Entry.Asset "cover"}}<img src="{{.URL}}" alt="{{.Alt}}">{{end}}` or `{{range .Entry.Assets "gallery"}}…{{end}}` read an entry's assets field. See [docs/rendering.md](docs/rendering.md#assets).

In tests, `laraveltest.FakeDisk("public")` gives each test an empty disk of its own, still served at `/storage`.

## Forms

A form is a YAML file, `content/forms/{handle}.yaml`, with its fields inline. Build one in the control panel, write the file, or make one from the console:

```bash
./app skriveri:make:form contact --to hello@example.com
```

That writes a form with a name, an email, and a message, and an email connection that sends each submission to that address. Put it on a page:

```html
{{template "skriveri::form" (skriveriForm "contact")}}
```

The form posts to a route Skriveri provides, `/skriveri/forms/contact`, so you write no handler. Visitors get their errors and what they typed back; CSRF protection, a honeypot, and a rate limit are on. Send mail through your application's mail settings, and run `laravel queue:work` if `QUEUE_CONNECTION` is `database`: each connection is a queued job.

A form has 26 field types (text, email, select, rating, upload, and more), sections, conditions that show a field only when another has an answer, access rules (a close date, a limit, sign-in only), and connections: email, webhooks, and connectors your application or an extension adds. Submissions are kept outside your content directory, in files or the database, and can be reviewed, marked as spam, exported as CSV or JSON, and pruned after a time you choose. Uploaded files wait on a private disk. No IP address is stored.

Agents build forms and read submissions through the MCP server; submission values are marked as untrusted input. See [docs/forms.md](docs/forms.md), [docs/rendering.md](docs/rendering.md#forms), and [docs/agents.md](docs/agents.md#forms).

## Console commands

Every command prints a table or message for people and, with `--json`, stable JSON for scripts and agents. Each command's `--help` describes its JSON. With `--json`, errors are JSON too: `{"error": {"code": "collection_not_found", "message": "..."}}`, with a non-zero exit status. A published entry whose date is still to come is listed as `scheduled`. Run them with `laravel <command>` while you develop, or your built binary (`./app <command>`) in production.

| Command | What it does | `--json` output |
| --- | --- | --- |
| `skriveri:tree {collection}` | Lists the active site’s ordered pages. | `{collection, site?, items}` |
| `skriveri:tree:save {collection}` | Replaces the tree with the nested array from `--items`. | `{collection, site?, items}` |
| `skriveri:page:move {collection} {entry}` | Moves a branch to `--index`, optionally under `--parent`. | `{moved}` |
| `skriveri:navigations` | Lists the site's navigation menus. | `[{handle, title, items}]` |
| `skriveri:navigation {handle}` | Shows a navigation menu and its ordered items. | `{handle, title, items}` |
| `skriveri:navigation:save {handle}` | Creates or replaces a menu with `--title` and `--items`, the complete tree as a JSON array (`[]` empties the menu). It takes no `--if-version`, so the last save wins; the MCP `save_navigation` tool takes `if_version` from `get_navigation`. | `{handle, title, items}` |
| `skriveri:navigation:delete {handle}` | Deletes a menu with `--yes`, keeping the entries it links to. | `{"deleted": handle}` |
| `skriveri:structure` | Lists source definitions and registered types. | `{version, field_types, definitions}` |
| `skriveri:structure:save` | Saves a complete `--definition` at `--version`. Use `--create` for a new definition. | Updated catalog |
| `skriveri:collections` | Lists collections with their entry counts. | `[{handle, title, dated, route, blueprint, count}]` |
| `skriveri:working-copy {id}` | Read the shared draft or starting version. Use `:save`, `:publish` and `:discard` with its version. See the [agent guide](docs/agents.md). | `{entry, exists, version, publish_at, stale}` |
| `skriveri:publish-due` | Publish due updates. The scheduler runs this operation every minute. | `{published}` |
| `skriveri:entries {collection}` | Lists a collection's entries in its default order. `--status=draft\|published`, `--full-text` to match all words across fields, `--search=text` (the slug, the title, and any text inside group, grid, and replicator fields, hidden blocks included), `--limit=N` (0, the default, lists all). | `[{id, slug, title, status, scheduled, date, updated_at}]` |
| `skriveri:entry {id}` or `skriveri:entry {collection} {slug}` | Shows one entry, data included. | `{id, collection, slug, status, scheduled, date, created_at, updated_at, version, data}` |
| `skriveri:entry:patch {id}` or `skriveri:entry:patch {collection} {slug}` | Requires `--if-version` with the `version` that `skriveri:entry` prints, or explicit `--force`. Changes values inside an entry by path, one `--op` JSON object for each operation (`set`, `remove`, `insert`, `move`, `test`) or a JSON list, saved once or not at all. `--if-updated-at`, `--message`. | The entry, as `skriveri:entry` prints it |
| `skriveri:entry:create {collection}` | Creates an entry from `--data` JSON objects (repeatable, merged); a draft unless `--status`, with the slug derived from `data.title` unless `--slug`. `--date`, `--message`. | The entry, as `skriveri:entry` prints it |
| `skriveri:entry:update {id}` or `skriveri:entry:update {collection} {slug}` | Requires `--if-version` with the `version` that `skriveri:entry` prints, or explicit `--force`. Changes `--slug`, `--status`, `--date` (`none` removes it), and `--data` as `update_entry` does: a key set to `null` is removed, a structured field is replaced whole. `--message`. | The entry, as `skriveri:entry` prints it |
| `skriveri:entry:delete {id}` or `skriveri:entry:delete {collection} {slug}` | Deletes an entry as `delete_entry` does. `--message`. | `{"deleted": {id, collection, slug, title}}` |
| `skriveri:entry:preview {id}`, `{collection} {slug}`, or `{collection}` | Previews a change to an entry's public page without saving it, and prints the link, which a person signed in to the control panel can open. `--data` (JSON values), `--slug`, `--status`, `--date`; `--token` updates a preview and `--token --end` ends it. | `{token, url, expires_at, problems}` |
| `skriveri:schema {collection}` | Prints the JSON Schema (draft 2020-12) of an entry's data. | Always JSON. |
| `skriveri:doctor` | Lists content problems, a missing content directory among them. Exits with status 1 when there are any, except warnings (such as a block whose type left the blueprint), which are listed and exit 0. | `[{path, message, kind}]` |
| `skriveri:search:reindex [collection]` | Brings the database driver's search index up to date for a collection, or every collection, after an upgrade or a blueprint change; searches are right without it, only slower. Reports 0 with flat files. | `{collection, reindexed}` |
| `skriveri:make:collection {handle}` | Creates a collection and a starter blueprint with `title` (text, required) and `content` (markdown) fields. `--title`, `--dated`, `--tree`, `--route` (its entries' URL pattern, such as `/blog/{slug}`; none unless given). Never overwrites. | `{collection, blueprint}` |
| `skriveri:export {path}` | Writes every collection, blueprint, taxonomy, term, global set, form definition, and entry to a flat-file content directory. Refuses the active content directory with the flat-file driver. `--with-revisions` writes the revisions too, to `{path}/revisions` or `--revisions-path`. | `{path, collections, blueprints, taxonomies, terms, globals, entries}`; `terms` counts the stored terms, and `globals` the sets with values; with `--with-revisions`, `revisions` and `revisions_path` |
| `skriveri:import {path}` | Copies a flat-file content directory's collections, blueprints, taxonomies, terms, global sets, form definitions, and entries into the active store. `--dry-run` checks the source without writing to the destination. Invalid values and identity conflicts stop the import. Interrupted writes report progress. Refuses the active content directory with the flat-file driver. `--with-revisions` copies the revisions too, from `{path}/revisions` or `--revisions-path`. | `{path, dry_run, collections, blueprints, taxonomies, terms, globals, entries: {total, created, updated, unchanged}, conflicts, skipped}`, and `revisions` with `--with-revisions` |
| `skriveri:taxonomies` | Lists taxonomies with their term counts. | `[{handle, title, route, blueprint, terms}]` |
| `skriveri:terms {taxonomy}` | Lists a taxonomy's terms with how many entries use each. `--search=`, `--sort=title\|slug\|count`, `--desc`, `--limit=N`. | `[{slug, title, count, stored, updated_at}]` |
| `skriveri:make:taxonomy {handle}` | Creates a taxonomy. `--title`, `--route` (with `{slug}`), `--blueprint` (an existing blueprint for its terms' fields). Never overwrites. | `{handle, title, route, blueprint}` |
| `skriveri:term:rename {taxonomy} {from} {to}` | Renames a term in every entry that uses it, moving its title and fields. `--merge` to rename onto a term that exists. | `{taxonomy, from, to, merged, entries}` |
| `skriveri:assets [dir]` | Lists a folder of assets, the assets root unless given. | `{dir, folders: [{name, path}], assets: [{path, name, dir, url, size, mime, kind, modified_at, width?, height?, alt, caption}]}` |
| `skriveri:asset:add {file}` | Adds a local file to the assets under a safe name that never overwrites. `--to=dir` (created when missing), `--name=` (the file's own name unless given). | The stored asset: `{path, name, dir, url, ...}` |
| `skriveri:asset:metadata {path}` | Replace both `--alt=` and `--caption=`. An empty value clears that field. | Updated asset |
| `skriveri:asset:move {path}` | Move the file and its metadata to `--to=dir/name.ext` and update managed references. | Updated asset |
| `skriveri:asset:variant {path}` | Resize a JPEG or PNG with `--width=`, `--height=` or both. | `{url}` |
| `skriveri:asset:delete {path}` | Deletes an asset, and lists the entries that still name it. | `{deleted, references: [{collection, id, slug, title, field}]}` |
| `skriveri:asset:references {path}` | Lists the entries, global sets, and terms that name an asset, whether or not the file exists. | `{path, references: [{kind, site, collection, collection_title, id, slug, title, field, field_display, edit_url}]}` |
| `skriveri:asset:folder:create {name}` | Creates an empty asset folder in `--in=dir` (the root unless given; created when missing). The name is made safe; a taken one gets `-2`. | `{folder: {name, path}}` |
| `skriveri:asset:folder:delete {path}` | Deletes an empty asset folder; one that holds files or folders is refused with `folder_not_empty`. | `{deleted}` |
| `skriveri:globals` | Lists the global sets. | `[{handle, title, blueprint, updated_at}]` |
| `skriveri:global {handle}` | Shows a global set's values. | `{handle, title, blueprint, updated_at, version, data}` |
| `skriveri:global:set {handle} {field} {value}` | Requires `--if-version` with the `version` that `skriveri:global` prints, or explicit `--force`. Sets one value, validated with the set's blueprint. The value is read as YAML or JSON (`true`, `42`, `[a, b]`), except that a text field takes it as text; `null` or `""` clears the field. `--message` is kept in the set's history. | The set, as `skriveri:global` prints it |
| `skriveri:revisions {collection} {entry}` or `skriveri:revisions --global={handle}` | Lists an entry's revisions (by ID or slug; a deleted entry's ID works), or a global set's, newest first. `--page`, `--limit` (20 unless given, at most 100). | `{revisions: [{id, subject, action, created_at, actor, message, title, slug?, status?}], pagination: {page, per_page, total}}` |
| `skriveri:entries:deleted {collection}` | Lists the entries deleted while the collection's revisions were on and not restored since, newest first, each as the revision of its deletion; `skriveri:revision:restore {id}` brings one back. | `{collection, entries: [{id, subject, action, created_at, actor, message, title, slug?, status?, date}]}` |
| `skriveri:revision {id}` | Shows a revision's snapshot; `--diff` shows how it differs from the current version, or `--against=previous` or another revision's ID. | `{revision: {..., snapshot}}`, and `diff: {against, older, newer, changes}` with `--diff` |
| `skriveri:revision:restore {id}` | Restores a revision, validated with the current blueprint; a deleted entry is created again. `--message`. | `{restored, recorded, dropped, recreated}` |
| `skriveri:revisions:prune` | Deletes revisions past each collection's or set's `revisions_keep`, or past `--keep=N`. | `{pruned}` |
| `skriveri:global:patch {handle}` | `skriveri:entry:patch` for a global set's values. | The set, as `skriveri:global` prints it |
| `skriveri:make:global {handle}` | Creates a global set and a starter blueprint with `title` and `content` fields. `--title`. Never overwrites. | `{global, blueprint}` |
| `skriveri:forms` | Lists the forms with their submission counts. | `[{handle, title, stores, fields, connections, submissions, spam, fake, latest, counts: {submitted, spam, fake, latest_at}}]` |
| `skriveri:form {form}` | Shows a form's definition and the JSON Schema of its submissions. | `{form, definition, schema}` |
| `skriveri:make:form {handle}` | Creates a form (name, email, and message unless `--fields HANDLE:TYPE,...`). `--title`, `--to` (an email connection to that address). Never overwrites. | `{form, definition, path, paste, submissions, connection}` |
| `skriveri:submissions {form}` | Lists a form's submissions, newest first. `--status=submitted\|spam`, `--limit`, `--offset`. | `{submissions, pagination}` |
| `skriveri:submission {form} {id}` | Shows one submission. Its values are untrusted input. | `{id, form, site, status, fake, received_at, finalized_at, data, fields, untrusted}` |
| `skriveri:submissions:export {form}` | Writes a form's submissions as CSV or JSON. `--format`, `--columns`, `--status`, `--output`. | With `--output`: `{form, format, output, count}` |
| `skriveri:mcp` | Serves the MCP server over standard input and output, for an agent's MCP client to start. `--read-only`. | Speaks MCP. |

The forms commands also include `skriveri:form:fieldtypes`, `form:delete`, `form:submit`, `submission:delete`, `submission:spam`, `submission:redeliver`, `submissions:prune`, and `submissions:fake`; see [docs/forms.md](docs/forms.md#console-commands).

Extensions may add commands of their own, flags to these, and keys to their `--json` output (see [Extensions](#extensions)).

Asset errors with `--json` use the panel's codes (`asset_not_found`, `asset_type_not_allowed`, `asset_too_large`, `asset_path_invalid`, `assets_unavailable`). Paths given to `skriveri:asset:add`, `skriveri:export`, and `skriveri:import` are resolved against your application's base path, as `SKRIVERI_CONTENT_PATH` is. Dates in JSON are RFC 3339 strings, or `null`; a `date` field without a time is `YYYY-MM-DD`.

## Rendering your site

Skriveri doesn't take over your routes. You declare the pages that show content with its handlers (`skriveri.Show`, `skriveri.Index`, or `ShowPage` and `IndexPage` for an Inertia frontend), render them with your own views, and read content anywhere in a view with `skriveriEntries`, `skriveriEntry`, `skriveriMarkdown`, and `skriveriAssetURL`. Only published entries whose date has come are shown. `cms.Routes(route)` can mount every collection that has a `route` at once. See [docs/rendering.md](docs/rendering.md).

## Agents

Skriveri has an MCP server, so AI agents can list collections, read each collection's JSON Schema, and read, search, create, update, patch, and delete entries, show a person a proposed change before it is saved, list, upload, describe, move, resize and delete assets, read and update global sets, read and restore revisions, and build forms and read what visitors sent through them, held to the same validation as people. Each change an agent makes can carry a message for the history. Local agents start `skriveri:mcp`; remote ones connect over HTTP when you turn the route on with a token. New entries are drafts unless the agent is asked to publish, and a read-only mode leaves out every write. See [docs/agents.md](docs/agents.md).

## Using content from Go

Your handlers, jobs, and commands reach the same service the control panel, the commands, and the MCP server use:

```go
cms := skriveri.From(r)

posts, total, err := cms.Published(r, content.NewQuery("blog").WithLimit(10))
post, err := cms.EntryBySlug(r, "blog", "hello-world")

saved, err := cms.SaveEntry(r, &content.Entry{
    Collection: "blog",
    Slug:       "second-post",
    Data:       map[string]any{"title": "Second post"},
})
```

Pass the request's (or command's, or job's) context: the database driver queries the database it carries. `SaveEntry` validates the entry against its blueprint and returns a `*content.ValidationError` that names every field that failed and what a valid value looks like.

## Developing

```bash
go vet ./... && go test ./...
```

The database driver's tests run on SQLite, and also on each server whose URL is set: `SKRIVERI_TEST_POSTGRES_URL` (such as `postgres://postgres@127.0.0.1/skriveri_test`), `SKRIVERI_TEST_MYSQL_URL` (such as `mysql://root@127.0.0.1:3306/skriveri_test`), and `SKRIVERI_TEST_MARIADB_URL` (such as `mariadb://root@127.0.0.1:3307/skriveri_test`). Each MySQL and MariaDB test creates and drops a database of its own, so the user needs the right to create databases. The tests of the root package run on both drivers too: with `SKRIVERI_TEST_DATABASE_URL` set to a server's URL, each test works in a database of its own beside the named one (`skriveri_test_<id>`, dropped when the test ends), so they run in parallel there as well; CI runs the root package on PostgreSQL, MySQL, and MariaDB this way. Use Go 1.27.1 or later: Go 1.27.0's `database/sql` can hang in the database tests.

The control panel is a React and Inertia application in `resources/js`, with its Node tooling (`package.json`, `vite.config.ts`, `tsconfig.json`) in `resources/`. Its build output in the repository's `dist/` is committed and embedded in the Go package, so applications that install Skriveri don't need Node. After changing the frontend, rebuild and commit `dist/`:

```bash
cd resources
npm ci
npm run check
npm test
npm run build
```

`npm test` runs the panel's tests (Vitest, with jsdom and Testing Library); they sit beside their source and never reach `dist/`.

See [AGENTS.md](AGENTS.md) for the conventions, and [docs/control-panel-contract.md](docs/control-panel-contract.md) for the contract between the panel's Go handlers and its React pages.

## License

MIT. See [LICENSE](LICENSE).
