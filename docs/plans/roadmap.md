# Roadmap and execution plan

This file is a working plan, not documentation. Part A orders the features worth taking from Statamic. The feature being built gets a Part B, its execution contract, when its turn comes, because it depends on what the one before it built. A feature's lasting decisions move into `docs/architecture.md` and the other docs when it is done, and its Part B is then removed from this file.

## Beta release milestones

These are release targets. Mark each complete only after recording the tested commits, CI results and upgrade checks.

### v0.3.2 — Reliability

Keep the content format and public API compatible with v0.3.1. Defer navigation and media features.

- [x] Diagnose the database package timeout. Record individual test timings, repeat the submission deletion test 50 times under the race detector, and verify that all four database engines run in CI.
- [x] Verify both storage drivers, revision recovery after a failed write, and export/import of supported content. Document exclusions and backup steps.
- [x] Run formatting, vet, race tests, panel checks and starter tests on three consecutive clean CI runs. Verify a fresh install and an upgrade from v0.3.1.
- [x] Test downstream applications against the candidate, including extension authorization, site isolation, live preview and forms. After tagging, pin the release, verify downstream CI and publish upgrade and rollback instructions.

Released [v0.3.2](https://github.com/CaskStack/skriveri/releases/tag/v0.3.2) at `d6e313e1`. See the [upgrade and rollback guide](../reliability-0.3.2.md).

The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49400604482) and [independent Chrome run](https://github.com/CaskStack/skriveri/actions/runs/49400809864) tested `2a24c22d`. The [merged build](https://github.com/CaskStack/skriveri/actions/runs/49403647689) used the same Git tree. All three passed, including fresh installation, comparing the About entry and content files across the v0.3.1 upgrade, and 50 repetitions of the submission deletion test per run. Chrome verified a contact submission, sign-in and isolation of unsaved preview content.

The ten-minute timeout was cumulative across a package. In the merged build the flat-file suite took 75 seconds, the first database group took 279 seconds and the server contracts took 157 seconds. PostgreSQL, MySQL and MariaDB contracts took 45, 59 and 52 seconds respectively. Both downstream applications passed their candidate and pinned v0.3.2 checks.

### v0.4.0 — Structural content

- [x] Sprint 3 delivers ordered menus of entry references and URLs, custom item data, keyboard and drag ordering, permission checks, CLI, MCP and public rendering.
- [x] Sprint 4 adds opt-in page trees, nested routing and breadcrumbs.
- [x] Test moves, cycles, slug collisions, unpublished entries and missing references on both drivers. Keep existing flat routes unchanged by default.
- [x] Exercise the same operations through the panel, CLI and MCP. Verify keyboard reordering, enforcement of permissions and the reference site's navigation.

[Sprint 4](https://github.com/CaskStack/skriveri/pull/13) tested Core `f8dd9a93` with Pro `7beeeb10` and the reference website `5de734a5`. The local race suite and all 214 panel tests passed. The [candidate CI run](https://github.com/CaskStack/skriveri/actions/runs/49428355379) covers the starter, panel bundle and database drivers. A separate upgrade from v0.3.2 preserved the About entry and the complete starter content directory.

The [Chrome check](https://github.com/CaskStack/skriveri-website/actions/runs/49428483411) moved Agents beneath Rendering, changed sibling order by keyboard and restored the flat address. It checked the menu, sidebar, breadcrumbs and Markdown copy in a disposable installation. See [page trees](../page-trees.md) for setup and rollback.

### v0.5.0 — Public beta promotion

- [x] Deliver item 3. Verify asset moves preserve references, transformations have resource limits, and replacing an image invalidates cached variants.
- [x] Demonstrate the complete workflow on the reference site, from a clean install through editing a page, adding an image, previewing and publishing.
- [x] Before outreach, verify public installation instructions, screenshots, release notes, known limitations and a working feedback channel. Keep the beta designation visible.

Released [v0.5.0](https://github.com/CaskStack/skriveri/releases/tag/v0.5.0) at `ed30e206`. The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49439839222) at `82701452` had the same Git tree. All 219 panel tests, the bundle comparison, starter checks and Go race tests passed, including SQLite, PostgreSQL, MySQL and MariaDB. A separate upgrade from v0.4.0 preserved the About entry and starter content. Pro `17afaad` and its example app passed local race tests with the candidate.

The [reference site check](https://github.com/CaskStack/skriveri-website/actions/runs/49439878166) at `e3ff7f65` used Core `a7bc8461`. Chrome verified a fresh install, upload, thumbnail, shared text, isolated preview, publication, image move and phone layout. The same workflow passed locally on the starter. See the [public beta guide](../public-beta.md) for screenshots, limits, rollback and feedback.

### v0.6.0 — Blueprint editor and fieldsets

- [x] Create and edit blueprints, collections and global sets from Structure, including nested fields and collection sorting.
- [x] Resolve reusable fieldsets before local fields and preserve source imports during transfers.
- [x] Use one authorized service for panel, CLI and MCP with stale-save and stored-value checks.

Released [v0.6.0](https://github.com/CaskStack/skriveri/releases/tag/v0.6.0) at `8409912b`. The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49446098772) at `96189a83` had the same Git tree. All 226 panel tests, bundle comparison, starter checks and Go race tests passed, including SQLite, PostgreSQL, MySQL and MariaDB.

The upgrade from v0.5.0 preserved the About entry and starter content. In Chromium we imported Metadata into Stories, sorted Articles by the shared field and edited the fieldset at phone width. The entry and Contact forms both reflected the change. See the [walkthrough and upgrade guide](../structure.md).

### v0.7.0 — Working copies and scheduled publishing

- [x] Draft a published entry privately and promote, discard or schedule the shared copy from the panel, CLI and MCP.
- [x] Detect stale saves and preserve conflicting drafts across both drivers.
- [x] Compare two selected revisions in the control panel.

Released [v0.7.0](https://github.com/CaskStack/skriveri/releases/tag/v0.7.0) at `44613ab4`. The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49453295294) at `59723588` had the same Git tree. All 233 panel tests, starter checks and race tests passed, including migration replay on SQLite, PostgreSQL, MySQL and MariaDB.

The v0.6.0 upgrade applied one migration and preserved the About entry and content files. A scheduled update ran exactly once. Chromium verified draft isolation, scheduling, mobile publication, revision comparison and discard with flat files and SQLite. See the [walkthrough and upgrade guide](../working-copies.md).

### v0.8.0 — Full-text search

- [x] Add optional whole-word matching across fields, with the existing substring behavior as default.
- [x] Index field-specific terms and nested text on the four database engines and use the same rules for flat files.
- [x] Expose the mode in the panel, CLI and MCP and test upgrade, reindexing and working-copy isolation.

Released [v0.8.0](https://github.com/CaskStack/skriveri/releases/tag/v0.8.0) at `56a7cb24`. The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49457674982) at `4bf40014` had the same Git tree. All 235 panel tests, starter checks and race tests passed across SQLite, PostgreSQL, MySQL and MariaDB.

The SQLite upgrade from v0.7.0 preserved Building blocks. Reindexing updated ten entries on the first pass and zero on the second. Queries returned the same results before and after indexing. Chromium verified cross-field searches, filters, reload and mobile layout with flat files and SQLite. See the [search and upgrade guide](../full-text-search.md).

### v0.9.0 — Git integration

- [x] Record local commits for flat-file edits with panel, MCP and console attribution. Preserve unrelated staged work, keep private working copies outside Git and diagnose unsuccessful commits.
- [x] Verify author details, publication and discard in Chromium and upgrade an existing SQLite installation without changing its content.
- [x] Verify the standalone starter, Pro permissions and reference site with signed-in edits. See the [Git guide](../git-integration.md).

Released [v0.9.0](https://github.com/CaskStack/skriveri/releases/tag/v0.9.0) at `afb4c833`. The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49464982144) at `583d0beb` had the same Git tree. The panel, starter and Go race tests passed across SQLite, PostgreSQL, MySQL and MariaDB. The published module passed checksum verification. A v0.8.0 flat-file installation kept its content through upgrade and read a new edit after rollback. Chromium published two edits under the signed-in author and preserved an unrelated staged file.

### v0.10.0 — Static caching

- [x] Opt public HTML routes into bounded caching. Bypass previews, authenticated requests, forms and private content.
- [x] Verify publication and invalidation on both storage drivers and check site isolation in Pro.
- [x] Verify the release and pinned starter. See the [cache guide](../static-caching.md).

Released [v0.10.0](https://github.com/CaskStack/skriveri/releases/tag/v0.10.0) at `f5bb6797`. The [candidate](https://github.com/CaskStack/skriveri/actions/runs/49473449986) at `dc8355ce` had the same Git tree. The panel, starter and Go race tests passed, including the database driver suite on SQLite, PostgreSQL, MySQL and MariaDB. The Go proxy served the release commit and the module checksums matched.

The v0.9.0 upgrade preserved the About page on flat files and SQLite without a migration. Chromium checked working copies, publication, refresh and cache reuse on both drivers. Pro used the same path on separate hosts to verify site isolation and alternate-language links.

### v0.11.0 — Content API

- [x] Add opt-in, read-only JSON routes for published entries with explicit field selection and bounded pagination. See the [Content API guide](../content-api.md).
- [x] Verify visibility and permissions on both storage drivers and site isolation in Pro.
- [x] Verify the [public beta](https://github.com/CaskStack/skriveri/releases/tag/v0.11.0) at `f01c598` and pin the standalone starter to the published Go module.

[Core CI](https://github.com/CaskStack/skriveri/actions/runs/49486051255) passed, including the database contracts on SQLite, PostgreSQL, MySQL and MariaDB. Chromium verified pagination, selected fields, denied reads and invalid queries on flat files and SQLite after upgrading from v0.10.0. The About entry was unchanged on both drivers. Pro checked roles and site isolation by prefix and host.

### v0.12.0 — Redirects and SEO fields

- [x] Manage exact local redirects through a global set with revision history.
- [x] Share a standard SEO fieldset across blueprints and render it through an optional head callback. See the [setup and upgrade guide](../redirects-seo.md).
- [x] Verify the [public beta](https://github.com/CaskStack/skriveri/releases/tag/v0.12.0) at `4db8a21` and pin the standalone starter to the published module.

[Core CI](https://github.com/CaskStack/skriveri/actions/runs/49497056123) passed on `b3a175d` with the same tree as the release. The v0.11.0 About entry survived the upgrade unchanged on flat files and SQLite. Chromium checked 301 and 302 redirects, a rejected external destination, precedence over cached HTML and SEO edits on both drivers. Pro verified site isolation by prefix and host.

## How the work is run

A lead writes the plan, briefs workers, reviews and merges their branches, and runs the verification. Workers are chosen by what the task needs:

| Tier | Used for |
|---|---|
| **opus** | Work where a wrong design is expensive to undo: the content value model, the storage drivers and query planner, independent reviews. |
| **sonnet** | Well-specified implementation against a written contract: the panel's Go side, React pages, the site view model, service-layer changes, documentation that must be checked against code. |
| **haiku** | Mechanical work with an exact brief: lists and enumerations, console output, example content, stylesheets. |

Rules that held for forms and hold here: every worker starts from a named commit in its own worktree; the Go side of the panel is written first and documented in `docs/control-panel-contract.md`, and React is built from that contract; both storage drivers pass the shared contract tests; nothing ships with one driver only; every phase ends with `gofmt`, `go vet`, and `go test -race`, and the last phase runs the suite on SQLite, PostgreSQL, MySQL, and MariaDB and drives the result in a browser.

---

## Part A: the roadmap

In order, except that live preview (4) was built straight after structured content, ahead of 2 and 3, because pages built from blocks are hard to write blind. "Size" is relative to forms (= L).

| # | Feature | What it is | Size | Needs | Lead tier |
|---|---|---|---|---|---|
| 1 | **Structured content fields** (done) | `group`, `grid`, and `replicator` field types: nested and repeatable field values, so editors compose pages from blocks. | L | nothing | opus core, sonnet surfaces |
| 2 | **Navigation and page trees** (done) | Editor-managed menus (a nav is a tree of links to entries or URLs), and an ordered parent/child structure for a collection, with nested URLs. | M | 1 (a nav item's extra fields are a group) | opus storage, sonnet surfaces |
| 3 | **Asset metadata and image transforms** (done) | Alt text and captions per asset, rename and move, and resized images on demand with a cache. | M | nothing | sonnet |
| 4 | **Live preview** (done) | The public page for an entry rendered from unsaved values, beside the editor. | M | 1 (so blocks preview) | sonnet |
| 5 | **Blueprint editor and fieldsets** (done) | Edit blueprints, collections, and global sets in the panel; reusable field groups imported into blueprints. Reuses the form builder. | L | 1 | sonnet, opus review |
| 6 | **Working copies and scheduled publishing** (done) | Draft changes to a published entry; publish at a time. Already listed in "What's next". | M | nothing | opus storage, sonnet surfaces |
| 7 | **Full-text search** (done) | Database full-text indexes behind the same `Search` field, covering nested text. Already listed. | M | 1 | opus |
| 8 | **Git integration** (done) | Commit panel and agent changes to the content directory, with the editor as author; flat-file driver only. | S | nothing | sonnet |
| 9 | **Static caching** (done) | Serve rendered pages from a cache, invalidated on save. | M | 2 (to know what a save touches) | sonnet |
| 10 | **Content API** (done) | A read-only JSON API for headless use, over the same service layer and authorisation. | S | nothing | sonnet |
| 11 | **Redirects and SEO fields** (done) | A redirects list editors manage; a standard SEO group for blueprints. | S | 1 | sonnet, haiku |

Left out on purpose: roles, permissions, and several sites (Skriveri Pro's); a WYSIWYG rich-text editor (Markdown with a replicator covers the need; see "Structured content" in `docs/architecture.md`); Statamic's templating language, addon marketplace, and widget system.
