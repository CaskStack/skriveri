# Skriveri

A content management system for [Laravel Go](https://laravel.com/go) applications: flat-file or database content, blueprints, and a control panel, installed as one package.

> **Status: early development.** Flat-file collections, blueprints, and entries work in the control panel and from the console. The database driver, public rendering helpers, and the MCP server are not built yet. See [docs/architecture.md](docs/architecture.md) for the plan.

Skriveri is not affiliated with or endorsed by Laravel.

## Install

Skriveri needs Go 1.27 or later and a Laravel Go application.

```bash
go get github.com/caskstack/skriveri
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

Start your application with `APP_ENV=local` and visit `/cp`.

## Who can use the control panel

Out of the box, the control panel is open to everyone in the `local` environment and closed to everyone in every other environment, so a deploy that forgets to configure access answers `403 Forbidden` rather than opening the panel.

To decide who may use it, set `Authorize`. Skriveri then sends guests to sign in first, through your application's route named `login` (as `auth.Authenticate` does; without that route they get a `401`), and lets a signed-in user in only when `Authorize` returns true. Anyone else gets a `403`. It needs the `auth.Session` middleware in your `web` group, which new applications have:

```go
import (
    "github.com/caskstack/skriveri"
    "go.laravel.com/web"

    "app/models"
)

skriveri.New(func(cfg *skriveri.Config) {
    cfg.Authorize = func(r *web.Request) (bool, error) {
        return r.User[models.User]().IsAdmin, nil
    }
})
```

`Authorize` replaces the default in every environment, `local` included. An error it returns fails the request as a server error. The panel's assets under `/vendor/skriveri/` are public static files and are served to anyone.

## Settings

| Variable | Default | What it does |
| --- | --- | --- |
| `SKRIVERI_CP_ENABLED` | `true` | Turns the control panel's routes on or off. |
| `SKRIVERI_CP_PATH` | `/cp` | The path the control panel answers at. |
| `SKRIVERI_CONTENT_PATH` | `content` | The directory that holds your content. A relative path is resolved against your application's base path (the directory with `go.mod` while you develop, or `APP_BASE_PATH`). |
| `SKRIVERI_WATCH` | `true` | Watches the content directory, so files changed outside the application (a `git pull`, an editor, an agent) show up without a restart. Turn it off in tests. |

To set a value in code, pass a function to `skriveri.New`:

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.ControlPanelPath = "/admin"
})
```

Two settings exist only in code:

- `Store` supplies a content store of your own (any `storage.Store`) instead of the flat-file store. Skriveri uses it as given and never closes it.
- `FieldTypes` adds field types (`content.FieldType` values) to the built-in ones. A type with a built-in type's name replaces it.

Skriveri checks its settings when your application starts: an empty content path, a content path that is a file, or an invalid field type stops the application with an error. It opens the content directory the first time something reads content, not at startup.

## Content files

Content lives in plain files under the content directory, so you can keep it in Git, review it in pull requests, and edit it by hand or with an agent:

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

A blueprint lists the fields in order. The built-in field types are `text`, `textarea`, `markdown`, `toggle`, `select`, `date`, `integer`, `slug`, `entries`, and `assets`:

```yaml
# content/blueprints/blog.yaml
title: Blog post
fields:
  - handle: title
    type: text
    display: Title
    required: true
  - handle: category
    type: select
    config:
      options: [news, tips]
  - handle: content
    type: markdown
```

An entry is Markdown with YAML front matter. The `content` field is the file's body. Skriveri writes the keys in a fixed order, so saves make clean diffs, and a file you write without an `id` or timestamps gets them added on load:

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

Run `skriveri:doctor` to list files Skriveri could not read, and what to fix in each.

## Console commands

Every command prints a table for people and, with `--json`, stable JSON for scripts and agents. Each command's `--help` describes its JSON.

| Command | What it does | `--json` output |
| --- | --- | --- |
| `skriveri:collections` | Lists collections with their entry counts. | `[{handle, title, dated, route, blueprint, count}]` |
| `skriveri:entries {collection}` | Lists a collection's entries in its default order. `--status=draft\|published`, `--limit=N` (0, the default, lists all). | `[{id, slug, title, status, date, updated_at}]` |
| `skriveri:entry {id}` | Shows one entry, data included. | `{id, collection, slug, status, date, created_at, updated_at, data}` |
| `skriveri:schema {collection}` | Prints the JSON Schema (draft 2020-12) of an entry's data. | Always JSON. |
| `skriveri:doctor` | Lists content problems. Exits with status 1 when there are any. | `[{path, message}]` |
| `skriveri:make:collection {handle}` | Creates a collection and a starter blueprint with `title` (text, required) and `content` (markdown) fields. `--title`, `--dated`. Never overwrites. | `{collection, blueprint}` |

Dates in JSON are RFC 3339 strings, or `null`; a `date` field without a time is `YYYY-MM-DD`.

## Using content from Go

Your handlers, jobs, and commands reach the same service the control panel and the commands use:

```go
cms := skriveri.From(r)

posts, err := cms.Entries(r, content.NewQuery("blog").WithStatus(content.StatusPublished))
post, err := cms.EntryBySlug(r, "blog", "hello-world")

saved, err := cms.SaveEntry(r, &content.Entry{
    Collection: "blog",
    Slug:       "second-post",
    Data:       map[string]any{"title": "Second post"},
})
```

`SaveEntry` validates the entry against its blueprint and returns a `*content.ValidationError` that names every field that failed and what a valid value looks like.

## Developing

```bash
go test ./...
```

The control panel is a React and Inertia application in `resources/js`. Its build output in `dist/` is committed and embedded in the Go package, so applications that install Skriveri don't need Node. After changing the frontend, rebuild and commit `dist/`:

```bash
npm install
```

```bash
npm run build
```

## License

MIT. See [LICENSE](LICENSE).

The control panel bundles three typefaces, Bricolage Grotesque, Instrument Sans, and Geist Mono, each under the SIL Open Font License. Their licences are in [resources/fonts](resources/fonts).
