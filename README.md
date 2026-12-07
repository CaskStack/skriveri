# Skriveri

A content management system for [Laravel Go](https://laravel.com/go) applications: flat-file or database content, blueprints, a control panel with asset uploads, public rendering helpers, and an MCP server for AI agents, installed as one package.

> **Status: 0.1.0, beta.** The first complete version works end to end: collections, blueprints, and entries in the control panel, from the console, and through the MCP server; flat-file and database storage with export and import between them; and handlers and view functions for your public site. Expect breaking changes before 1.0. Laravel Go itself is in beta too, so Skriveri pins a specific framework version and follows its upgrades. See [docs/architecture.md](docs/architecture.md) for what is built, its known limits, and what comes next.

Skriveri is not affiliated with or endorsed by Laravel.

- [Install](#install)
- [Quick start](#quick-start)
- [Settings](#settings)
- [Who can use the control panel](#who-can-use-the-control-panel)
- [Content files](#content-files)
- [Taxonomies](#taxonomies)
- [Global sets](#global-sets)
- [Storage drivers](#storage-drivers)
- [Assets](#assets)
- [Console commands](#console-commands)
- [Rendering your site](#rendering-your-site)
- [Agents](#agents)
- [Using content from Go](#using-content-from-go)
- [Developing](#developing)

## Install

Skriveri needs Go 1.27 or later and a Laravel Go application.

```bash
go get github.com/caskstack/skriveri
go mod tidy
```

`go mod tidy` records the modules Skriveri needs in your `go.sum`; without it, the first build stops with "missing go.sum entry".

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
| `SKRIVERI_CP_ENABLED` | `true` | Turns the control panel's routes on or off. |
| `SKRIVERI_CP_PATH` | `/cp` | The path the control panel answers at. |
| `SKRIVERI_DRIVER` | `flatfile` | Where entries are stored: `flatfile` (Markdown files) or `database` (your application's database). See [Storage drivers](#storage-drivers). |
| `SKRIVERI_DB_CONNECTION` | (none) | With the database driver, the named database connection (one of `config.Database.Connections`) to store entries in, instead of the default database. |
| `SKRIVERI_CONTENT_PATH` | `content` | The directory that holds collections and blueprints, and with the flat-file driver the entries too. A relative path is resolved against your application's base path (the directory with `go.mod` while you develop, or `APP_BASE_PATH`). |
| `SKRIVERI_WATCH` | `true` | Watches the content directory, so files changed outside the application (a `git pull`, an editor, an agent) show up without a restart. Turn it off in tests. |
| `SKRIVERI_MARKDOWN_UNSAFE_HTML` | `false` | Lets raw HTML in Markdown fields through to your public pages. Turn it on only when everyone who writes content is trusted. |
| `SKRIVERI_REVISIONS_PATH` | `storage/skriveri/revisions` | With the flat-file driver, the directory that keeps revisions (the history of entries and global sets that have them on), outside the content directory. See [Revisions](#revisions). |
| `SKRIVERI_ASSETS_DISK` | `public` | The storage disk (one of `config.Filesystems.Disks`) that holds uploaded assets. It must give public URLs. See [Assets](#assets). |
| `SKRIVERI_ASSETS_PATH` | `assets` | The directory on that disk that is the assets root; asset paths such as `images/cover.jpg` are relative to it. |
| `SKRIVERI_ASSET_MAX_SIZE` | `16777216` (16 MiB) | The most bytes one uploaded file may have. The upload route's request limit follows from it. |
| `SKRIVERI_MCP_ENABLED` | `false` | Turns the MCP server's HTTP route on. The `skriveri:mcp` command works either way. |
| `SKRIVERI_MCP_PATH` | `/skriveri/mcp` | The path the MCP server's HTTP route answers at. |
| `SKRIVERI_MCP_TOKEN` | (none) | The bearer token every MCP HTTP request must send. Required, at least 32 characters, when the route is on. |
| `SKRIVERI_MCP_READONLY` | `false` | Leaves out the MCP tools that change content. |
| `SKRIVERI_MCP_RATE_LIMIT` | `300` | Requests a client may make to the MCP HTTP route per minute; `0` turns the limit off. |
| `SKRIVERI_MCP_ROLE` | (none) | A role in `roles.yaml` whose permissions the MCP server's tools have, over HTTP and stdio. Unset, they may do everything. See [Roles and permissions](#roles-and-permissions). |

Each has a field in `skriveri.Config`. To set a value in code, pass a function to `skriveri.New`:

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.ControlPanelPath = "/admin"
})
```

Seven settings exist only in code:

- `Authorize` decides who may use the control panel (see below).
- `User` describes the signed-in user to Skriveri: who they are and their roles (see [Roles and permissions](#roles-and-permissions)).
- `Roles` supplies the roles from somewhere other than `content/roles.yaml` (any `skriveri.RoleSource`, such as `skriveri.StaticRoles`).
- `Store` supplies a content store of your own (any `storage.Store`) instead of the one `SKRIVERI_DRIVER` chooses. Skriveri uses it as given and never closes it.
- `FieldTypes` adds field types (`content.FieldType` values) to the built-in ones. A type with a built-in type's name replaces it.
- `AssetExtensions` lists the file extensions that may be uploaded (default `content.DefaultAssetExtensions`; see [Assets](#assets)).
- `Revisions` supplies a revision store of your own (any `storage.RevisionRepository`) instead of the one the driver chooses.

Skriveri checks its settings when your application starts: an unknown driver, a database connection your application doesn't define, an empty content path, a content path that is a file, an invalid field type, an empty assets disk, an invalid assets path or maximum size, an MCP route without a long enough token, or an `SKRIVERI_MCP_ROLE` that isn't a role in `roles.yaml` stops the application with an error that says what to set. It opens the content directory, and the database, the first time something reads content, not at startup.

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

## Roles and permissions

`Authorize` lets people into the panel; roles decide what each may do there. Users are your application's, not Skriveri's: set `User` to say who the signed-in user is and which roles they have.

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.Authorize = func(r *web.Request) (bool, error) {
        return r.User[models.User]().CanUseCMS, nil
    }
    cfg.User = func(r *web.Request) (skriveri.User, error) {
        u := r.User[models.User]()
        return skriveri.User{
            ID:    strconv.FormatUint(uint64(u.ID), 10),
            Name:  u.Name,
            Email: u.Email,
            Roles: u.CMSRoles,  // such as []string{"editor"}
            Super: u.IsAdmin,   // may do everything, whatever the roles say
        }, nil
    }
})
```

The panel shows the user's name and email, and hides what they may not do. Without `User`, everyone `Authorize` lets in may do everything, as before.

Roles are a file, `content/roles.yaml`, so they are reviewed in Git like the rest of your content model:

```yaml
# content/roles.yaml
editor:
  title: Editor
  permissions:
    - view entries
    - create blog entries
    - edit blog entries
    - upload assets
publisher:
  title: Publisher
  permissions:
    - edit blog entries
    - publish blog entries
admin:
  permissions: [super]
```

A user's permissions are their roles' together. The permissions are:

| Permission | Allows |
| --- | --- |
| `super` | Everything. |
| `view entries`, `view <collection> entries` | Reading entries, of every collection or of one. A collection the user can't view is left out of the panel. |
| `create entries`, `create <collection> entries` | Creating entries. Implies view. |
| `edit entries`, `edit <collection> entries` | Changing entries. Implies view. |
| `delete entries`, `delete <collection> entries` | Deleting entries, published ones included. Implies view. |
| `publish entries`, `publish <collection> entries` | With create or edit: publishing, unpublishing, and changing published entries. Implies view. |
| `view assets` | Listing and looking up assets. |
| `upload assets` | Uploading into existing folders. Implies view assets. |
| `delete assets` | Deleting assets. Implies view assets. |
| `manage asset folders` | Creating and deleting folders, and uploading into a new one. Implies view assets. |
| `view problems` | Seeing content problems: the dashboard's list and the MCP `content_problems` tool. |
| `view terms`, `view <taxonomy> terms` | Listing a taxonomy's terms in the panel and through the MCP server. Typing a term into an entry needs only the entry's permissions. |
| `edit terms`, `edit <taxonomy> terms` | Changing a term's title and fields, and renaming or merging it in every entry. Implies view. |
| `delete terms`, `delete <taxonomy> terms` | Deleting a term and removing it from every entry. Implies view. |
| `view globals`, `view <set> globals` | Reading global sets' values, of every set or of one. A set the user can't view is left out of the panel. |
| `edit globals`, `edit <set> globals` | Changing global sets' values. Implies view. |
| `access sites`, `access <site> site` | With [several sites](docs/multi-site.md): working in every site, or in one, besides the other permissions. A role with neither works in the default site only, so roles written before sites keep working. |

**The publish rule.** Creating an entry needs `create`; changing one needs `edit`. Either also needs `publish` when the entry is published before or after the save. So an editor without `publish` writes and changes drafts only: they can't publish, unpublish, or change what is live. `publish` alone allows nothing.

Skriveri rereads `roles.yaml` when it changes, without a restart. A role naming a permission that doesn't exist, or a collection that doesn't, is reported by `skriveri:doctor` and its bad permissions allow nothing; a `roles.yaml` that can't be read allows nothing to anyone with roles until it is fixed. A user with a role the file doesn't define gets nothing from it, and Skriveri logs a warning.

The rules are enforced in Skriveri's service layer, so they hold for the panel, the MCP server (with `SKRIVERI_MCP_ROLE`), and your own code that puts a user in the context with `skriveri.WithActor`. Code that doesn't, such as the console commands and your site's handlers, is unrestricted. A refused request answers `403` with the code `forbidden` and the permission it needs. `skriveri:roles`, `skriveri:permissions`, and `skriveri:make:role` list and edit roles.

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

A blueprint lists the fields in order. The built-in field types are `text`, `textarea`, `markdown`, `toggle`, `select`, `date`, `integer`, `slug`, `entries` (links to other entries), `assets` (file paths), and `terms` (tags; see [Taxonomies](#taxonomies)):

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

Edit them under **Globals** in the control panel, with `skriveri:global:set site site_name "My site"`, or through the MCP server's `update_global` tool; create a set with `skriveri:make:global`. Read them in any view with `skriveriGlobal`:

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

In the control panel, the edit page gets a **What changed?** field and a **History** panel. Open a revision to see, field by field, how it differs from the current version or the one before it (long text line by line, lists such as terms item by item), and restore it. Renaming or deleting a term records a revision of each entry and global set it changes, with a message such as `Term "workflow" renamed to "git-workflow"`. A collection's **Deleted entries** page brings deleted entries back with their ID. A restore is saved like any edit: it is validated with the current blueprint, needs the same permissions, leaves out fields the blueprint no longer has (and says so), and is itself recorded, so it can be undone. From the console: `skriveri:revisions blog hello-world`, `skriveri:revision {id} --diff`, `skriveri:revision:restore {id}`, and `skriveri:revisions:prune`; agents have `list_revisions`, `get_revision`, and `restore_revision`.

**Where they are kept.** With the database driver, in the `skriveri_revisions` table (`migrate` creates it). With flat files, as one YAML file per revision under `storage/skriveri/revisions` (`SKRIVERI_REVISIONS_PATH`), outside the content directory: your content files stay the plain, reviewable files you commit, and Git remains their history. Keep that directory out of Git and on persistent disk, as you do `storage/`. `skriveri:export --with-revisions` and `skriveri:import --with-revisions` move revisions between drivers; without the flag they stay where they are. If a revision can't be recorded (a full disk, say), the change is still saved, and `skriveri:doctor` reports the gap.

## Storage drivers

| Driver | Entries live in | Suits |
| --- | --- | --- |
| `flatfile` (default) | Markdown files under `content/collections/` | Sites whose content belongs in Git: reviewed in pull requests, edited by hand or by an agent. |
| `database` | The `skriveri_entries` table (with `skriveri_terms` for terms with a title or fields, and `skriveri_globals` for global values) of your application's database (SQLite, PostgreSQL, MySQL 8, or MariaDB 10.11+) | Larger sites, or content edited only through the panel and the API. |

An application that uses only flat files needs no database at all. Skriveri registers the migration for its entries table either way, so `migrate` creates the table in any application that has a database, and switching drivers later needs no code change. So an application with flat-file content and a database gets an unused, empty `skriveri_entries` table when you run `migrate`; leave it, and it is there if you switch. Run `migrate` after upgrading Skriveri too: a migration may add a column, such as the one search uses.

With the database driver, filters, sorting, paging, counts, and search run in the database, so a page of a large collection reads only that page. A query falls back to loading the collection's matching entries and finishing in Go only when SQL can't match Skriveri's rules exactly: on a field type your application registered, on an order by a list field, or when an entry holds a value in a form Skriveri doesn't write (after a blueprint change or a hand edit, say). Search is a case-insensitive substring match on the title and slug, not full-text search.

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

Export writes every collection, blueprint, and entry to the directory, creating it if needed, so it is a complete content directory; to return to flat files, export to `content` (with the database driver active), then set `SKRIVERI_DRIVER=flatfile`. Import copies another directory's collections and blueprints too, replacing those with the same handles (the active content directory's own files are never rewritten), and refuses, changing nothing, when an entry's slug is already used by a different entry; it names both. Both keep each entry's ID, slug, status, date, data, and `created_at`, but **`updated_at` becomes the time of the copy** for every entry written. Entries in the destination that the source lacks are left alone.

## Assets

Images, PDFs, and other files are uploaded in the control panel's Assets page, or picked and uploaded right from an `assets` field, and also with `skriveri:asset:add` and the MCP server's `upload_asset` tool. An `assets` field stores paths relative to the assets root, such as `images/cover.jpg`, so files you add through Git work the same way.

**Where files go.** Assets live on one of your application's Laravel Go storage disks, `public` unless `SKRIVERI_ASSETS_DISK` names another, under the `assets` directory of it (`SKRIVERI_ASSETS_PATH`). The framework's `public` disk is the directory `storage/app/public`, and **Laravel Go serves it at `/storage` itself**, so `images/cover.jpg` is at `/storage/assets/images/cover.jpg`. There is no `storage:link` step: the framework mounts the disk, with `X-Content-Type-Options: nosniff` and a sandboxing `Content-Security-Policy`. A route of your own at the same path wins over the mount, so don't route `/storage/...`. Keep `storage/` out of Git (`.gitignore` it) and on persistent disk in production; uploads are content too, so back them up.

To keep assets in S3 or Laravel Cloud Object Storage, set `SKRIVERI_ASSETS_DISK` to that disk (such as `s3`); its files then have the bucket's public URLs, so the bucket must allow public reads. A disk without public URLs (a private bucket, a local disk without `Mount` and `Public`) can't be used for assets: the panel says so and refuses uploads, and `skriveri:doctor` reports it.

**What may be uploaded.** By default: jpg, jpeg, png, gif, webp, avif, pdf, txt, csv, md, mp3, wav, ogg, m4a, mp4, webm, mov, zip, doc, docx, xls, xlsx, ppt, and pptx, up to 16 MiB each. SVG, HTML, JavaScript, and other active content are left out on purpose: uploads are served from your site's own origin, where a script inside such a file would run with your visitors' cookies. Add an extension with `cfg.AssetExtensions = append(cfg.AssetExtensions, "svg")` only if everyone who uploads is trusted. Images, PDFs, audio, and video must also really be what their extension says, so an HTML file renamed `photo.png` is refused.

**Names.** File names are kept but made safe (`Café Menu.PDF` becomes `cafe-menu.pdf`), and a name that is taken gets `-2`, `-3`, and so on: nothing is ever overwritten. Assets can't be renamed or moved yet, because entries refer to them by path; deleting one leaves the entries that name it pointing at nothing, and the panel lists those entries before you delete.

**In your views:** `{{skriveriAssetURL "images/logo.png"}}` gives a URL, and `{{with .Entry.Asset "cover"}}<img src="{{.URL}}" alt="">{{end}}` or `{{range .Entry.Assets "gallery"}}…{{end}}` read an entry's assets field. See [docs/rendering.md](docs/rendering.md#assets).

In tests, `laraveltest.FakeDisk("public")` gives each test an empty disk of its own, still served at `/storage`.

## Console commands

Every command prints a table or message for people and, with `--json`, stable JSON for scripts and agents. Each command's `--help` describes its JSON. With `--json`, errors are JSON too: `{"error": {"code": "collection_not_found", "message": "..."}}`, with a non-zero exit status. A published entry whose date is still to come is listed as `scheduled`. Run them with `laravel <command>` while you develop, or your built binary (`./app <command>`) in production.

| Command | What it does | `--json` output |
| --- | --- | --- |
| `skriveri:collections` | Lists collections with their entry counts. | `[{handle, title, dated, route, blueprint, count}]` |
| `skriveri:entries {collection}` | Lists a collection's entries in its default order. `--status=draft\|published`, `--limit=N` (0, the default, lists all). | `[{id, slug, title, status, scheduled, date, updated_at}]` |
| `skriveri:entry {id}` or `skriveri:entry {collection} {slug}` | Shows one entry, data included. | `{id, collection, slug, status, scheduled, date, created_at, updated_at, data}` |
| `skriveri:schema {collection}` | Prints the JSON Schema (draft 2020-12) of an entry's data. | Always JSON. |
| `skriveri:doctor` | Lists content problems, a missing content directory among them. Exits with status 1 when there are any. | `[{path, message, kind}]` |
| `skriveri:make:collection {handle}` | Creates a collection and a starter blueprint with `title` (text, required) and `content` (markdown) fields. `--title`, `--dated`, `--route` (its entries' URL pattern, such as `/blog/{slug}`; none unless given). Never overwrites. | `{collection, blueprint}` |
| `skriveri:export {path}` | Writes every collection, blueprint, taxonomy, term, global set, and entry to a flat-file content directory. Refuses the active content directory with the flat-file driver. `--with-revisions` writes the revisions too, to `{path}/revisions` or `--revisions-path`. | `{path, collections, blueprints, taxonomies, terms, globals, entries}`; `terms` counts the stored terms, and `globals` the sets with values; with `--with-revisions`, `revisions` and `revisions_path` |
| `skriveri:import {path}` | Copies a flat-file content directory's collections, blueprints, taxonomies, terms, global sets, and entries into the active store. `--dry-run` reports without changing anything. Exits with status 1, importing nothing, on a slug conflict. Refuses the active content directory with the flat-file driver. `--with-revisions` copies the revisions too, from `{path}/revisions` or `--revisions-path`. | `{path, dry_run, collections, blueprints, taxonomies, terms, globals, entries: {total, created, updated, unchanged}, conflicts, skipped}`, and `revisions` with `--with-revisions` |
| `skriveri:taxonomies` | Lists taxonomies with their term counts. | `[{handle, title, route, blueprint, terms}]` |
| `skriveri:terms {taxonomy}` | Lists a taxonomy's terms with how many entries use each. `--search=`, `--sort=title\|slug\|count`, `--desc`, `--limit=N`. | `[{slug, title, count, stored, updated_at}]` |
| `skriveri:make:taxonomy {handle}` | Creates a taxonomy. `--title`, `--route` (with `{slug}`), `--blueprint` (an existing blueprint for its terms' fields). Never overwrites. | `{handle, title, route, blueprint}` |
| `skriveri:term:rename {taxonomy} {from} {to}` | Renames a term in every entry that uses it, moving its title and fields. `--merge` to rename onto a term that exists. | `{taxonomy, from, to, merged, entries}` |
| `skriveri:assets [dir]` | Lists a folder of assets, the assets root unless given. | `{dir, folders: [{name, path}], assets: [{path, name, dir, url, size, mime, kind, modified_at, width?, height?}]}` |
| `skriveri:asset:add {file}` | Adds a local file to the assets under a safe name that never overwrites. `--to=dir` (created when missing), `--name=` (the file's own name unless given). | The stored asset: `{path, name, dir, url, ...}` |
| `skriveri:asset:delete {path}` | Deletes an asset, and lists the entries that still name it. | `{deleted, references: [{collection, id, slug, title, field}]}` |
| `skriveri:roles` | Lists the roles in `roles.yaml`. | `[{handle, title, permissions}]` |
| `skriveri:permissions` | Lists every permission a role may have, for the current collections. | `[{permission, description}]` |
| `skriveri:make:role {handle}` | Creates or updates a role. `--title`, `--permission` (repeat it; given, they replace the role's permissions). Refuses a permission that doesn't exist. | `{handle, title, permissions}` |
| `skriveri:globals` | Lists the global sets. | `[{handle, title, blueprint, updated_at}]` |
| `skriveri:global {handle}` | Shows a global set's values. | `{handle, title, blueprint, updated_at, data}` |
| `skriveri:global:set {handle} {field} {value}` | Sets one value, validated with the set's blueprint. The value is read as YAML or JSON (`true`, `42`, `[a, b]`), except that a text field takes it as text; `null` or `""` clears the field. `--message` is kept in the set's history. | The set, as `skriveri:global` prints it |
| `skriveri:revisions {collection} {entry}` or `skriveri:revisions --global={handle}` | Lists an entry's revisions (by ID or slug; a deleted entry's ID works), or a global set's, newest first. `--page`, `--limit` (20 unless given, at most 100). | `{revisions: [{id, subject, action, created_at, actor, message, title, slug?, status?}], pagination: {page, per_page, total}}` |
| `skriveri:revision {id}` | Shows a revision's snapshot; `--diff` shows how it differs from the current version, or `--against=previous` or another revision's ID. | `{revision: {..., snapshot}}`, and `diff: {against, older, newer, changes}` with `--diff` |
| `skriveri:revision:restore {id}` | Restores a revision, validated with the current blueprint; a deleted entry is created again. `--message`. | `{restored, recorded, dropped, recreated}` |
| `skriveri:revisions:prune` | Deletes revisions past each collection's or set's `revisions_keep`, or past `--keep=N`. | `{pruned}` |
| `skriveri:make:global {handle}` | Creates a global set and a starter blueprint with `title` and `content` fields. `--title`. Never overwrites. | `{global, blueprint}` |
| `skriveri:mcp` | Serves the MCP server over standard input and output, for an agent's MCP client to start. `--read-only`. | Speaks MCP. |
| `skriveri:sites` | Lists the sites in `sites.yaml`, the default first; without it, the one implicit site. | `{configured, sites: [{handle, title, locale, language, url, default}]}` |
| `skriveri:entry:localize {id} {site}` | Translates an entry for another site: a draft copy of the original there, linked to it. `--message`. | The new entry, as `skriveri:entry` prints it |

With [several sites](docs/multi-site.md), `skriveri:entries`, `entry`, `globals`, `global`, `global:set`, and `revisions` take `--site=<handle>`, and work in the default site without it. `skriveri:entry --json` includes `site` and `origin`.

Asset errors with `--json` use the panel's codes (`asset_not_found`, `asset_type_not_allowed`, `asset_too_large`, `asset_path_invalid`, `assets_unavailable`). Paths given to `skriveri:asset:add`, `skriveri:export`, and `skriveri:import` are resolved against your application's base path, as `SKRIVERI_CONTENT_PATH` is. Dates in JSON are RFC 3339 strings, or `null`; a `date` field without a time is `YYYY-MM-DD`.

## Sites and translations

Several sites, such as languages or markets, can share one installation. List them in `content/sites.yaml`, the default first, and list the sites each collection and global set is in:

```yaml
# content/sites.yaml
en: {title: English, locale: en-GB, url: /}
no: {title: Norsk, locale: nb-NO, url: /no}
```

Each site has its own entries, linked to their originals as translations, and its own global values, which fall back to the default site's field by field. The public site gets each site's routes under its prefix or host, with `hreflang` links and a language switcher. The panel works in one site at a time, and `access no site` limits a role to one site. Without `sites.yaml` nothing changes. See [docs/multi-site.md](docs/multi-site.md).

## Rendering your site

Skriveri doesn't take over your routes. You declare the pages that show content with its handlers (`skriveri.Show`, `skriveri.Index`, or `ShowPage` and `IndexPage` for an Inertia frontend), render them with your own views, and read content anywhere in a view with `skriveriEntries`, `skriveriEntry`, `skriveriMarkdown`, and `skriveriAssetURL`. Only published entries whose date has come are shown. `cms.Routes(route)` can mount every collection that has a `route` at once. See [docs/rendering.md](docs/rendering.md).

## Agents

Skriveri has an MCP server, so AI agents can list collections, read each collection's JSON Schema, and read, search, create, update, and delete entries, list, upload, and delete assets, read and update global sets, and read and restore revisions, held to the same validation as people. Each change an agent makes can carry a message for the history. Local agents start `skriveri:mcp`; remote ones connect over HTTP when you turn the route on with a token. New entries are drafts unless the agent is asked to publish, and a read-only mode leaves out every write. See [docs/agents.md](docs/agents.md).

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

The database driver's tests run on SQLite, and also on each server whose URL is set: `SKRIVERI_TEST_POSTGRES_URL` (such as `postgres://postgres@127.0.0.1/skriveri_test`), `SKRIVERI_TEST_MYSQL_URL` (such as `mysql://root@127.0.0.1:3306/skriveri_test`), and `SKRIVERI_TEST_MARIADB_URL` (such as `mariadb://root@127.0.0.1:3307/skriveri_test`). Each MySQL and MariaDB test creates and drops a database of its own, so the user needs the right to create databases.

The control panel is a React and Inertia application in `resources/js`. Its build output in `dist/` is committed and embedded in the Go package, so applications that install Skriveri don't need Node. After changing the frontend, rebuild and commit `dist/`:

```bash
npm install
npm run build
```

See [AGENTS.md](AGENTS.md) for the conventions, and [docs/control-panel-contract.md](docs/control-panel-contract.md) for the contract between the panel's Go handlers and its React pages.

## License

MIT. See [LICENSE](LICENSE).
