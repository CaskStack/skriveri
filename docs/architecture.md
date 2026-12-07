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
| Assets | Files on a Laravel Go storage disk (`public` by default), through the framework's `storage` package; entries hold paths | The framework already abstracts local and S3 disks and serves public disks at `/storage`, so Skriveri needs no file interface or route of its own. Paths keep content files plain and portable. |
| Agent access | An MCP server in the MIT core, off by default over HTTP and token-protected, acting with one role (`SKRIVERI_MCP_ROLE`) when set | Being operable by agents is the reason to choose Skriveri. Permissions per agent (per token), approval workflows, and audit logs are left for a paid tier. |
| Users | The application's own; `Config.User` describes the signed-in one (ID, name, email, role handles, super) | Laravel Go applications already have users and sign-in. Skriveri has no user table, so it works with any user model and either driver. |
| Roles | A file, `content/roles.yaml`, whichever driver stores entries; a closed list of permissions | Roles are configuration, so they belong in Git with blueprints. A closed list can be checked (`skriveri:doctor`, `skriveri:permissions`) and described to agents. |
| Enforcement | In the service layer, against the actor in the context (`skriveri.WithActor`); no actor means unrestricted | One check covers the panel, the MCP server, and Go callers. Console commands, the public site, and application code that sets no actor keep working as before, and a missing `Config.User` leaves the panel as it was. |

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
commands_assets.go   skriveri:assets, skriveri:asset:add, skriveri:asset:delete.
commands_roles.go    skriveri:roles, skriveri:permissions, skriveri:make:role.
service_globals.go   Globals in the service layer; cp_globals.go, site_globals.go,
                     commands_globals.go, and mcp_globals.go use them.
roles.go             Users, actors, roles.yaml, and the permission checks.
assets.go            The assets service: listing, uploads, folders, references.
cp_assets.go         The panel's asset browser and its JSON endpoints.
taxonomies.go        The taxonomy service: taxonomies, terms, counts, rename.
cp_taxonomies.go     The panel's term pages and the term search endpoint.
commands_taxonomies.go skriveri:taxonomies, terms, make:taxonomy, term:rename.
site_terms.go        Term pages and indexes, SiteTerm, and the term view functions.
mcp_taxonomies.go    The taxonomy half of the MCP service.
mcp.go               The MCP server's route and the skriveri:mcp command.
site.go              Public site handlers (Show, Index, ShowPage, IndexPage),
                     CMS.Routes, and the view functions.
site_entry.go        SiteEntry, the view model, and entry URLs.
site_service.go      Which entries the public site shows (Published).
markdown.go          Markdown rendering for the public site, cached.
mcp/                 The MCP server: tools (assets.go: the asset tools;
                     taxonomies.go: the term tools),
                     resources, errors, HTTP handler.
views/               Embedded HTML views (namespace "skriveri").
dist/                The control panel's built bundle, committed.
resources/           The control panel's React source.
content/             Entry, Collection, Blueprint, EntryQuery, the
                     built-in field types, and the asset rules (names,
                     paths, types, signatures, AssetError), roles and
                     permissions (Role, PermissionSet, ForbiddenError).
storage/             The repository interfaces, Compose, and Copy.
storage/storagetest/ The contract tests both drivers pass.
storage/flatfile/    The flat-file driver and its in-memory index.
storage/database/    The database driver; migrations/ holds its migration.
```

## The service layer

Methods on `*skriveri.CMS` are the one API to content. The control panel's handlers, the console commands, the MCP server, and the public site helpers call them and nothing else, so a rule added there holds everywhere:

- Reading: `Collections`, `Collection`, `Blueprint` (a collection's blueprint; an empty one when its file is missing, which `Problems` reports), `Schema` (JSON Schema of an entry's data), `DefaultQuery` (the collection's sort, or newest first for a dated collection), `Entries`, `CountEntries`, `SearchEntries`, `Entry`, `EntryBySlug`, `LookupEntries` (a collection's entries by ID, at most 100; an ID with no entry in the collection is nil).
- Public reading: `Published` and `PublishedBySlug` return only entries that are published and not dated in the future, by the application's clock.
- Writing: `SaveEntry` checks the slug, status, and date, drops empty values (`content.IsEmpty`: `null`, `""`, and `[]` mean "no value", so a required field rejects them), and validates and normalises the data with `Blueprint.Validate`. It returns every problem at once as a `*content.ValidationError` naming the collection, entry, and blueprint, and storage errors such as `*storage.SlugTakenError` unchanged. An entry can't move between collections. Creating an entry in a dated collection without a date dates it now, by the application's clock, in UTC; updating never adds a date. A save that changes nothing changes nothing: the flat-file driver compares what each version would write, not the file, so a hand-written file stays byte-identical and `updated_at` stays put, and the database driver compares the values. `ValidateEntry` runs the same checks without saving, and takes problems the caller found itself while reading its input (a date the MCP server or the panel could not parse), listing them among the attribute problems; so a caller that can't build the whole entry still reports everything wrong with it in one `*content.ValidationError`. `DeleteEntry`, and `CreateCollection`, which never overwrites (`ErrExists`) and takes the collection's route, checked as a collection file's is (`skriveri:make:collection --route`).
- Assets: `AssetsAvailable`, `Assets` (a folder's folders and files, hiding dot-names), `Asset`, `LookupAssets` (at most 100 paths; unknown or invalid ones are nil), `StoreAsset` and `StoreAssets`, `CreateAssetFolder`, `DeleteAsset`, `DeleteAssetFolder` (only when empty, dot-files aside), `AssetReferences` (the entries whose fields name a path), and `AssetURL`. Every path is checked with `content.CheckAssetPath` (relative, no `.`, `..`, or dot-prefixed segment, no backslash) and every name with `content.CheckAssetName` (one segment, no leading dot) before the disk is touched; refusals are `*content.AssetError` values with a code (`asset_path_invalid`, `asset_not_found`, `asset_type_not_allowed`, `asset_too_large`, `folder_not_empty`, `assets_unavailable`), the field, the path, and for types the allowed extensions. `StoreAssets` checks every file first (an allowed extension, the size limit, content that matches its extension by magic bytes for images, PDF, audio, and video) and stores none when any fails (`*content.AssetUploadError`). Names are made safe (lowercase, accents folded, spaces to hyphens) and never overwrite: a taken name, file or folder, gets `-2`, `-3`, and so on, chosen under a mutex on the `CMS`.
- Globals: `Globals`, `Global`, `GlobalSchema`, `SaveGlobal`, `UpdateGlobal`, `ValidateGlobal`, and `CreateGlobal`; see [Globals](#globals).
- Roles: `Roles`, `Role`, `SaveRole` (needs `super` when an actor is set), `Permissions` (every valid permission for the current collections), and `Allow`/`Can` (whether the context's actor has a permission).
- `Problems`, `Store`, `FieldTypes`, `Close`, `MCPService`, `EntryURL`, `Markdown`.

**Permissions.** A call acts for the actor in its context (`WithActor`, `ActorFrom`): the panel puts the `Config.User` user there, and the MCP server an actor with the `SKRIVERI_MCP_ROLE` role. A context without an actor is unrestricted, which keeps console commands, the public site (`Published`, `AssetURL`), and application code as they were. An actor's permissions are those of its roles in `roles.yaml` (`super` on the user, or the `super` permission, allows everything). The checks are the first thing each method does: `Collections` leaves out collections the actor can't view; `Collection`, `Blueprint`, `Entries`, `CountEntries` (and so `SearchEntries`), `EntryBySlug`, `Entry`, and `LookupEntries` need `view`; `SaveEntry` and `ValidateEntry` need `create` for a new entry or `edit` for an existing one, and also `publish` when the entry is published before or after the save (a new entry without a status counts as published, as storage stores it), checked before validation; `DeleteEntry` needs `delete`; `CreateCollection` and `CreateGlobal` need `super`; `Globals` leaves out the global sets the actor can't view, `Global` and `GlobalSchema` need `view <set> globals` (or `view globals`), and `SaveGlobal`, `UpdateGlobal`, and `ValidateGlobal` need `edit <set> globals` (or `edit globals`), which implies view. The asset methods need `view assets`, `upload assets` (and `manage asset folders` to upload into a folder that doesn't exist), `delete assets`, or `manage asset folders`. `Problems` returns nothing to an actor without `view problems`. A refusal is a `*content.ForbiddenError` (aliased `skriveri.ForbiddenError`) with the code `forbidden`, the permission that was missing, and the collection and action. `roles.yaml` is reread when its modification time or size changes. An unknown role handle allows nothing and is logged once; a role's unknown permission or collection allows nothing and is a problem of kind `invalid`; an unreadable `roles.yaml` makes every actor's call fail (closed) and is a problem of kind `unreadable`.

`SearchEntries` matches the title or slug ignoring case. It sets the query's `Search` and hands the query to the store, which filters, counts, and pages, so the panel, the MCP server, and the console see the same results.

Every method takes a context. With the database driver the context must carry the application (a request's, command's, job's, or test client's), because the driver queries the database the context carries; the flat-file driver ignores it.

Console commands (`skriveri:collections`, `entries`, `entry`, `schema`, `doctor`, `make:collection`, `export`, `import`, `mcp`, `assets`, `asset:add`, `asset:delete`, `roles`, `permissions`, `make:role`, `taxonomies`, `terms`, `make:taxonomy`, `term:rename`, `globals`, `global`, `global:set`, `make:global`) print tables, and stable JSON with `--json`, in the control panel contract's shapes. `skriveri:entry` takes an entry's ID, or a collection and a slug. With `--json`, an error is JSON too, `{"error": {"code", "message", ...}}` on standard output, with a non-zero exit (2 for wrong arguments, 1 otherwise). An unknown collection's error lists the collections there are.

## Configuration and the store's lifecycle

- `Register` reads every `SKRIVERI_*` setting, and fails the application's start for what it can check without opening anything: an unknown `SKRIVERI_DRIVER`, a `SKRIVERI_DB_CONNECTION` that names no connection in `config.Database.Connections`, an empty content path, a content path that is a file, an invalid field type in `Config.FieldTypes`, and MCP settings such as a missing or short token, or an `SKRIVERI_MCP_ROLE` that isn't a role in `roles.yaml`. Each call builds a fresh field type registry and assigns its settings and lists, so `Register` stays repeatable.
- **Driver selection.** `SKRIVERI_DRIVER` is `flatfile` (the default) or `database`. With `flatfile`, the store is `flatfile.Open(SKRIVERI_CONTENT_PATH)`. With `database`, it is `database.NewStore(flatfile.Open(path, flatfile.WithoutEntries()), database.WithFieldTypes(...), database.WithConnection(SKRIVERI_DB_CONNECTION))`: collections and blueprints from the files, entries from the database. `Config.Store` overrides both; Skriveri never closes a store it was given.
- **Migrations are always registered.** `Register` calls `app.Migrations(migrations.All...)` with either driver. Migrations only run when someone runs `migrate` (or a test uses `laraveltest.RefreshDatabase`), so an application with only flat files and no database is unaffected; one with a database gets an empty `skriveri_entries` table, and can switch to the database driver, and fill it with `skriveri:import`, without a code change.
- The store opens lazily, on the first call that reads content, under a mutex, so it opens once per `CMS` value however many goroutines ask, and an application that never reads content (most tests) opens no watcher. A failed open is returned with the path and setting to fix, and the next call tries again. Opening the database store touches no database: each query uses the context's.
- Laravel Go gives packages no shutdown hook of their own, and `App.Close` closes only the framework's resources. Skriveri registers a tick, `skriveri:close-store`, with `RunOnShutdown` and an interval so long it never runs otherwise, so the watcher closes when a server, queue worker, or long-running command stops. Closing needs no context, so it is the same for both drivers. One-off commands don't run ticks and simply exit. Code that builds an application by hand, as tests do, calls `(*CMS).Close`.
- `Problems` lists files the store could not read (with the database driver, only collection and blueprint files: entry files are not read), collections and global sets whose blueprint is missing, global values that break their blueprint (kind `invalid`), roles that name a global set that doesn't exist, a store that cannot open, and with the database driver a database Skriveri cannot use, found by counting one collection's entries, with a hint to run `migrate`, and an assets disk that is missing from `config.Storage`, has no public URLs, or can't be listed (kind `unreadable`, path `storage disk <name>, directory <path>`). Each problem has a kind: `unreadable` (the file was skipped and is not on the site), `invalid` (the file was loaded and is still shown, but has values its blueprint doesn't allow), or `missing` (the content directory does not exist, so there is no content; the message names the path and says to run from the application's directory or set `APP_BASE_PATH` or `SKRIVERI_CONTENT_PATH`). `skriveri:mcp` also writes that as a one-line warning on standard error when it starts. Paths inside the application's base path are relative to it. The dashboard, `skriveri:doctor`, and the `content_problems` tool all show them.

## The control panel

The panel is an Inertia application of its own, separate from any Inertia frontend the host application has:

- Its routes join the application's `web` group under `SKRIVERI_CP_PATH` (`/cp` by default), so they get sessions, encrypted cookies, and CSRF protection.
- The route group adds its own `inertia.Middleware` with the root view `skriveri::cp` and the root element id `skriveri`. When the application has Inertia middleware too, the panel's runs inside it and replaces its root view and shared props for the panel's routes only.
- The React source in `resources/js` builds with Vite to `dist/app.js` and `dist/style.css`. `dist/` is committed and embedded, and Laravel serves it at `/vendor/skriveri/`.
- **Assets.** `GET {cp}/assets` is an Inertia page; the browser's other calls are JSON endpoints in a `Router.JSON()` group (browse, lookup, references, upload, delete, and folders), so even the framework's own refusals (`413`, `419`, `401`, `403`) answer JSON. Uploads are multipart (`files[]`), limited per route with `web.Limits`. They need the CSRF token like any other write: the panel's root view carries it in `<meta name="csrf-token">`, and fetch calls send it as `X-CSRF-TOKEN`. Errors are `{message, code, errors?}`, worded for people (`cp_messages.go`).
- **Resilience.** The shared props never fail: when the collections can't be read (the store can't open, say), `nav` is empty. The dashboard then lists the open error, or a database that isn't migrated, among its problems, with counts of zero, so the panel explains what to fix instead of answering `500`. The collection and entry pages redirect there, with an error flash, when the content can't be read.

Consequences to keep in mind:

- **Asset version.** The panel leaves `inertia.Middleware.Version` unset, so it reports the application's own Vite manifest hash. An application's Inertia middleware checks each visit's version before the panel's runs, so the two must agree; a different panel version would turn every panel navigation into a full page load. Asset URLs carry a content hash, so browsers still fetch a new bundle after an upgrade.
- **Sign-in.** A gate middleware runs first on the panel's route group, so it covers every panel route, and before the panel's Inertia work. `Config.Authorize` decides who may use the panel. When it is nil, the panel is open in the `local` environment (`config.App.Env`) and answers `403` in every other, like Laravel's first-party dashboards. When it is set, a guest fails with `auth.ErrUnauthenticated` (a redirect to the route named `login`, or a `401` without one, exactly as `auth.Authenticate` answers), and a signed-in user for whom `Authorize` returns false gets a `403`; an error from it fails the request. The gate checks for a guest with `auth.ID` rather than adding `auth.Authenticate`, which panics in an application without `auth.Session`. A refused Inertia visit answers `409` with `X-Inertia-Location`, so the browser reloads the page in full and shows the login or error page rather than the panel's client trying to render one of the application's pages. Panel pages receive a `user` prop: without `Config.User`, the signed-in user's `id` (from `auth.ID`), since the framework has no generic way to read a name or email from an application's user type; with it, the `id`, `name`, and `email` it returns, and a `can` prop saying what the user may do, from which the panel hides what they can't. After `Authorize`, the gate calls `Config.User` (an error fails the request) and puts the user in the request's context as the actor. A `*content.ForbiddenError` from the service layer answers `403`: the `Forbidden` Inertia page, or `{message, code: "forbidden", permission}` for JSON clients. The assets under `/vendor/skriveri/` stay public.
- **Pages.** The routes, pages, and props are fixed by [control-panel-contract.md](control-panel-contract.md). Saves take a JSON body, decoded with exact numbers so integer fields keep their value (the browser itself holds integers exactly only up to 2^53). A failed save redirects back with errors keyed `slug`, `status`, `date`, or `data.<field>` in the session, as the framework's validation does, but without flashing the submitted input as old input: Inertia keeps the form's state itself, and an entry's body can exceed what a cookie session holds. Messages are worded for people from the failed rule and the field's config (`cp_messages.go`, using `content.FieldError`'s `Params`); the MCP server, the console, and the Go API keep the precise messages. JSON clients get a `422`. Successful saves and deletes flash a `success` message with `inertia.Flash`. A relationship field searches its target collection through two JSON endpoints, `entries/search` and `entries/lookup`, built on `SearchEntries` and `LookupEntries`; the edit page sends only the entries a field already links to, so a collection of any size can be linked to.

## Content model

- **Collection**: a named set of entries (`blog`, `pages`), with a route pattern, a default sort, and a blueprint.
- **Blueprint**: the fields an entry has, defined in YAML under the application's `content/blueprints/`.
- **Entry**: an id (ULID), collection, slug, status, date, and a map of field values.
- **Field type**: validates, stores, and presents one kind of value: text, textarea, markdown, toggle, select, date, integer, slug, entries (relationship), assets (paths), and terms (term slugs). Applications add more through `Config.FieldTypes`.
- **Taxonomy** and **term**: see [Taxonomies](#taxonomies).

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
- `storage.Copy` copies blueprints, collections, taxonomies, global set definitions and values, stored terms, and entries between any two stores, keeping IDs, slugs, statuses, dates, data, and `created_at`; `updated_at` becomes the time of the copy. `skriveri:export` copies the active store into a flat-file directory; `skriveri:import` copies a flat-file directory into the active store, after a plan that counts created, updated, and unchanged entries (`--dry-run` stops there) and refuses, changing nothing, when an entry's slug is taken by an entry the source doesn't have. When either side is the active content directory, its collection, blueprint, taxonomy, and global set files are left as they are written. Both report the taxonomies, stored terms, and global sets with values they copied (`taxonomies`, `terms`, `globals` in `--json`).

## Globals

A global set holds site-wide values edited in one place, such as the site's name, its footer, or its social links.

- **Definition (configuration, always a file).** `content/globals/<handle>.yaml` holds the set's `title` and `blueprint`. The blueprint defaults to the set's own handle, so the `site` set uses `content/blueprints/site.yaml`, exactly as a collection's does; one blueprint per set, with the same field types and validation as entries. `storage.GlobalSetRepository` reads and writes definitions.
- **Values (content, switchable).** `storage.GlobalRepository` (`Find`, `All`, `Save`) holds them. A set with no values reads as empty data, never as an error; an undefined set is `storage.ErrNotFound` (kind `global set`). The repository checks only that the keys are handles; the service validates with the blueprint. The flat-file driver writes `content/globals/<handle>/values.yaml`: plain YAML, keys in blueprint order and then any others sorted, Markdown as a block string, and no timestamps (`UpdatedAt` is the file's modification time, which a save sets). A save that changes nothing writes nothing, and saving no values for a set that has none creates no file. Values for a set that isn't defined, and values that aren't a YAML mapping, are problems of kind `unreadable`. The database driver keeps one row per set in `skriveri_globals` (`handle` primary key, byte-wise collation; `data` JSON; `updated_at`), added by its own migration. `storage.Compose` takes the values from the configuration store unless `storage.WithGlobals` gives a repository, as the database driver's `NewStore` does.
- **Service.** `SaveGlobal` replaces every value and validates them as `SaveEntry` validates data: empty values are dropped, and every problem is returned at once as a `*content.ValidationError` whose `Global` names the set. `UpdateGlobal` changes only the fields it is given (nil clears one), which the console's `skriveri:global:set` and the MCP tool `update_global` use. `CreateGlobal` writes a definition and its blueprint and never overwrites.
- **Panel.** A "Globals" section in the sidebar lists the sets the user may view; `GET {cp}/globals/{global}` is a page per set with the entry editor's field components, and `PUT` saves every value. Without `edit` the page is read-only. The `can` prop has `globals`. See [control-panel-contract.md](control-panel-contract.md#globals).
- **Site.** `skriveriGlobal "site"` returns a `*SiteGlobal` with `Get`, `Has`, `HTML` (Markdown rendered and cached by set, field, and update time), `Assets`, `Asset`, and `Related`. Each render reads a set once however often a template asks for it; the flat-file driver serves it from its index and the database driver reads one row. See [rendering.md](rendering.md#globals).
- **Copying.** `storage.Copy` copies definitions and values; `skriveri:export` and `skriveri:import` report how many sets had values.

## Public site rendering

The application declares its content routes in `routes/web.go` with handlers Skriveri provides: `Show` and `Index` render the application's HTML views with a `ShowData` or `IndexData` (`SiteEntry` values with URLs, titles, rendered Markdown, and related entries), and `ShowPage` and `IndexPage` render Inertia pages. They show only public entries. `(*CMS).Routes` mounts `Show` and `Index` for every collection whose route has `{slug}`. Laravel matches routes before it serves `public/`, so when no entry matches, `Show` serves the file from `public/` that its route hides (such as `/robots.txt` under `/{slug}`). `Index` and `IndexPage` answer `404` past the last page. View functions (`skriveriEntries`, `skriveriEntry`, `skriveriMarkdown`, `skriveriAssetURL`) and `SiteEntry.Assets`/`Asset` read content from any view, through the render's context. Markdown renders with goldmark, without raw HTML unless `SKRIVERI_MARKDOWN_UNSAFE_HTML` is on, into a bounded cache keyed by the entry, field, and source. See [rendering.md](rendering.md).

## The MCP server

The `mcp` package builds a Model Context Protocol server on the service layer (the `mcp.Service` interface, which `(*CMS).MCPService` returns): tools to list collections, get a collection with its blueprint and JSON Schema, list, search, and get entries, create, update, and delete entries, list, upload (base64, at most 5 MiB), and delete assets, and list content problems, and two resources. Tool errors are structured (`validation_failed`, `slug_taken`, and so on) and say what to fix. The `skriveri:mcp` command serves it over standard input and output; when `SKRIVERI_MCP_ENABLED` is on, a bare route serves it over Streamable HTTP, statelessly, behind a bearer token of at least 32 characters, with a rate limit, a body limit, and a timeout. A read-only mode leaves out the write tools. See [agents.md](agents.md).

## Taxonomies

A taxonomy, such as `tags`, groups entries by terms. It is configuration: `content/taxonomies/{handle}.yaml`, with `title`, an optional `route` with `{slug}` (such as `/tags/{slug}`), and an optional `blueprint` for its terms' fields, in that key order:

```yaml
title: Tags
route: /tags/{slug}
blueprint: tag
```

An entry holds terms in a `terms` field (`config: {taxonomy: tags, max_items: 5}`), as a list of term slugs in the order given. Saving slugifies each value with the same rules as an entry slug (`Laravel Go` becomes `laravel-go`) and drops duplicates, so typing a new term into an entry creates it. A term **exists** when an entry uses it or it is stored; it is **stored** when it has a title or field values: one file, `content/taxonomies/{handle}/{slug}.md`, Markdown with YAML front matter (`title`, `created_at`, `updated_at`, then the blueprint's fields in blueprint order, then unknown keys sorted; a `markdown` field named `content` is the body), or one row of the database driver's `skriveri_terms` table (`taxonomy` varchar(64) and `slug` varchar(200), the primary key; `title` varchar(255); `data` JSON; `created_at`, `updated_at`), with byte-wise collations as the entries table has. A term without a stored title is titled from its slug (`laravel-go` gives `Laravel Go`).

- **Repositories.** `storage.TaxonomyRepository` (`All`, `Find`, `Save`, `Delete`, which refuses while terms are stored) and `storage.TermRepository` (`All`, `Find`, `Save`, `Delete`) are in both drivers and in the contract suite. `EntryRepository.CountItems` counts the entries per term, with a grouped SQL query on the database driver and from the index on flat files. Renames are the service's work: it rewrites the entries and moves the stored data with these methods.
- **Service.** `Taxonomies`, `Taxonomy`, `TaxonomyBlueprint`, `TermSchema` (JSON Schema of a term), `CreateTaxonomy`, `Terms` (search on slug and title; sort by `title`, `slug`, or `count`; paged), `Term`, `TermUsage`, `TermEntries`, `SaveTerm` and `ValidateTerm` (the blueprint's rules; a `*content.ValidationError` naming the taxonomy and term), `RenameTerm` (rewrites every entry that uses the term, and moves its stored data; onto an existing term only with `merge`, else `ErrExists`), and `DeleteTerm` (the stored data, and by default the slug from every entry). Counts are over every entry, whatever its status, ignoring the actor's collection permissions; the site counts only public entries.
- **Permissions.** `view {taxonomy} terms`, `edit {taxonomy} terms`, `delete {taxonomy} terms`, and the same without a taxonomy for all of them. `edit` and `delete` imply `view`. Renaming needs `edit`. Typing a new term into an entry needs only the entry's own permissions. A refusal is a `*content.ForbiddenError` with the taxonomy set.
- **Panel.** A "Taxonomies" sidebar section; a terms list with search, sort by title, slug, or count, and pages; a term page to edit the title and fields, rename (with merge), and delete, each confirm stating how many entries change; and a tag combobox for `terms` fields backed by `GET {cp}/taxonomies/{handle}/terms/search`. See [control-panel-contract.md](control-panel-contract.md#taxonomies).
- **Site.** `cms.Routes` adds a term page (view `{handle}.show`, the file `views/{handle}/show.html`) at the taxonomy's route and an index (view `{handle}.index`) at the route without `/{slug}`, each answering 404 until its view exists; `ShowTerm`, `TermIndex`, `ShowTermPage`, and `TermIndexPage` are the standalone handlers. `SiteEntry.Terms`, `skriveriTerms`, and `skriveriTerm` read terms in views. See [rendering.md](rendering.md#taxonomies).
- **Console and MCP.** `skriveri:taxonomies`, `skriveri:terms`, `skriveri:make:taxonomy`, and `skriveri:term:rename`, all with `--json`; the MCP tools `list_taxonomies`, `list_terms`, `save_term`, `rename_term`, and `delete_term`. See [agents.md](agents.md).
- **Problems.** `Problems` (so `skriveri:doctor`, the dashboard, and `content_problems`) reports an unreadable or invalid taxonomy or term file, a term file whose name isn't a slug, a term directory without a taxonomy file, a `terms` field naming a taxonomy that doesn't exist, a taxonomy route without `{slug}`, a taxonomy naming a missing blueprint, and a term blueprint field named like a term attribute.

## Known limits

- **Search is a substring test, not full-text search.** One phrase, case-insensitive, over the slug and title; no ranking, stemming, or per-word matching. The flat-file driver scans its in-memory index; the database driver scans the collection's rows in SQL (no full-text index), which is fast for tens of thousands of entries per collection.
- **Database queries fall back to memory** on stored values not in Skriveri's form, on fields of application-registered types, and on orders by list fields (see Storage). Such a query reads every row its SQL part selects. Data fields have no indexes.
- **The search column needs `migrate`** after upgrading; until it runs, the database driver's saves and searches fail with an unknown-column error, and `Problems`, which counts entries without searching, does not notice.
- **`cms.Routes` needs a restart** to pick up a new collection or a changed collection route; entries need none. It replaces hand-written routes for the same collection rather than adding to them: an application that has both stops at startup with a route pattern conflict.
- **Assets** have no rename or move, metadata (alt text, captions), thumbnails or image editing, or per-asset permissions. "Never overwrite" is checked within one process: storage disks have no create-if-absent write, so two servers storing the same name at the same moment can collide. Width and height are read for JPEG, PNG, and GIF only. Listings stat every file, and read each image's header for its size, which is one request per file on S3; S3 disks are untested. `AssetReferences` queries every collection with an assets field. The content check sniffs magic bytes for binary formats only: text, Office, and ZIP files are trusted by extension, and SVG is not allowed by default.
- **Roles** are per collection, not per entry or field; there is no "own entries only". Roles are edited in `roles.yaml` or with `skriveri:make:role`, not in the panel. The MCP server has one role for every client, not one per token. Actors are not recorded on entries (no audit log).
- **Taxonomies** are flat: no parent terms or hierarchy. A taxonomy is shared by every collection; a `terms` field can't limit which collections use it, and its counts are over every collection. Terms are ordered by title, slug, or count only, with no manual order. Renaming or deleting a used term rewrites each entry that uses it, then each global set whose values hold it, one save at a time and not in a transaction: an error part way stops with what was changed so far, and the message says to run it again. Counts are of entries only: a term that only a global set holds has no count, and is not found by rename or delete. Counts read every entry's terms (grouped SQL on the database driver), with no cache. A taxonomy's site views are `{handle}.show` and `{handle}.index`, the same names a collection with the same handle would use. `cms.Routes` needs a restart to pick up a new taxonomy route.
- **Globals** have one set of values for every environment (no per-environment values), keep no history of earlier values (that comes with revisions), and are not localised (that comes with multi-site). `UpdateGlobal` reads and writes the values in two steps, so of two updates at the same moment the later wins for every field.
- **Not yet:** revisions and multi-site.

## What's built

1. Package skeleton, the control panel shell, sign-in and authorization.
2. Content types, the repository interfaces, and the contract test suite.
3. The flat-file driver with its index and watcher.
4. Collections and entries in the control panel (list, search, create, edit, delete) with every built-in field type; the service layer and console commands.
5. The database driver, passing the same contract tests on SQLite and PostgreSQL; driver selection; export and import.
6. Public rendering: handlers, the view model, view functions, Inertia page handlers, and `cms.Routes`.
7. The MCP server over stdio and HTTP.
8. Assets: uploads to a storage disk, the panel's asset browser, the asset commands and MCP tools, and asset URLs in views.
9. Roles and permissions: `Config.User`, `roles.yaml`, enforcement in the service layer, the panel's `can` prop and `Forbidden` page, `SKRIVERI_MCP_ROLE`, and the role commands.
10. Relationship field search: the panel's `entries/search` and `entries/lookup` endpoints, `LookupEntries` in the service layer, and a searchable combobox for `entries` fields.
11. Taxonomies: taxonomy files, the `terms` field type, stored terms in both drivers, the term service, the panel's term pages and tag combobox, term pages and view functions on the site, the taxonomy commands and MCP tools, and terms in export and import.
12. Globals: global sets with their values in both drivers, the panel's Globals pages, `skriveriGlobal`, the globals commands and MCP tools, and export and import.

## What's next

1. Full-text search (PostgreSQL `tsvector`, MySQL `FULLTEXT`, SQLite FTS5) behind the same `Search` field, and indexes on often-queried data fields.
2. Asset metadata (alt text), rename and move, and thumbnails.
3. Revisions and multi-site; hierarchical and per-collection taxonomies.

## Tracking Laravel Go

Laravel Go is in beta and its APIs may change before 1.0. Skriveri pins a specific `go.laravel.com` version in `go.mod`, and each upgrade follows the `docs/upgrade.md` bundled with the new release.
