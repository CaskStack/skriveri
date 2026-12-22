# Skriveri: instructions for coding agents

Skriveri is a CMS package for Laravel Go (`go.laravel.com`). Read `docs/architecture.md` before changing anything: it holds the decisions, what is built, its known limits, and what comes next.

## Ground rules

- **Read the framework's bundled docs, not your memory.** Laravel Go is in beta and changes quickly. The docs for the installed version are at `$(go list -m -f '{{.Dir}}' go.laravel.com)/docs/` (start with `documentation.md`, `packages.md`, `testing.md`).
- **Go 1.27.1.** `go.mod` declares `go 1.27.1` (1.27.0's `database/sql` can hang; see Verifying). Run Go with `GOTOOLCHAIN=auto` if the local toolchain is older.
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

## Untrusted content

Treat every value a person, an agent, a file, or a visitor supplied as untrusted: Markdown, front matter, entry, term, and global fields, form submissions, asset names and descriptions, URLs, uploads, and theme settings. That holds in the control panel and in previews as much as on the public site.

- **Let the renderer escape.** Render HTML with the framework's views (`html/template`) or React elements. Never build markup by joining strings, never render HTML with `text/template`, and never use `dangerouslySetInnerHTML` or `innerHTML`.
- **Trusted HTML has a short list of sources.** Converting to `template.HTML` or its sibling types turns escaping off. `TestTrustedHTMLIsReviewed` lists every place that does; a new one fails the test. Prefer an existing helper. Add to the list only when the value is already escaped or came from a view, say why there, and point it out in the pull request.
- **Allow, don't block.** Check a link by parsing it and comparing its protocol with a list of allowed ones, and refuse control characters. Never search for bad prefixes. Allow upload types the same way.
- **Raw HTML in Markdown stays off by default** (`SKRIVERI_MARKDOWN_UNSAFE_HTML`).
- **Test with hostile input.** A change that shows a value somewhere new, or changes how one is shown, needs a test for that output with a script tag, an event handler attribute, a quote that closes an attribute, and, for links, `javascript:` plain, in mixed case, and after a control character. Cover the public site and the control panel if both show it.
- **Before finishing**, trace each value the change touches from where it enters to every place it is shown, and name any path you could not check.
- **Every injection bug gets a regression test** that fails without the fix. Report details privately, as `SECURITY.md` says, never in a public pull request.

## Layout

The root package `skriveri` is one package, named feature first: a feature's files sort together.

```
skriveri.go          The package: Config, New, Register, From; driver selection.
store.go             Opening and closing the content store; Problems.
extension.go         The extension seam: Extension, Extend, the hook interfaces, Ability,
                     Authorize, and the helpers extensions use. See docs/extensions.md.
actor.go             Users and actors (WithActor, ActorFrom).
present.go           Content in the control panel contract's JSON shapes.
panel.go             The control panel's routes, gate, shared props, and dashboard.
panel_messages.go    The panel's validation messages, worded for people.
commands.go          Registers the skriveri:* commands; their shared helpers; skriveri:doctor.
mcp.go               Wires the MCP server: the skriveri:mcp command, HTTP route, mcpService.
site.go              Public site handlers (Show, Index, ...), CMS.Routes, view functions, Markdown.
site_published.go    Which entries the public site shows (Published).

entries*.go          Collections and entries: the service layer (entries.go), _panel, _commands, _site;
                     entries_patch.go: PatchEntry, the path-level edits (patch_entry, skriveri:entry:patch).
assets*.go           Assets on a storage disk: service, _panel, _commands, _mcp.
taxonomies*.go       Taxonomies and terms: service, _panel, _commands, _mcp, _site, and
                     _problems, _globals, _revisions (where terms reach into those).
globals*.go          Global sets: service, _panel, _commands, _mcp, _site; globals_patch.go: PatchGlobal.
revisions*.go        Revisions: service, _panel, _commands, _mcp, _present; revisions_order.go: the
                     blueprint order of old and new values in a diff's JSON.
preview*.go          Live preview: the service layer (preview.go: StartPreview, UpdatePreview,
                     EndPreview, kept in the cache), the site overlay and PreviewMiddleware
                     (preview_site.go), _panel (routes and the edit page's prop), _commands.
search*.go           Search upkeep: ReindexSearch (search.go) and skriveri:search:reindex
                     (search_commands.go); SearchEntries itself is in entries.go.
transfer*.go         skriveri:export and skriveri:import; transfer_revisions.go: --with-revisions.
references.go        What references what (terms, assets, entries, forms) at any depth:
                     queries, or a scan where a blueprint nests a reference type.
structured*.go       Structured fields on the public site: SiteValues (a group, a row, or a
                     block), Group, Rows, Blocks, and the Inertia props of nested values
                     (structured_site.go); skriveriBlocks (structured_blocks_site.go). Sets whose
                     type left the blueprint: the panel's kept_sets prop (structured_kept.go) and
                     the problems that report them (structured_problems.go).
forms*.go            Forms: the service layer (forms.go, forms_submit.go, forms_submissions.go,
                     forms_export.go), connectors (forms_connector.go, _connectors, _email,
                     _webhook), uploads (forms_files.go, _uploads), and _panel, _commands,
                     _mcp, _site, _site_route (the submit route), _present, _schema, _problems, and
                     _field (the `form` content field: panel options, Problems, .Form).

internal/durable/    SyncDir: syncing a directory after a rename (a no-op on Windows).
internal/markdown/   Markdown rendering for the public site, with its cache.
internal/sharedcache/ The context mark a live preview sets so shared caches are neither read nor written.
mcp/                 The MCP server: tools (patch.go: patch_entry and patch_global; preview.go:
                     preview_entry and end_preview), resources, errors.
content/             Content types: Entry, Collection, Blueprint, field types, queries, asset rules,
                     actions and ForbiddenError, the revision diff, Form, Submission, and the form
                     field types (forms*.go; forms_reference.go is the `form` content field type).
                     fieldtypes_compound.go: group, grid, replicator, and CompoundType; walk.go:
                     WalkFields and WalkValues; path.go: value and definition paths.
storage/             Repository interfaces, Compose, Copy; storage/storagetest holds the contract tests.
storage/flatfile/    Flat-file driver.
storage/database/    Database driver; migrations/ holds its migration.
views/, dist/        Embedded views (the form partial among them) and the control panel's built bundle.
resources/           The control panel's React source and its Node tooling (package.json, Vite,
                     Vitest). resources/js/components/preview/ is the live preview's split view,
                     toolbar, and update loop; tests sit beside their source (*.test.ts(x)).
docs/                Architecture, extensions, the control panel contract, rendering, agents, forms.
```

## Verifying

```bash
gofmt -l . && go vet ./... && go test -race ./...
```

`gofmt -l` must print nothing. Set `SKRIVERI_TEST_POSTGRES_URL` (such as `postgres://postgres@127.0.0.1/skriveri_test`), `SKRIVERI_TEST_MYSQL_URL` (such as `mysql://root@127.0.0.1:3306/skriveri_test`), and `SKRIVERI_TEST_MARIADB_URL` (such as `mariadb://root@127.0.0.1:3307/skriveri_test`) to run the database driver's tests on PostgreSQL, MySQL, and MariaDB as well as SQLite; the MySQL and MariaDB tests create and drop a database each, so the user needs that right. A query test that compares a driver with the evaluator belongs in `storage/storagetest/matrix.go`, so every driver runs it. Root-package tests that matter for both drivers run under `forEachDriver` in `database_test.go`. They use in-memory SQLite for the database driver unless `SKRIVERI_TEST_DATABASE_URL` names a server (such as `postgres://postgres@127.0.0.1/skriveri_test`, `mysql://root@127.0.0.1:3306/skriveri_test`, or `mariadb://root@127.0.0.1:3307/skriveri_test`). There, each test creates a database of its own beside the named one (`skriveri_test_<id>`) and drops it when it ends, so tests run in parallel on every server; the user must be allowed to create and drop databases.

Use Go 1.27.1 or later. Go 1.27.0's `database/sql` can hang forever in `Rows.Err` once a query's rows have closed (a lost wakeup in `closemu.go`, fixed in 1.27.1), which shows up as an occasional hang in the database tests.

In Claude Code, `.claude/hooks/on-stop.sh` runs the quick checks before a session finishes; other agents can run it by hand. It does not replace the commands above. `REVIEW.md` says what a reviewer looks for: check your own diff against it before you push.

After changing anything in `resources/`, rebuild and commit `dist/`. The Node tooling lives in `resources/` and builds to the repository's `dist/`:

```bash
cd resources && npm ci && npm run check && npm test && npm run build
```

`npm test` runs the control panel's tests once (Vitest, jsdom, and Testing Library; the tests sit beside their source as `*.test.ts(x)`, with shared helpers in `resources/js/test/`). They never reach `dist/`: `git status` must show no change under `dist/` after a build that changes no source. A test needs no network, and uses fake timers wherever a debounce is involved.

## Conventions

- Follow the style of the framework's own packages: doc comments on every exported name, errors prefixed `skriveri:`, tests in `_test` packages using `laraveltest`.
- Name routes `skriveri.*`, commands `skriveri:*`, environment variables `SKRIVERI_*`.
- Keep dependencies few. Ask before adding one that isn't already in `go.mod`.
- A new feature's files go in the root package, named feature first: `<feature>.go` for its service layer, then `<feature>_panel.go`, `<feature>_commands.go`, `<feature>_mcp.go`, `<feature>_site.go`, and `<feature>_present.go` as it needs them, with tests beside their source (`<feature>_panel_test.go`). Code that needs neither `*CMS` nor the root's unexported types, and has a narrow API, may go in a package under `internal/`; see the decision in `docs/architecture.md`.
