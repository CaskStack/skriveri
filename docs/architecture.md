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
cp.go              The control panel's routes and handlers.            Built
views/             Embedded HTML views (namespace "skriveri").         Built
dist/              The control panel's built bundle, committed.        Built
resources/         The control panel's React source.                   Built
content/           Entry, Collection, Blueprint, EntryQuery types.     Planned
storage/           The repository interfaces and contract tests.       Planned
storage/flatfile/  The flat-file driver and its in-memory index.       Planned
storage/database/  The database driver and its migrations.             Planned
fieldtypes/        The built-in field types.                           Planned
```

## The control panel (Built)

The panel is an Inertia application of its own, separate from any Inertia frontend the host application has:

- Its routes join the application's `web` group under `SKRIVERI_CP_PATH` (`/cp` by default), so they get sessions, encrypted cookies, and CSRF protection.
- The route group adds its own `inertia.Middleware` with the root view `skriveri::cp` and the root element id `skriveri`. When the application has Inertia middleware too, the panel's runs inside it and replaces its root view and shared props for the panel's routes only.
- The React source in `resources/js` builds with Vite to `dist/app.js` and `dist/style.css`. `dist/` is committed and embedded, and Laravel serves it at `/vendor/skriveri/`.

Two consequences to keep in mind:

- **Asset version.** The panel leaves `inertia.Middleware.Version` unset, so it reports the application's own Vite manifest hash. An application's Inertia middleware checks each visit's version before the panel's runs, so the two must agree; a different panel version would turn every panel navigation into a full page load. Asset URLs carry a content hash, so browsers still fetch a new bundle after an upgrade.
- **Sign-in.** A gate middleware runs first on the panel's route group, so it covers every panel route, and before the panel's Inertia work. `Config.Authorize` decides who may use the panel. When it is nil, the panel is open in the `local` environment (`config.App.Env`) and answers `403` in every other, like Laravel's first-party dashboards. When it is set, a guest fails with `auth.ErrUnauthenticated` (a redirect to the route named `login`, or a `401` without one, exactly as `auth.Authenticate` answers), and a signed-in user for whom `Authorize` returns false gets a `403`; an error from it fails the request. The gate checks for a guest with `auth.ID` rather than adding `auth.Authenticate`, which panics in an application without `auth.Session`. A refused Inertia visit answers `409` with `X-Inertia-Location`, so the browser reloads the page in full and shows the login or error page rather than the panel's client trying to render one of the application's pages. Panel pages receive a `user` prop with the signed-in user's `id` (from `auth.ID`); the framework has no generic way to read a name or email from an application's user type, so the panel shows nothing more yet. The assets under `/vendor/skriveri/` stay public.

## Content model (Planned)

- **Collection**: a named set of entries (`blog`, `pages`), with a route pattern and a blueprint.
- **Blueprint**: the fields an entry has, defined in YAML under the application's `content/blueprints/`.
- **Entry**: an id (ULID), collection, slug, status, date, and a map of field values.
- **Field type**: validates, stores, and presents one kind of value. The first set: text, textarea, markdown, toggle, select, date, integer, slug, entries (relationship), and assets.

## Storage (Planned)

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
3. Content types, the repository interfaces, and the contract test suite.
4. Flat-file driver with its index.
5. Collections and entries in the control panel: list, create, edit, delete, with the first field types.
6. Database driver, passing the same contract tests; export and import commands.
7. Public rendering helpers and a starter kit.
8. The MCP server: list collections and blueprints; read, search, create, update, and delete entries.
9. Later: taxonomies, assets, globals, revisions, roles, and multi-site.

## Tracking Laravel Go

Laravel Go is in beta and its APIs may change before 1.0. Skriveri pins a specific `go.laravel.com` version in `go.mod`, and each upgrade follows the `docs/upgrade.md` bundled with the new release.
