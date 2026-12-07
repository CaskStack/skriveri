# Skriveri: instructions for coding agents

Skriveri is a CMS package for Laravel Go (`go.laravel.com`). Read `docs/architecture.md` before changing anything: it holds the decisions, what is built, its known limits, and what comes next.

## Ground rules

- **Read the framework's bundled docs, not your memory.** Laravel Go is in beta and changes quickly. The docs for the installed version are at `$(go list -m -f '{{.Dir}}' go.laravel.com)/docs/` (start with `documentation.md`, `packages.md`, `testing.md`).
- **Go 1.27.** Run Go with `GOTOOLCHAIN=auto` if the local toolchain is older.
- **All content access goes through the repository interfaces** in `storage`. The control panel, console commands, and agent tools never read files or SQL directly.
- **Both storage drivers must pass the shared contract tests** in `storage/storagetest`. A feature one driver can't support doesn't ship.
- **Configuration is files; content is switchable.** Blueprints, collections, and settings are always YAML files.
- **No global state.** Laravel Go builds one application per test; keep everything on the `*skriveri.CMS` value or in the context.
- **`Register` must be repeatable.** Assign settings and lists in it; never append to what an earlier call left.
- **The core stays neutral.** Roles, permissions, and several sites are Skriveri Pro's, an extension in its own module. The core names what a call does (an `Ability`) and asks the installed extensions; it never interprets roles, `roles.yaml`, or `sites.yaml`. A feature an extension needs goes in as a general hook, documented in `docs/extensions.md` and tested with a fake extension, not as Pro logic in the core.

## AI-ready by design

Skriveri is built to be operated by agents as well as people. Every feature must keep these true:

- **One service layer.** The control panel, console commands, and agent (MCP) tools call the same Go API, so a capability added once is available to all three.
- **Everything is describable.** Blueprints export as JSON Schema, so an agent can learn what an entry must contain before writing one.
- **Errors say what to fix.** Return typed errors that name the collection, entry, field, and rule that failed, and what a valid value looks like.
- **Console commands have a `--json` output** wherever they print data.
- **Content files are plain and predictable.** Markdown with YAML front matter, stable key order, one entry per file, so an agent can edit them in Git and produce clean diffs.

## Layout

```
skriveri.go          The package: Config, New, Register, From; driver selection.
store.go             Opening and closing the content store; Problems.
service.go           The service layer: the one Go API to content.
present.go           Content in the control panel contract's JSON shapes.
cp.go, cp_entries.go The control panel's routes, gate, and handlers.
*_globals.go         Global sets: service, panel, site, commands, MCP.
*revisions*.go       Revisions: service (revisions.go), panel, commands, export/import, MCP.
cp_messages.go       The panel's validation messages, worded for people.
commands.go          The skriveri:* console commands.
commands_transfer.go skriveri:export and skriveri:import.
taxonomies.go        The taxonomy service; cp_taxonomies.go, site_terms.go,
                     commands_taxonomies.go, mcp_taxonomies.go use it.
extension.go         The extension seam: Extension, Extend, the hook interfaces, Ability,
                     Authorize, and the helpers extensions use. See docs/extensions.md.
actor.go             Users and actors (WithActor, ActorFrom).
commands_assets.go   skriveri:assets, skriveri:asset:add, skriveri:asset:delete.
assets.go, cp_assets.go The assets service (on a storage disk) and the panel's asset routes.
mcp.go               Wires the MCP server: the skriveri:mcp command and HTTP route.
site*.go, markdown.go Public site handlers, view model, view functions, Markdown.
mcp/                 The MCP server: tools, resources, errors.
content/             Content types: Entry, Collection, Blueprint, field types, queries, asset rules,
                     actions and ForbiddenError.
storage/             Repository interfaces, Compose, Copy; storage/storagetest holds the contract tests.
storage/flatfile/    Flat-file driver.
storage/database/    Database driver; migrations/ holds its migration.
views/, dist/        Embedded views and the control panel's built bundle.
resources/           The control panel's React source.
docs/                Architecture, extensions, the control panel contract, rendering, agents.
```

## Verifying

```bash
gofmt -l . && go vet ./... && go test -race ./...
```

`gofmt -l` must print nothing. Set `SKRIVERI_TEST_POSTGRES_URL` (such as `postgres://postgres@127.0.0.1/skriveri_test`), `SKRIVERI_TEST_MYSQL_URL` (such as `mysql://root@127.0.0.1:3306/skriveri_test`), and `SKRIVERI_TEST_MARIADB_URL` (such as `mariadb://root@127.0.0.1:3307/skriveri_test`) to run the database driver's tests on PostgreSQL, MySQL, and MariaDB as well as SQLite; the MySQL and MariaDB tests create and drop a database each, so the user needs that right. A query test that compares a driver with the evaluator belongs in `storage/storagetest/matrix.go`, so every driver runs it. Root-package tests that matter for both drivers run under `forEachDriver` in `database_test.go`.

After changing anything in `resources/`, rebuild and commit `dist/`. The Node tooling lives in `resources/` and builds to the repository's `dist/`:

```bash
cd resources && npm ci && npm run build
```

## Conventions

- Follow the style of the framework's own packages: doc comments on every exported name, errors prefixed `skriveri:`, tests in `_test` packages using `laraveltest`.
- Name routes `skriveri.*`, commands `skriveri:*`, environment variables `SKRIVERI_*`.
- Keep dependencies few. Ask before adding one that isn't already in `go.mod`.
