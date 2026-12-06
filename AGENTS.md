# Skriveri: instructions for coding agents

Skriveri is a CMS package for Laravel Go (`go.laravel.com`). Read `docs/architecture.md` before changing anything: it holds the decisions and the order of work.

## Ground rules

- **Read the framework's bundled docs, not your memory.** Laravel Go is in beta and changes quickly. The docs for the installed version are at `$(go list -m -f '{{.Dir}}' go.laravel.com)/docs/` (start with `documentation.md`, `packages.md`, `testing.md`).
- **Go 1.27.** Run Go with `GOTOOLCHAIN=auto` if the local toolchain is older.
- **All content access goes through the repository interfaces** in `storage`. The control panel, console commands, and agent tools never read files or SQL directly.
- **Both storage drivers must pass the shared contract tests** in `storage/storagetest`. A feature one driver can't support doesn't ship.
- **Configuration is files; content is switchable.** Blueprints, collections, and settings are always YAML files.
- **No global state.** Laravel Go builds one application per test; keep everything on the `*skriveri.CMS` value or in the context.
- **`Register` must be repeatable.** Assign settings and lists in it; never append to what an earlier call left.

## AI-ready by design

Skriveri is built to be operated by agents as well as people. Every feature must keep these true:

- **One service layer.** The control panel, console commands, and agent (MCP) tools call the same Go API, so a capability added once is available to all three.
- **Everything is describable.** Blueprints export as JSON Schema, so an agent can learn what an entry must contain before writing one.
- **Errors say what to fix.** Return typed errors that name the collection, entry, field, and rule that failed, and what a valid value looks like.
- **Console commands have a `--json` output** wherever they print data.
- **Content files are plain and predictable.** Markdown with YAML front matter, stable key order, one entry per file, so an agent can edit them in Git and produce clean diffs.

## Layout

```
skriveri.go        The package: Config, New, Register, From.
cp.go              The control panel's routes and handlers.
content/           Content types: Entry, Collection, Blueprint, field types, queries.
storage/           Repository interfaces; storage/storagetest holds the contract tests.
storage/flatfile/  Flat-file driver.
storage/database/  Database driver.
views/, dist/      Embedded views and the control panel's built bundle.
resources/         The control panel's React source.
```

## Verifying

```bash
go vet ./... && go test ./...
```

After changing anything in `resources/`, rebuild and commit `dist/`:

```bash
npm run build
```

## Conventions

- Follow the style of the framework's own packages: doc comments on every exported name, errors prefixed `skriveri:`, tests in `_test` packages using `laraveltest`.
- Name routes `skriveri.*`, commands `skriveri:*`, environment variables `SKRIVERI_*`.
- Keep dependencies few. Ask before adding one that isn't already in `go.mod`.
