# Roadmap and execution plan

## Skriveri v1.0.0

**Working plan · 18 December 2026 · [Release candidate 3](../rc3.md)**

All [11 core features](#part-a-the-roadmap) have shipped in public beta. Keep the beta label while we prove three things. Editors can publish and recover their work. Developers can upgrade without unexpected changes to data or public output. Operators can restore a site and explain who can see each version.

**RC.3 collects the remaining human evidence.** A designer should be able to change the look of a populated site without editing Go or touching content. An editor should be able to publish and recover a page independently. Keep the [three observations and screen-reader walkthrough](#prove-the-editor-workflow) open until recorded. The v0.19.0 matrix records the existing public contracts. Revisit any additions during the release-candidate review.

| Milestone | Accountable lead | Completion evidence |
| --- | --- | --- |
| [v0.13.0](#protect-edits-and-public-output) | Core maintainer | Two writers cannot silently overwrite a protected edit. A blueprint change cannot silently widen a protected feed. |
| [v0.14.0](#prove-upgrades-and-recovery) | Storage maintainer | A populated v0.12 site survives upgrade, interruption and restoration on each supported storage path. |
| [v0.15.0](#prove-the-editor-workflow) | Panel and documentation lead | Browser journeys passed. Human checks moved to v0.16.0. |
| [v0.16.0](#themes-and-frontend-experience) | Starter and panel leads | Switch and roll back a design on a populated site. Close the deferred human checks. |
| [v0.17.0](#rich-text-editing) | Editor lead | Optional visual editing preserves existing Markdown, structure and accessibility. |
| [v0.18.0](#starter-kits-and-onboarding) | Starter and documentation leads | Install three kits independently and publish a first page in each. |
| [v0.19.0](#freeze-the-supported-contracts) | Package and integration lead | Published support matrix, compatibility checks, performance results and downstream builds. Last planned breaking changes. |
| [v1.0.0-rc.1](../rc1.md) | Release lead | Freeze features and begin evaluation. |
| [v1.0.0-rc.2](../rc2.md) | Release lead | Repeat the affected journeys on the integrity fixes. |
| [v1.0.0-rc.3](#run-the-release-candidate) | Release lead | Repeat the affected journeys and collect pilot reports on the Laravel Go v0.4.0 build. |
| [v1.0.0](#publish-and-support-the-stable-release) | Maintainer | Verified release artifact, upgrade guide, support policy and compatible consumers. |

Treat each unchecked item as work remaining. Link the tested commit, fixtures, CI run or anonymized observation when checking it off. A maintainer may cover several roles. Record any deferral with its destination and approval. Start compatibility snapshots, downstream tests and performance baselines now. Release dates depend on pilot availability and results.

## What the review found

Historical baseline at v0.12.0. See the milestone records below for subsequent fixes.

Reviewed [main at d78a116](https://github.com/CaskStack/skriveri/tree/d78a1165b4290d29f66e126a6e841a86d9b8b53e) and its [passing CI run](https://github.com/CaskStack/skriveri/actions/runs/49503164944). The [beta record](#beta-release-milestones) includes browser checks, starter upgrades and Pro integration. Keep the shared storage contracts, Go race tests, panel tests and bundle comparison. The findings below come from source and documentation review. They identify cases to reproduce and test, with no claim of an observed production incident.

| Evidence today | Why it affects 1.0 |
| --- | --- |
| [Entry patches](../../entries_patch.go) read, check and save separately. The optional timestamp compares whole seconds. [Global patches](../../globals_patch.go) use a similar sequence. [Live edits](../../resources/js/pages/Entries/Edit.tsx) lack the working copy's version check. | A successful response alone cannot tell an editor whether a concurrent change survived. |
| [Content API selection](../content-api.md#decide-what-to-share) intentionally includes future children of selected compound fields. | Adding a field to an editorial group can change public JSON without a route change. This is a documented beta behavior that needs a deliberate migration. |
| [Storage copy](../../storage/copy.go) keeps earlier writes on error. The [database check](../../store.go) counts entries and can overlook absent search columns. [Exports](../operations.md#back-up-the-site) omit working copies, submissions and uploads. | A clean preflight or export alone cannot establish recoverability. |
| [CI](../../.github/workflows/tests.yml) exercises fresh installs and upgrades from v0.3.1. The [form browser test](../../forms_site_browser_test.go) runs in CI, where it fails rather than skips when Playwright is missing. | A green run does not establish that two signed-in editors can safely complete a release on an upgraded site. |
| [Core](../../go.mod) pins Laravel Go v0.4.0. At review, the Pro and reference website module files still required Skriveri v0.11.0. | Candidate tests and actual dependency adoption need separate evidence. A module declaration alone does not identify a deployed binary. |

## Protect edits and public output

**v0.13.0 · Released as a [public beta](https://github.com/CaskStack/skriveri/releases/tag/v0.13.0).** See the [client and feed upgrade guide](../content-integrity.md).

[CI](https://github.com/CaskStack/skriveri/actions/runs/49620083210) passed on `eb7677a` with the same tree as `b056d6f`. The published module matched the tagged files. The v0.12 About page and redirect data survived upgrades on flat files and SQLite. Two Chromium sessions verified reapplication of independent edits and explicit choices for competing redirect rules on both drivers. Local Pro tests passed after updating test clients to send versions.

- [x] **Storage and service layer.** First write a failing test with two clients reading the same entry or global. Submit within one second, changing both the same field and different fields. Add an opaque revision token checked atomically with the write. Use the supported single writer for flat files and separate connections for databases. Include redirects, publish versus live save, and a delayed scheduled copy. Require an explicit policy for unconditional Go writes. Document the limits of direct filesystem edits.
- [x] **Public API.** Introduce explicit nested field selection or a reviewed schema snapshot. Add a child to an exposed group, grid and replicator in list and detail fixtures. Require unchanged output until approved. Give v0.12 users a way to list existing exposure, preserve intended fields and see a diff before switching. Document any compatibility mode and its removal date.
- [x] **Panel, CLI and MCP.** Route writes through the same service. Return a typed conflict, keep the losing editor's input, show the current version and offer comparison and deliberate reapplication. Scripts must distinguish conflict from validation errors without parsing prose. Specify how old clients without a token upgrade.
- [x] **Acceptance.** Run the race cases on both drivers. One protected write wins and the other reports a conflict without changing live content or discarding the draft. Reapplication preserves both intended changes. Verify that a stale publish and a denied actor cannot bypass the checks. Test anonymous, authenticated, preview and cross-site reads against the same public fixtures.

See the [v0.12 performance and interface baseline](baseline-012.md).

**First pull requests, in dependency order**

1. Capture the current write and feed fixtures, including stale writes within a second and a new child field. Add baseline performance measurements and the public interface inventory.
2. In parallel, implement atomic version checks and nested output selection behind explicit opt-ins. Include migration fixtures and shared storage tests with each change.
3. Connect panel, CLI and MCP clients, document the default transition and run the two-editor scenario. Publish the beta only when its supported editing paths use the checks by default.

## Prove upgrades and recovery

**v0.14.0 · [Upgrades and Recovery](../operations.md#upgrade-to-v0140).** [PR #39](https://github.com/CaskStack/skriveri/pull/39) includes the [shared fixture](../../recovery_fixture_test.go) and [restore drill](../../scripts/recovery.sh). See [interrupted imports](../transfer-recovery.md) and [Git recovery](../git-integration.md#operating-safely).

**Fixture contents.** Include nested pages, blocks, terms, redirect rules, SEO, a revision, a scheduled copy, an image, a private form upload and a queued notification. Record IDs, relationships, expected URLs, content hashes and publication state. Exclude only documented regenerated values.

- [x] Add populated upgrades from v0.12.0 and the preceding beta alongside the existing starter checks. Test flat files, SQLite, PostgreSQL, MySQL and MariaDB. Deliberately omit a required migration. The read-only doctor check must identify the missing capability and name the corrective step. Migrate and reindex, then verify saves, search, rendering and scheduling.
- [x] Preflight imports for invalid values and conflicts before writing. Interrupt a transfer after definitions and again during entry writes. Report completed and remaining work. Prove a safe retry or a documented return to the previous snapshot without duplicates. Test flat file → database → flat file with revision transfer enabled.
- [x] Follow the [recovery guide](../operations.md#restore-a-backup) on an empty host with outbound delivery disabled. Restore the matching binary, databases, configuration, media and private storage. Compare the fixture manifest. Confirm a draft stays private, the upload remains protected and a resumed scheduler publishes once. Record elapsed time and the newest recovered change.
- [x] Simulate a failed revision or Git write after a content save. The editor and operator must be able to tell what was saved, what history is missing and how to retry without replaying the content change. Repeat time-sensitive form and scheduling checks in UTC and America/Los_Angeles, including a daylight-saving transition.

## Prove the editor workflow

**v0.15.0 · [Released](https://github.com/CaskStack/skriveri/releases/tag/v0.15.0) with human validation deferred to v0.16.0.** [Starter update](https://github.com/CaskStack/skriveri/pull/42) and [published module checks](https://github.com/CaskStack/skriveri/actions/runs/49656875841). [PR #41](https://github.com/CaskStack/skriveri/pull/41) adds a [training site and pilot sheet](../editor-pilot.md). Record human evidence separately from [automated browser results](https://github.com/CaskStack/skriveri/actions/workflows/editor.yml). The screen-reader walkthrough and three editor observations remain open.

**Test what an adopter receives.** Use the published module without a workspace override and a separate checkout using the release source. Supply an optional training configuration with history, redirects and SEO enabled. Keep existing installations opt-in.

- [x] Require a browser job with installed tooling and a nonzero executed test count. Use two editor sessions and an anonymous visitor on flat files and SQLite. Create a page, correct nested errors, add an image and alt text, reorder navigation, preview, schedule, resolve a conflict, publish, redirect the old URL and restore a revision. Verify the visitor's response after each transition, including a warm cache.
- [ ] Check keyboard operation, visible focus, error announcements, dialog focus return, reordering without dragging, narrow screens and 200% zoom. Pair automated checks with a screen reader walkthrough. Record browser and assistive technology versions, applicable WCAG 2.2 AA findings and fixes. Any critical task without an accessible completion path blocks release.
- [ ] Observe at least three first-time editors across the pilots. The proposed target is for each editor to publish and recover a page without maintainer intervention. Record time to first publish, failed steps and help requests. Repair the highest-friction steps and retest. Update the [handbook](../editor-handbook.md) and [coverage inventory](../coverage.md).

## Themes and frontend experience

**v0.16.0 · Starter engineering completed in [PR #51](https://github.com/CaskStack/skriveri/pull/51).** A theme owns presentation. A kit may also supply schemas and sample content on a fresh site. Keep existing application routes, Inertia pages and embedded views working without theme configuration.

- [x] **Design presets.** [PR #43](https://github.com/CaskStack/skriveri/pull/43) adds [Classic and Nord](../../starter/README.md#change-the-design). [Starter tests](../../starter/cmd/theme/main_test.go) cover invalid settings, contrast, repeated activation and rollback. [All four Chromium runs](https://github.com/CaskStack/skriveri/actions/runs/49667586023) checked light and dark accents, keyboard focus on the skip link and byte-for-byte stylesheet restoration on flat files and SQLite.
- [x] **Templates.** Document layout, page, collection, partial and block lookup with fallback to host defaults. Implement one override end to end with Go HTML templates. Test escaping, missing blocks, head metadata, navigation, forms, SEO and previews. Keep template installation under developer control.
- [x] **Management.** Add scaffolding, trusted local installation, compatibility checks and isolated preview before activation. Reject unsafe paths and incompatible packages. Verify cache invalidation and rollback on both drivers with unchanged content, URLs, drafts and uploads. Expose shared operations with machine-readable results and explicit permissions.
- [x] **Appearance.** Give editors a Fjord panel for approved logo, icon, colors, type, width, spacing, header, footer and dark mode settings. Include responsive preview, reset and contrast feedback. Verify authorization and site isolation. Editors cannot supply executable templates or arbitrary CSS.
- [ ] **Human validation.** Complete both open items under [Editor Workflow](#prove-the-editor-workflow) using the [pilot sheet](../editor-pilot.md). Include a theme change and rollback in the walkthrough. Recheck critical fixes before release.
- [x] **Integration.** Pro and the reference website passed with the published v0.19.0 module and the RC.1 checkout. Their beta pins are in separate pull requests. See the [release record](../rc2.md).

## Rich-text editing

**v0.17.0 · [Public beta](https://github.com/CaskStack/skriveri/releases/tag/v0.17.0).** [PR #44](https://github.com/CaskStack/skriveri/pull/44) shipped optional visual Markdown editing and included the Classic and Nord presets. No separate v0.16.0 beta was published. See the RC.1 theme changes and remaining human validation above. The v0.17.1 patch corrects the version reported by the panel and MCP.

- [x] Verify [Chromium editing and publishing](https://github.com/CaskStack/skriveri/actions/runs/49675399594) and [cross-client tests](../../visual_markdown_test.go) on flat files and SQLite. The checklist below tracks the broader milestone.

- [x] Add an [opt-in visual draft](../visual-editing.md) for Markdown fields. [Round-trip fixtures](../../resources/js/lib/visualMarkdown.test.ts) and [panel tests](../../resources/js/fields/VisualEditor.test.tsx) cover source preservation, explicit application, discard and refusal of stale edits. The storage contract remains Markdown.

- [ ] Prototype headings, emphasis, lists, quotes, internal links, images with alt text, captions and blocks. Test paste from Word and Google Docs and keyboard-only use. Document the editor dependency decision and accessible fallback.
- [ ] Define a portable representation and round-trip fixtures before committing to storage. Preserve old Markdown, unknown blocks and references. Surface lossy conversions before saving. Sanitize pasted and rendered content and test equivalent validation across panel, CLI and MCP.
- [ ] Exercise preview, conflict handling, search, public API selection, scheduled publishing, revisions, export and restore on both drivers. Repeat the pilot editing tasks and screen-reader walkthrough on the new field.

## Starter kits and onboarding

**v0.18.0 · [Public beta](https://github.com/CaskStack/skriveri/releases/tag/v0.18.0).** [PR #47](https://github.com/CaskStack/skriveri/pull/47) shipped [three starter kits](../starter-kits.md). [All four editor jobs passed](https://github.com/CaskStack/skriveri/actions/runs/49685133835). Let a first-time user choose a design, add content and publish.

- [x] Ship Nord for editorial sites, Fjord for software sites and Vingård for hospitality. Include original or appropriately licensed sample assets, reusable blocks, menus, forms and accessible layouts. Keep the public design independent of the panel.
- [x] Provide a guided first run and reproducible command-line install. Show the files and requirements up front. Refuse collisions, keep credentials and submissions out of kits and test interrupted installs and retry.
- [x] Install each kit from a clean checkout and a published module. Measure time to first publish, replace sample content, test small screens and keyboard navigation, switch designs and restore a backup. Publish a designer guide and a worked extension example.

See the [kit sources](../../starter/kits), [installer tests](../../starter/cmd/kit/main_test.go) and [publication and restore journey](../../scripts/kits/run.sh). The [editor workflow](../../.github/workflows/editor.yml) records automated timings for both module sources. These include compilation and test time. Human editor observations remain separate.

## Freeze the supported contracts

**v0.19.0 · [Public beta](https://github.com/CaskStack/skriveri/releases/tag/v0.19.0).** [PR #49](https://github.com/CaskStack/skriveri/pull/49) records the candidate contracts and measurements. Keep the lowercase Go module path. Start with Go 1.27.1 or later in the tested 1.27 line and the pinned Laravel Go version. Reconfirm the precise matrix at RC. A beta dependency is acceptable only if the maintainer can support a named combination and isolate incompatible upstream changes. Otherwise hold at RC.

- [x] Publish a stability table for exported Go packages, storage interfaces, extension hooks, content files, configuration, migrations, template helpers, HTTP JSON, CLI JSON and MCP tools. Identify internal panel payloads and experimental APIs explicitly. Include theme settings, template fallback, kit manifests and rich-text serialization. Capture v0.12 fixtures, record intentional changes and freeze the candidate fixtures here.
- [x] Run Go API diffs, compile a small external host and extension, compare JSON and error fixtures, and check MCP discovery in writable and read-only modes over both transports. Require new storage capabilities to use optional interfaces where feasible. For 1.x, document deprecations and replacements before removal in a future major release.
- [x] Test the starter, Pro and reference website against both a candidate checkout and a published module. Record resolved versions. Verify permissions, host and prefix isolation, preview privacy, cache behavior, agent access and denied operations. Keep private downstream tests outside public fork jobs.
- [x] Establish reproducible measurements at 1,000 and 10,000 entries with nested fields and a realistic redirect list. Record hardware, driver, dataset, concurrency, cold and warm p95 latency, query counts and peak memory for rendering, listing, search, saving and publishing. Repeat three times. As a proposed threshold, investigate any regression above 20% in median p95 latency or peak memory versus v0.12 on the same runner. Publish measured limits and resolve unexplained regressions before RC.
- [x] Publish a private security reporting route, affected-version policy and patch owner. Review dependencies and defaults. Verify production panel denial without authorization, HTTP MCP disabled by default, read-only operation, private uploads, form delivery boundaries, and preview exclusion from shared caches. Record findings privately where appropriate.

### Verification for v0.19.0

- See the [stability matrix](../compatibility.md), [reviewed Go differences and external application](../../scripts/compat-go/README.md) and [client fixtures](../../scripts/compat-wire/README.md). The new storage capability is optional. Four MCP update and patch tools require version tokens.
- [Downstream checks](../downstream.md) cover the starter, Pro and reference site. Keep private test code in private projects.
- [Performance measurements](../performance.md) compare both versions with the same in-memory SQLite dataset. The measurements do not establish capacity for a production deployment.
- Follow the [reporting policy](../../SECURITY.md) and [deployment checks](../security.md).

**Candidate review.** See the [release record](../rc3.md), dedicated performance run and downstream checks. Complete human validation before stable.

## Run the release candidate

**v1.0.0-rc.3 · [Repeat evaluation on Laravel Go v0.4.0 after the delivery and write fixes](../rc3.md).** Invite one independent editorial team and use a maintained reference site such as GetSkriveri.com for the other pilot. Arrange access and consent separately. Cover one flat-file site and one database site. Start editor observation with the beta and repeat the critical tasks on the exact candidate.

### RC.3 automated evidence

The [core run](https://github.com/CaskStack/skriveri/actions/runs/50679981048) and [editor run](https://github.com/CaskStack/skriveri/actions/runs/50679981139) passed on [6c6beb8](https://github.com/CaskStack/skriveri/tree/6c6beb81ac6e171e18ce877c3aba6bd355d58d74). The following local checks used that runtime with the expanded test harness, Go 1.27.5 and Laravel Go v0.4.0.

- The shared storage contract passed under the Go race detector on flat files, SQLite (`modernc.org/sqlite v1.62.0`), PostgreSQL 16.16, MySQL 8.0.46 and MariaDB 10.11.20. No server contract skipped.
- The [recovery drill](../operations.md#rehearse-the-upgrade-from-source) passed all 50 combinations of five source releases, two time zones and five storage paths. All 50 manifests matched through restore and re-upgrade. Both restarts passed in every case. Synthetic restores took up to seven seconds at whole-second resolution. Measure each pilot site's own recovery time.
- All four [editor journeys](../coverage.md#editor-workflow-evidence) passed on the checkout and published RC.3 with flat files and SQLite. Local runs used Playwright 1.63.0 and Chromium 153.0.8010.0. The zoom check used Chromium 156.0.8078.79's built-in 200% setting in a disposable profile because the local browser disallowed the CI extension. The viewport measured 720 CSS pixels at 200%.

### Remaining release decisions

- [ ] Run at least one full publishing cycle on each site over a proposed 14-day observation window. Include a scheduled change, concurrent edit, rollback, backup restore and operator handoff. Collect only redacted results and record the candidate commit and resolved module.
- [ ] Review every failure. Block on confirmed data loss, unintended disclosure, unauthorized writes, broken supported upgrades, failed recovery, inaccessible critical tasks or an incompatible frozen contract. Assign all other issues an owner, impact, workaround and target release.
- [ ] For a blocker, ship another RC, add a regression test and repeat affected journeys. Restart the observation window for a change to persistence, authorization or publication semantics. If pilot evidence is missing, stay at RC.
- [ ] Attach a release record with the exact commit, CI links, driver and dependency matrix, API diff, recovery manifest, browser and accessibility results, pilot reports, performance comparison, remaining risks and maintainer sign-off.

## Publish and support the stable release

**v1.0.0 · Release only after the candidate passes.** The maintainer reviews the release record and confirms a named support owner. A calendar date alone cannot clear an open blocker.

1. Prepare a migration guide from v0.12 and the last beta, including deprecated behavior, rollback steps, known limits and the supported version matrix. Rehearse on a clean consumer. Limit changes since the accepted RC to reviewed release metadata and documentation. Rerun CI on the final commit.
2. Tag that commit and publish the stable release. Verify its module archive and checksums, then build a clean consumer without local replacements. Update the standalone starter, Pro and reference site dependency pins through their own reviewed changes. Confirm the site, documentation and agent index describe the version users receive.
3. Monitor reported regressions, publication failures and upgrade problems during the first 30 days. Prioritize fixes in 1.0.x. If a critical problem appears, pause promotion, publish mitigation and recovery instructions, and issue a new patch without moving the tag.

### Scope after 1.0

Keep roles and multisite policy in Pro. Require a demonstrated use case before adding GraphQL, a marketplace, a dashboard widget system, a visual page builder or another template language. Revisit richer forms, taxonomy hierarchies, term and global previews, collaborative editing, distributed cache invalidation and a broad Fjord redesign after pilot feedback. Fix accessibility and workflow defects as they surface. Document the single-writer flat-file model and per-process cache expiry throughout 1.x.

---

## Beta release milestones

The remaining sections preserve the original beta plan and release evidence.

The beta milestones below record tested commits, CI results and upgrade checks.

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

Original scope before the v0.17.0 visual editing proposal: roles, permissions, and several sites (Skriveri Pro's); a WYSIWYG rich-text editor (Markdown with a replicator covers the need; see "Structured content" in `docs/architecture.md`); Statamic's templating language, addon marketplace, and widget system.
