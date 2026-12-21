---
title: Skriveri compatibility and stability
description: Identify the interfaces a host, driver or client can depend on and plan an upgrade from v0.12.
type: reference
audience: developer
since: "0.19.0"
---

# Skriveri compatibility and stability

Use this reference when updating a Laravel Go application or maintaining an integration. **v1.0.0-rc.4 is a release candidate.** The v0.19.0 baseline governs compatibility testing. Review the release notes before each beta upgrade. The 1.x support promise starts with v1.0.0.

## Supported combinations

| Component | Candidate target |
| --- | --- |
| Go module | `github.com/caskstack/skriveri` using lowercase imports, including all subpackages |
| Toolchain | Go 1.27.1 or later in the 1.27 line. Use 1.27.5 or a later patched 1.27 release for deployment. The 1.27.1 job only checks source compatibility. Exclude 1.27.0 because database queries can hang on close. |
| Host | `go.laravel.com v0.4.0` as pinned in [go.mod](../go.mod). Retest registration, middleware, migrations, sessions, templates and console commands before changing that dependency. |
| Storage | Flat files with one writer, or the database driver with SQLite, PostgreSQL 16, MySQL 8.0 or MariaDB 10.11. See the [test workflow](../.github/workflows/tests.yml). |

`go.mod` declares `go 1.27.1`, so the Go command refuses to build Skriveri with Go 1.27.0. It does not choose a toolchain for your application: an application whose own `go` line is lower is asked to raise it, and a Go that may not fetch toolchains (`GOTOOLCHAIN=local`) stops with an error rather than building with 1.27.0. From the application module, record the actual versions in the environment you deploy. An active workspace or a replacement can select different code.

```sh
go version
go env GOWORK
go list -m github.com/caskstack/skriveri go.laravel.com
go test ./...
```

For a published-module check, run with `GOWORK=off` and inspect the output for local replacements. The database CI job requires explicit passing results for the SQLite, PostgreSQL, MySQL and MariaDB contract suites. A skipped suite fails the job. The [upgrade drill](operations.md#rehearse-the-upgrade-from-source) also tests the flat-file driver and checks that writes survive restarting the upgraded application. If the framework version changes, isolate any adaptation in the host integration and repeat the downstream checks before expanding support.

## Contract boundaries

**Frozen** means that changes to existing behavior require explicit compatibility review during the beta. These are the intended 1.x contracts. **Experimental** features may change between minor releases. Pin the version and test each upgrade. **Internal** surfaces may change in any release.

| Surface | Status | What an integration can rely on |
| --- | --- | --- |
| Root Go package and `content` | Frozen | Exported service methods, constructors, configuration, model fields, validation and typed errors. Use keyed struct literals and match errors by type or sentinel. |
| `storage`, `storage/flatfile`, `storage/database` | Frozen | Repository method sets, driver constructors, lookup and write semantics, conflicts, ordering and pagination as specified by the shared driver tests. |
| [Extension hooks](extensions.md) | Frozen | Register through `cms.Extend`. Implement only the needed interfaces. Authorization and site selection apply across clients. The documented Go hook signatures include the hooks used to supply panel data. |
| [Content files](starter-kit.md) | Frozen | YAML definitions, Markdown with YAML front matter, IDs, handles, field types, dates, status and structured values. Preserve meaning through round trips. Whitespace, comments and key order are unsuitable as identifiers. |
| [Configuration](../README.md#settings) | Frozen | Documented environment keys, Go options, defaults and validation. Test explicit overrides and default behavior separately. |
| `storage/database/migrations` | Frozen upgrade path | Register and apply the package migrations in order. Use the repositories for reads and writes. SQL schema, indexes, search tables and migration implementation details are internal. |
| [Rendering](rendering.md) | Frozen | Public view data, documented helpers such as `skriveriEntry`, `skriveriEntries`, `skriveriMarkdown` and `skriveriBlocks`, publication filtering and lookup rules below. |
| [Content API](content-api.md) | Frozen | Explicitly registered read routes, selected fields, status codes, list and detail JSON, documented errors and public visibility rules. Each host chooses its own route prefix and field selection. |
| [Console](developer-reference.md) | Frozen | Documented commands, flags, exit behavior, `--json` keys, value types and structured error codes. Human diagnostics and table formatting may change. |
| `mcp` and [agent protocol](agents.md) | Frozen | Exported Go API, documented tool names and schemas, resource identifiers, results, error codes and capability filtering for stdio and Streamable HTTP. Discover tools for each session. Read-only mode omits write tools. |
| Starter themes, kit installer and visual fields | Frozen subset | The inputs and stored values described below. Generated apps belong to their host. A module upgrade never refreshes copied site files. |
| `storage/storagetest` and custom kit packaging | Experimental | Use the shared tests to check a driver against the exact selected version. Third-party kit manifests have no supported distribution or installation interface. |
| Panel and implementation details | Internal | Inertia props and action responses, React components, DOM selectors, compiled assets, temporary preview state, cache keys, package paths containing `internal`, documentation tests and test fixtures. Use the public API or Go hooks for integrations. |

New storage behavior should use a separate optional interface whenever possible. For example, a repository implementing `storage.VersionedWrites` may return true only when it checks the expected version atomically with the write. A protected write must fail if the repository lacks that capability. Adding a required method to an existing interface breaks third-party implementations.

Clients should tolerate new optional response fields, tools and resources. Preserve the distinction between omitted fields, null and empty values. Treat version tokens as opaque. A removed field, new required argument, changed value type or wider public exposure requires a compatibility review even when a Go build succeeds.

## Public design and editing

### Theme settings and view lookup

The [starter](../starter/README.md) reads one YAML document from `themes/<name>/theme.yaml`. Names match `^[a-z][a-z0-9-]{0,47}$`. Version 1 accepts only the following keys.

| Key | Accepted value |
| --- | --- |
| `version` | Integer `1` |
| `accent`, `dark_accent` | Quoted `#RRGGBB` colors with at least 4.5 to 1 contrast against the corresponding starter surfaces |
| `headings` | `serif` or `sans` |
| `measure` | Integer from 32 to 52 rem |
| `radius` | Finite number from 0 to 2 rem |

Run `go run ./cmd/theme check nord` from the generated site before activation. Activation updates `public/css/theme.css` and keeps a private rollback copy. A saved [editor override](../starter/README.md#editor-appearance) takes precedence until reset. Invalid presets leave the current stylesheet in place. A missing preset has no automatic substitution. Keep custom styles in the host and check contrast again if you change its surfaces.

The host owns layout, home, page, collection, partial and block templates. Presets share these views. There is no automatic theme-specific template search. A Go template block uses its layout default when the host supplies no override. The [quote block example](theme-templates.md) tries a fixed developer override first.

- `cms.Routes` uses `<collection>.show` for slug routes. A fixed prefix followed by `/{slug}` adds `<collection>.index`, which returns 404 without its view. A root slug route leaves the home page to the host and allows public files such as `/robots.txt` when no entry matches.
- Explicit `Show` and `Index` calls use the supplied view. For example, `blog.show` resolves to `resources/views/blog/show.html`.
- `skriveriBlocks` uses `blocks.<set>` by default. An explicit directory replaces that lookup. A missing block view raises a local error. Elsewhere the renderer skips the block and warns. A preview does not add a missing-view problem to shared site state.

### Kit manifest

The [installer](starter-kits.md) accepts `nord`, `fjord` and `vingard`. Use `--kit`, `--dest`, `--dry-run` and `--json` for repeatable automation. A dry run reports the kit, destination, requirements and planned files without creating the site. Installation requires a new destination.

The shipped `starter/cmd/kit/files.sha256` contains a SHA-256 digest, two spaces and a starter-relative source path per line. It lists the shared files, selected kit inputs and switchable presets. The installer verifies the bytes it will write. Treat this file as release metadata. After a reviewed source change, maintainers run `go generate ./cmd/kit` in a clean starter checkout and review the diff. If verification fails on a user's machine, obtain a clean checkout before retrying. Never regenerate the checksums to trust unexplained edits.

### Rich text

A `markdown` field stores a Markdown string, including when `config.visual` is true. The [visual editor](visual-editing.md) opens only source that survives its restricted round trip. Unsupported Markdown remains available in Write. Applying a visual edit updates the form and saving persists the string. Turning the option off needs no conversion. ProseMirror documents, clipboard HTML and editor history are internal. The visual editing feature set remains experimental.

## Upgrade and rollback

1. Back up the binary, templates, configuration, content, database and private files. [Rehearse restoration](operations.md) on an isolated copy. An entry export alone cannot restore the whole application.
2. For v0.12 clients, [review compound field selections](content-api.md#upgrade-from-v0120). Since v0.13, a parent alone selects no descendants. Specify leaf paths such as `blocks.text.body`. Compare anonymous responses before and after adding a sibling field.
3. [Update protected writers](content-integrity.md) together. Read the current version before editing, submit the expected version and reconcile conflicts before retrying. Refresh cached MCP schemas. Rebuild the host and workers, run pending migrations once and test both allowed and denied operations in staging.
4. If verification fails, pause writes and disable affected feeds before restoring the previous application and matching data snapshot. Review older field selection rules before reopening public routes. Reconcile changes made after the snapshot before resuming writes.

## Verify an integration

The [Go comparison](../scripts/compat-go/README.md) builds an application outside the module and checks the public declarations against v0.12.0. The [client fixtures](../scripts/compat-wire/README.md) cover selected CLI and HTTP responses, error cases and agent discovery. Run the checks from a full clone with the v0.12.0 tag available.

```sh
bash scripts/compat-go/check.sh
bash scripts/compat-wire/check.sh
go test -race -count=1 -run '^TestWireCompatibility$' .
(cd starter && go test ./cmd/...)
```

The [starter checks](../.github/workflows/editor.yml) compare published and local builds. Review [operator safeguards](security.md) and [measured SQLite limits](performance.md) separately. A passing schema comparison cannot establish access control or performance.

## Deprecation in 1.x

Document a deprecated interface, the first affected version, a replacement and a migration example in the reference and release notes. Mark exported Go declarations with a `Deprecated:` comment. Keep the old path working throughout 1.x and remove it only in a future major version. Record intentional changes beside the compatibility fixtures. Never refresh a failing fixture without explaining the difference and checking existing consumers.
