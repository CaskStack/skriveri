# Skriveri architecture

Skriveri is a CMS for Laravel Go in the way Statamic is a CMS for Laravel PHP: a package an application installs, which brings a content model, a storage layer, and a control panel.

This document records the decisions made so far and the order of the work. Sections marked **Built** exist in the repository; the rest is the plan.

## Decisions

| Decision | Choice | Why |
| --- | --- | --- |
| Shape | A Laravel Go package (`laravel.Package`), installed with `go get` and one line in `bootstrap/app.go` | It is the framework's own extension point and covers routes, views, assets, migrations, commands, jobs, and services. A starter kit comes later. |
| Module path | `github.com/caskstack/skriveri` | Lowercase, as Go imports expect. It can move to a custom domain before 1.0. |
| Licence | MIT core | A paid Pro tier can follow, as a separate module. |
| Content storage | Flat files and a database, behind one interface | Flat files in Git are the main draw; a database suits larger sites. |
| Configuration storage | Always files | Blueprints, collections, and site settings belong in version control whichever content driver is in use. |
| Control panel | Inertia and React, pre-built and embedded | It matches what new Laravel Go applications ship with, and applications need no Node to install Skriveri. |
| Public site rendering | Laravel's HTML views plus Go helpers, first | The application's handlers stay in charge of routing. Inertia page support can follow. |
| Go version | 1.27 | Laravel Go's minimum. |
| Agent access | An MCP server in the MIT core, off by default and token-protected | Being operable by agents is the reason to choose Skriveri. Permissions per agent, approval workflows, and audit logs are left for a paid tier. |

## Package layout

```
skriveri.go        The package: Config, New, Register, From.            Built
store.go           Opening and closing the content store; Problems.    Built
service.go         The service layer (see below).                      Built
cp.go, cp_entries.go  The control panel's routes and handlers.         Built
commands.go        The skriveri:* console commands.                    Built
views/             Embedded HTML views (namespace "skriveri").         Built
dist/              The control panel's built bundle, committed.        Built
resources/         The control panel's React source.                   Built
content/           Entry, Collection, Blueprint, EntryQuery, and the   Built
                   built-in field types.
storage/           The repository interfaces and contract tests.       Built
storage/flatfile/  The flat-file driver and its in-memory index.       Built
storage/database/  The database driver and its migrations.             Planned
```

## The service layer (Built)

Methods on `*skriveri.CMS` are the one API to content. The control panel's handlers and the console commands call them and nothing else, and the MCP server will too, so a rule added there holds everywhere:

- Reading: `Collections`, `Collection`, `Blueprint` (a collection's blueprint; an empty one when its file is missing, which `Problems` reports), `Schema` (JSON Schema of an entry's data), `DefaultQuery` (the collection's sort, or newest first for a dated collection), `Entries`, `CountEntries`, `SearchEntries`, `Entry`, `EntryBySlug`.
- Writing: `SaveEntry` checks the slug, status, and date, drops empty values (`null`, `""`, `[]` mean "no value", so a required field rejects them), and validates and normalises the data with `Blueprint.Validate`. It returns every problem at once as a `*content.ValidationError` naming the collection, entry, and blueprint, and storage errors such as `*storage.SlugTakenError` unchanged. An entry can't move between collections. `DeleteEntry`, and `CreateCollection`, which never overwrites (`ErrExists`).
- `Problems`, `Store`, `FieldTypes`, `Close`.

`SearchEntries` matches the title or slug ignoring case. The query language has only a case-sensitive `contains`, so search filters a collection's matching entries in memory for now.

Console commands (`skriveri:collections`, `entries`, `entry`, `schema`, `doctor`, `make:collection`) print tables, and stable JSON with `--json`, in the control panel contract's shapes.

## Configuration and the store's lifecycle (Built)

- `Register` reads `SKRIVERI_CONTENT_PATH` (default `content`, resolved against `config.App.BasePath` when relative) and `SKRIVERI_WATCH` (default on), and fails the application's start for what it can check without opening anything: an empty path, a path that is a file, an invalid field type in `Config.FieldTypes`. Each call builds a fresh field type registry, so `Register` stays repeatable.
- The store opens lazily, on the first call that reads content, under a mutex, so it opens once per `CMS` value however many goroutines ask, and an application that never reads content (most tests) opens no watcher. A failed open is returned with the path and setting to fix, and the next call tries again.
- `Config.Store` supplies a store instead, which Skriveri never closes. This is the seam where a driver setting will choose the database driver.
- Laravel Go gives packages no shutdown hook of their own, and `App.Close` closes only the framework's resources. Skriveri registers a tick, `skriveri:close-store`, with `RunOnShutdown` and an interval so long it never runs otherwise, so the watcher closes when a server, queue worker, or long-running command stops. One-off commands don't run ticks and simply exit. Code that builds an application by hand, as tests do, calls `(*CMS).Close`.

## The control panel (Built)

The panel is an Inertia application of its own, separate from any Inertia frontend the host application has:

- Its routes join the application's `web` group under `SKRIVERI_CP_PATH` (`/cp` by default), so they get sessions, encrypted cookies, and CSRF protection.
- The route group adds its own `inertia.Middleware` with the root view `skriveri::cp` and the root element id `skriveri`. When the application has Inertia middleware too, the panel's runs inside it and replaces its root view and shared props for the panel's routes only.
- The React source in `resources/js` builds with Vite to `dist/app.js` and `dist/style.css`. `dist/` is committed and embedded, and Laravel serves it at `/vendor/skriveri/`.
- Its look is one set of CSS variables in `resources/css/app.css` that follow the system's colour scheme: cool paper, blue-black ink, and one ink-blue accent. Its typefaces are Bricolage Grotesque for the wordmark and page titles, Instrument Sans for the interface, and Geist Mono for code. The font files are in `resources/fonts`, built into `dist/`, so the panel asks no font host for them. All three are under the SIL Open Font License, and each licence sits beside the files.

Two consequences to keep in mind:

- **Asset version.** The panel leaves `inertia.Middleware.Version` unset, so it reports the application's own Vite manifest hash. An application's Inertia middleware checks each visit's version before the panel's runs, so the two must agree; a different panel version would turn every panel navigation into a full page load. Asset URLs carry a content hash, so browsers still fetch a new bundle after an upgrade.
- **Sign-in.** A gate middleware runs first on the panel's route group, so it covers every panel route, and before the panel's Inertia work. `Config.Authorize` decides who may use the panel. When it is nil, the panel is open in the `local` environment (`config.App.Env`) and answers `403` in every other, like Laravel's first-party dashboards. When it is set, a guest fails with `auth.ErrUnauthenticated` (a redirect to the route named `login`, or a `401` without one, exactly as `auth.Authenticate` answers), and a signed-in user for whom `Authorize` returns false gets a `403`; an error from it fails the request. The gate checks for a guest with `auth.ID` rather than adding `auth.Authenticate`, which panics in an application without `auth.Session`. A refused Inertia visit answers `409` with `X-Inertia-Location`, so the browser reloads the page in full and shows the login or error page rather than the panel's client trying to render one of the application's pages. Panel pages receive a `user` prop with the signed-in user's `id` (from `auth.ID`); the framework has no generic way to read a name or email from an application's user type, so the panel shows nothing more yet. The assets under `/vendor/skriveri/` stay public.
- **Pages.** The routes, pages, and props are fixed by [control-panel-contract.md](control-panel-contract.md). Saves take a JSON body, decoded with exact numbers so integer fields keep their value (the browser itself holds integers exactly only up to 2^53). A failed save redirects back with errors keyed `slug`, `status`, `date`, or `data.<field>` in the session, as the framework's validation does, but without flashing the submitted input as old input: Inertia keeps the form's state itself, and an entry's body can exceed what a cookie session holds. JSON clients get a `422`. Successful saves and deletes flash a `success` message with `inertia.Flash`. A relationship field offers at most 500 entries to pick from until the contract gains a search endpoint.

## Content model (Built)

- **Collection**: a named set of entries (`blog`, `pages`), with a route pattern and a blueprint.
- **Blueprint**: the fields an entry has, defined in YAML under the application's `content/blueprints/`.
- **Entry**: an id (ULID), collection, slug, status, date, and a map of field values.
- **Field type**: validates, stores, and presents one kind of value. The first set: text, textarea, markdown, toggle, select, date, integer, slug, entries (relationship), and assets. Applications add more through `Config.FieldTypes`.

## Storage (Flat files built; database planned)

Everything reads and writes content through repository interfaces, never files or SQL directly:

```go
type EntryRepository interface {
    Find(ctx context.Context, id string) (*Entry, error)
    Query(ctx context.Context, q EntryQuery) ([]*Entry, error)
    Save(ctx context.Context, e *Entry) error
    Delete(ctx context.Context, id string) error
}
```

- `EntryQuery` is a small, closed set of operations (where, where-in, order, limit, status, date, taxonomy) that both drivers must support. No raw SQL.
- **Flat-file driver**: Markdown files with YAML front matter. An in-memory index is built at startup and kept fresh by watching the directory, so a `git pull` shows up without a restart.
- **Database driver**: one `entries` table with the common columns and a JSON column for field values, so editing a blueprint needs no migration. PostgreSQL and SQLite first.
- One contract test suite runs against both drivers, including a file to database to file round trip.
- `skriveri:export` and `skriveri:import` commands move content between drivers.

## Order of work

1. Package skeleton and control panel shell. **Done.**
2. Control panel sign-in and authorization. **Done.**
3. Content types, the repository interfaces, and the contract test suite. **Done.**
4. Flat-file driver with its index. **Done.**
5. Collections and entries in the control panel: list, create, edit, delete, with the first field types; the service layer and console commands. **Done.**
6. Database driver, passing the same contract tests; export and import commands.
7. Public rendering helpers and a starter kit.
8. The MCP server: list collections and blueprints; read, search, create, update, and delete entries.
9. Later: taxonomies, assets, globals, revisions, roles, and multi-site.

## Tracking Laravel Go

Laravel Go is in beta and its APIs may change before 1.0. Skriveri pins a specific `go.laravel.com` version in `go.mod`, and each upgrade follows the `docs/upgrade.md` bundled with the new release.
