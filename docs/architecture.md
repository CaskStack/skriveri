# Skriveri architecture

Skriveri is a CMS for Laravel Go in the way Statamic is a CMS for Laravel PHP: a package an application installs, which brings a content model, a storage layer, a control panel, public rendering helpers, and an MCP server for agents.

This document records the decisions, how the pieces fit, what is built, its known limits, and what comes next. Everything described below is **Built** unless it is listed under [What's next](#whats-next).

## Decisions

| Decision | Choice | Why |
| --- | --- | --- |
| Shape | A Laravel Go package (`laravel.Package`), installed with `go get` and one line in `bootstrap/app.go` | It is the framework's own extension point and covers routes, views, assets, migrations, commands, jobs, and services. A starter kit comes later. |
| Module path | `github.com/caskstack/skriveri` | Lowercase, as Go imports expect. It can move to a custom domain before 1.0. |
| Licence | MIT core | A paid Pro tier can follow, as a separate module. |
| Content storage | Flat files and a database, behind one interface, chosen by `SKRIVERI_DRIVER` | Flat files in Git are the main draw; a database suits larger sites. |
| Configuration storage | Always files | Blueprints, collections, and site settings belong in version control whichever content driver is in use. |
| Control panel | Inertia and React, pre-built and embedded | It matches what new Laravel Go applications ship with, and applications need no Node to install Skriveri. |
| Public site rendering | Laravel's HTML views plus Go helpers, with Inertia page handlers too | The application's handlers stay in charge of routing. |
| Go version | 1.27 | Laravel Go's minimum. |
| Agent access | An MCP server in the MIT core, off by default over HTTP and token-protected | Being operable by agents is the reason to choose Skriveri. Permissions per agent, approval workflows, and audit logs are left for a paid tier. |

## Package layout

```
skriveri.go          The package: Config, New, Register, From; driver settings.
store.go             Opening and closing the content store; Problems.
service.go           The service layer (see below).
present.go           Content in the control panel contract's JSON shapes.
cp.go, cp_entries.go The control panel's routes, gate, and handlers.
cp_messages.go       The panel's validation messages, worded for people.
commands.go          The skriveri:* console commands.
commands_transfer.go skriveri:export and skriveri:import.
mcp.go               The MCP server's route and the skriveri:mcp command.
site.go              Public site handlers (Show, Index, ShowPage, IndexPage),
                     CMS.Routes, and the view functions.
site_entry.go        SiteEntry, the view model, and entry URLs.
site_service.go      Which entries the public site shows (Published).
markdown.go          Markdown rendering for the public site, cached.
mcp/                 The MCP server: tools, resources, errors, HTTP handler.
views/               Embedded HTML views (namespace "skriveri").
dist/                The control panel's built bundle, committed.
resources/           The control panel's React source.
content/             Entry, Collection, Blueprint, EntryQuery, and the
                     built-in field types.
storage/             The repository interfaces, Compose, and Copy.
storage/storagetest/ The contract tests both drivers pass.
storage/flatfile/    The flat-file driver and its in-memory index.
storage/database/    The database driver; migrations/ holds its migration.
```

## The service layer

Methods on `*skriveri.CMS` are the one API to content. The control panel's handlers, the console commands, the MCP server, and the public site helpers call them and nothing else, so a rule added there holds everywhere:

- Reading: `Collections`, `Collection`, `Blueprint` (a collection's blueprint; an empty one when its file is missing, which `Problems` reports), `Schema` (JSON Schema of an entry's data), `DefaultQuery` (the collection's sort, or newest first for a dated collection), `Entries`, `CountEntries`, `SearchEntries`, `Entry`, `EntryBySlug`.
- Public reading: `Published` and `PublishedBySlug` return only entries that are published and not dated in the future, by the application's clock.
- Writing: `SaveEntry` checks the slug, status, and date, drops empty values (`content.IsEmpty`: `null`, `""`, and `[]` mean "no value", so a required field rejects them), and validates and normalises the data with `Blueprint.Validate`. It returns every problem at once as a `*content.ValidationError` naming the collection, entry, and blueprint, and storage errors such as `*storage.SlugTakenError` unchanged. An entry can't move between collections. Creating an entry in a dated collection without a date dates it now, by the application's clock, in UTC; updating never adds a date. A save that changes nothing changes nothing: the flat-file driver compares what each version would write, not the file, so a hand-written file stays byte-identical and `updated_at` stays put, and the database driver compares the values. `ValidateEntry` runs the same checks without saving, and takes problems the caller found itself while reading its input (a date the MCP server or the panel could not parse), listing them among the attribute problems; so a caller that can't build the whole entry still reports everything wrong with it in one `*content.ValidationError`. `DeleteEntry`, and `CreateCollection`, which never overwrites (`ErrExists`) and takes the collection's route, checked as a collection file's is (`skriveri:make:collection --route`).
- `Problems`, `Store`, `FieldTypes`, `Close`, `MCPService`, `EntryURL`, `Markdown`.

`SearchEntries` matches the title or slug ignoring case. It sets the query's `Search` and hands the query to the store, which filters, counts, and pages, so the panel, the MCP server, and the console see the same results.

Every method takes a context. With the database driver the context must carry the application (a request's, command's, job's, or test client's), because the driver queries the database the context carries; the flat-file driver ignores it.

Console commands (`skriveri:collections`, `entries`, `entry`, `schema`, `doctor`, `make:collection`, `export`, `import`, `mcp`) print tables, and stable JSON with `--json`, in the control panel contract's shapes. `skriveri:entry` takes an entry's ID, or a collection and a slug. With `--json`, an error is JSON too, `{"error": {"code", "message", ...}}` on standard output, with a non-zero exit (2 for wrong arguments, 1 otherwise). An unknown collection's error lists the collections there are.

## Configuration and the store's lifecycle

- `Register` reads every `SKRIVERI_*` setting, and fails the application's start for what it can check without opening anything: an unknown `SKRIVERI_DRIVER`, a `SKRIVERI_DB_CONNECTION` that names no connection in `config.Database.Connections`, an empty content path, a content path that is a file, an invalid field type in `Config.FieldTypes`, and MCP settings such as a missing or short token. Each call builds a fresh field type registry and assigns its settings and lists, so `Register` stays repeatable.
- **Driver selection.** `SKRIVERI_DRIVER` is `flatfile` (the default) or `database`. With `flatfile`, the store is `flatfile.Open(SKRIVERI_CONTENT_PATH)`. With `database`, it is `database.NewStore(flatfile.Open(path, flatfile.WithoutEntries()), database.WithFieldTypes(...), database.WithConnection(SKRIVERI_DB_CONNECTION))`: collections and blueprints from the files, entries from the database. `Config.Store` overrides both; Skriveri never closes a store it was given.
- **Migrations are always registered.** `Register` calls `app.Migrations(migrations.All...)` with either driver. Migrations only run when someone runs `migrate` (or a test uses `laraveltest.RefreshDatabase`), so an application with only flat files and no database is unaffected; one with a database gets an empty `skriveri_entries` table, and can switch to the database driver, and fill it with `skriveri:import`, without a code change.
- The store opens lazily, on the first call that reads content, under a mutex, so it opens once per `CMS` value however many goroutines ask, and an application that never reads content (most tests) opens no watcher. A failed open is returned with the path and setting to fix, and the next call tries again. Opening the database store touches no database: each query uses the context's.
- Laravel Go gives packages no shutdown hook of their own, and `App.Close` closes only the framework's resources. Skriveri registers a tick, `skriveri:close-store`, with `RunOnShutdown` and an interval so long it never runs otherwise, so the watcher closes when a server, queue worker, or long-running command stops. Closing needs no context, so it is the same for both drivers. One-off commands don't run ticks and simply exit. Code that builds an application by hand, as tests do, calls `(*CMS).Close`.
- `Problems` lists files the store could not read (with the database driver, only collection and blueprint files: entry files are not read), collections whose blueprint is missing, a store that cannot open, and with the database driver a database Skriveri cannot use, found by counting one collection's entries, with a hint to run `migrate`. Each problem has a kind: `unreadable` (the file was skipped and is not on the site), `invalid` (the file was loaded and is still shown, but has values its blueprint doesn't allow), or `missing` (the content directory does not exist, so there is no content; the message names the path and says to run from the application's directory or set `APP_BASE_PATH` or `SKRIVERI_CONTENT_PATH`). `skriveri:mcp` also writes that as a one-line warning on standard error when it starts. Paths inside the application's base path are relative to it. The dashboard, `skriveri:doctor`, and the `content_problems` tool all show them.

## The control panel

The panel is an Inertia application of its own, separate from any Inertia frontend the host application has:

- Its routes join the application's `web` group under `SKRIVERI_CP_PATH` (`/cp` by default), so they get sessions, encrypted cookies, and CSRF protection.
- The route group adds its own `inertia.Middleware` with the root view `skriveri::cp` and the root element id `skriveri`. When the application has Inertia middleware too, the panel's runs inside it and replaces its root view and shared props for the panel's routes only.
- The React source in `resources/js` builds with Vite to `dist/app.js` and `dist/style.css`. `dist/` is committed and embedded, and Laravel serves it at `/vendor/skriveri/`.
- **Resilience.** The shared props never fail: when the collections can't be read (the store can't open, say), `nav` is empty. The dashboard then lists the open error, or a database that isn't migrated, among its problems, with counts of zero, so the panel explains what to fix instead of answering `500`. The collection and entry pages redirect there, with an error flash, when the content can't be read.

Consequences to keep in mind:

- **Asset version.** The panel leaves `inertia.Middleware.Version` unset, so it reports the application's own Vite manifest hash. An application's Inertia middleware checks each visit's version before the panel's runs, so the two must agree; a different panel version would turn every panel navigation into a full page load. Asset URLs carry a content hash, so browsers still fetch a new bundle after an upgrade.
- **Sign-in.** A gate middleware runs first on the panel's route group, so it covers every panel route, and before the panel's Inertia work. `Config.Authorize` decides who may use the panel. When it is nil, the panel is open in the `local` environment (`config.App.Env`) and answers `403` in every other, like Laravel's first-party dashboards. When it is set, a guest fails with `auth.ErrUnauthenticated` (a redirect to the route named `login`, or a `401` without one, exactly as `auth.Authenticate` answers), and a signed-in user for whom `Authorize` returns false gets a `403`; an error from it fails the request. The gate checks for a guest with `auth.ID` rather than adding `auth.Authenticate`, which panics in an application without `auth.Session`. A refused Inertia visit answers `409` with `X-Inertia-Location`, so the browser reloads the page in full and shows the login or error page rather than the panel's client trying to render one of the application's pages. Panel pages receive a `user` prop with the signed-in user's `id` (from `auth.ID`); the framework has no generic way to read a name or email from an application's user type, so the panel shows nothing more yet. The assets under `/vendor/skriveri/` stay public.
- **Pages.** The routes, pages, and props are fixed by [control-panel-contract.md](control-panel-contract.md). Saves take a JSON body, decoded with exact numbers so integer fields keep their value (the browser itself holds integers exactly only up to 2^53). A failed save redirects back with errors keyed `slug`, `status`, `date`, or `data.<field>` in the session, as the framework's validation does, but without flashing the submitted input as old input: Inertia keeps the form's state itself, and an entry's body can exceed what a cookie session holds. Messages are worded for people from the failed rule and the field's config (`cp_messages.go`, using `content.FieldError`'s `Params`); the MCP server, the console, and the Go API keep the precise messages. JSON clients get a `422`. Successful saves and deletes flash a `success` message with `inertia.Flash`. A relationship field offers at most 500 entries to pick from until the contract gains a search endpoint.

## Content model

- **Collection**: a named set of entries (`blog`, `pages`), with a route pattern, a default sort, and a blueprint.
- **Blueprint**: the fields an entry has, defined in YAML under the application's `content/blueprints/`.
- **Entry**: an id (ULID), collection, slug, status, date, and a map of field values.
- **Field type**: validates, stores, and presents one kind of value: text, textarea, markdown, toggle, select, date, integer, slug, entries (relationship), and assets (paths). Applications add more through `Config.FieldTypes`.

## Storage

Everything reads and writes content through repository interfaces, never files or SQL directly:

```go
type EntryRepository interface {
    Find(ctx context.Context, id string) (*Entry, error)
    FindBySlug(ctx context.Context, collection, slug string) (*Entry, error)
    Query(ctx context.Context, q EntryQuery) ([]*Entry, error)
    Count(ctx context.Context, q EntryQuery) (int, error)
    Save(ctx context.Context, e *Entry) error
    Delete(ctx context.Context, id string) error
}
```

- `EntryQuery` is a small, closed set of operations (where, where-in, contains, comparisons, order, limit, offset, status, and search) that both drivers support exactly. No raw SQL. `Search` is one phrase, trimmed and lowercased with `strings.ToLower`, matched as a substring of the string values of `SearchFields` (the slug and `title` by default); lists, numbers, and times never match. `EntryQuery.Apply` is the reference evaluator: the contract suite's query matrix runs every operator over every kind of stored value, odd ones included, and compares each driver's `Query` and `Count` with it.
- **Flat-file driver**: Markdown files with YAML front matter. An in-memory index is built when the store opens and kept fresh by watching the directory, so a `git pull` shows up without a restart. Opening never creates the root directory: a missing root is an empty store, reported as `missing`, so an application started from the wrong directory says so instead of quietly creating an empty `content/` there. The first save creates the directories it needs. While the root is missing the watcher watches the nearest directory above it, and starts watching the root once it appears, whoever creates it; if the root is removed, the store empties and waits for it again. A file without an `id` or timestamps gets them written back in exactly the canonical form a save writes; that form wins over keeping the front matter's comments and key order.
- **Database driver**: one `skriveri_entries` table with the common columns and a JSON column for field values, so editing a blueprint needs no migration. SQLite, PostgreSQL, MySQL 8, and MariaDB 10.11+ are tested. Text columns compare byte-wise (`C` on PostgreSQL, `utf8mb4_0900_bin` on MySQL, `utf8mb4_nopad_bin` on MariaDB), as Go does.
  - **Queries run in SQL.** Conditions and orders on attributes, and on data fields of the built-in field types and keys the blueprint doesn't define, translate to each database's JSON functions; then ordering, limit, offset, and `Count` run in SQL and only the page is read. Numbers compare as numbers within ±2^53; lists match `contains`, `eq`, and `in` element by element; dates compare as Skriveri writes them (`YYYY-MM-DDTHH:MM:SSZ`, which sorts as time). Comparisons across kinds, and orders over mixed kinds, follow the evaluator's rules.
  - **Search** uses a `search` column, maintained on save, holding each top-level string of `data` lowercased in Go; SQL tests it byte-wise (`instr`, `strpos`, or `instr` on binary), so case folding is Go's on every database and `%` and `_` are plain characters. A migration adds the column and fills it for existing entries.
  - **The in-memory fallback.** SQL is exact only on values in the form Skriveri writes them. Before a query on data fields, one probe query looks for an entry it could select whose fields aren't in that form (a fractional number in an integer field, a date in another form, a list with a non-string item, a number beyond ±2^53, and so on, typically after a blueprint change or a hand edit). If it finds one, that query loads the rows the rest of its SQL selects and finishes in memory with the evaluator. So do queries on a field type the application registered, queries comparing a field with a value of another kind (a time with a text field), and orders by a list field. A test observer (`WithPlanObserver`) checks which path a query took.
- `storage.Compose` joins a configuration store (flat files with `WithoutEntries`) with any entry repository; the database driver's `NewStore` is built on it.
- One contract test suite (`storage/storagetest`) runs against both drivers, and the database driver's tests include a file to database to file round trip.
- `storage.Copy` copies blueprints, collections, and entries between any two stores, keeping IDs, slugs, statuses, dates, data, and `created_at`; `updated_at` becomes the time of the copy. `skriveri:export` copies the active store into a flat-file directory; `skriveri:import` copies a flat-file directory into the active store, after a plan that counts created, updated, and unchanged entries (`--dry-run` stops there) and refuses, changing nothing, when an entry's slug is taken by an entry the source doesn't have. When either side is the active content directory, its collection and blueprint files are left as they are written.

## Public site rendering

The application declares its content routes in `routes/web.go` with handlers Skriveri provides: `Show` and `Index` render the application's HTML views with a `ShowData` or `IndexData` (`SiteEntry` values with URLs, titles, rendered Markdown, and related entries), and `ShowPage` and `IndexPage` render Inertia pages. They show only public entries. `(*CMS).Routes` mounts `Show` and `Index` for every collection whose route has `{slug}`. Laravel matches routes before it serves `public/`, so when no entry matches, `Show` serves the file from `public/` that its route hides (such as `/robots.txt` under `/{slug}`). `Index` and `IndexPage` answer `404` past the last page. View functions (`skriveriEntries`, `skriveriEntry`, `skriveriMarkdown`) read content from any view, through the render's context. Markdown renders with goldmark, without raw HTML unless `SKRIVERI_MARKDOWN_UNSAFE_HTML` is on, into a bounded cache keyed by the entry, field, and source. See [rendering.md](rendering.md).

## The MCP server

The `mcp` package builds a Model Context Protocol server on the service layer (the `mcp.Service` interface, which `(*CMS).MCPService` returns): tools to list collections, get a collection with its blueprint and JSON Schema, list, search, and get entries, create, update, and delete entries, and list content problems, and two resources. Tool errors are structured (`validation_failed`, `slug_taken`, and so on) and say what to fix. The `skriveri:mcp` command serves it over standard input and output; when `SKRIVERI_MCP_ENABLED` is on, a bare route serves it over Streamable HTTP, statelessly, behind a bearer token of at least 32 characters, with a rate limit, a body limit, and a timeout. A read-only mode leaves out the write tools. See [agents.md](agents.md).

## Known limits

- **Search is a substring test, not full-text search.** One phrase, case-insensitive, over the slug and title; no ranking, stemming, or per-word matching. The flat-file driver scans its in-memory index; the database driver scans the collection's rows in SQL (no full-text index), which is fast for tens of thousands of entries per collection.
- **Database queries fall back to memory** on stored values not in Skriveri's form, on fields of application-registered types, and on orders by list fields (see Storage). Such a query reads every row its SQL part selects. Data fields have no indexes.
- **The search column needs `migrate`** after upgrading; until it runs, the database driver's saves and searches fail with an unknown-column error, and `Problems`, which counts entries without searching, does not notice.
- **`cms.Routes` needs a restart** to pick up a new collection or a changed collection route; entries need none. It replaces hand-written routes for the same collection rather than adding to them: an application that has both stops at startup with a route pattern conflict.
- **Relationship fields** offer at most 500 entries in the panel.
- **Not yet:** asset uploads (assets are paths), taxonomies, globals, revisions, roles and per-user permissions, and multi-site.

## What's built

1. Package skeleton, the control panel shell, sign-in and authorization.
2. Content types, the repository interfaces, and the contract test suite.
3. The flat-file driver with its index and watcher.
4. Collections and entries in the control panel (list, search, create, edit, delete) with every built-in field type; the service layer and console commands.
5. The database driver, passing the same contract tests on SQLite and PostgreSQL; driver selection; export and import.
6. Public rendering: handlers, the view model, view functions, Inertia page handlers, and `cms.Routes`.
7. The MCP server over stdio and HTTP.

## What's next

1. A starter kit: an application with Skriveri, a site theme, and example content.
2. Asset uploads and an asset browser in the panel.
3. A search endpoint for relationship fields.
4. Full-text search (PostgreSQL `tsvector`, MySQL `FULLTEXT`, SQLite FTS5) behind the same `Search` field, and indexes on often-queried data fields.
5. Taxonomies, globals, revisions, roles, and multi-site.

## Tracking Laravel Go

Laravel Go is in beta and its APIs may change before 1.0. Skriveri pins a specific `go.laravel.com` version in `go.mod`, and each upgrade follows the `docs/upgrade.md` bundled with the new release.
