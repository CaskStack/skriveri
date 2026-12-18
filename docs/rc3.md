---
title: Evaluate Skriveri 1.0.0-rc.3
description: Upgrade an RC.2 installation to Laravel Go v0.4.0 and verify the delivery, write and panel fixes.
type: how-to
audience: developer
since: "1.0.0-rc.3"
---

# Evaluate Skriveri 1.0.0-rc.3

Install v1.0.0-rc.4. The v1.0.0-rc.3 tag cannot be downloaded with `go get`, because it holds a file named `content/nul.go` and Go refuses `nul` as a file name since Windows reserves it. RC.4 renames that file and changes nothing else, so this guide covers both.

Use an isolated site for evaluation. The [GitHub prerelease](https://github.com/CaskStack/skriveri/releases/tag/v1.0.0-rc.4) records the commit and test runs. The feature freeze continues. See the [compatibility matrix](compatibility.md) for supported versions and the [RC.2 guide](rc2.md) for earlier upgrades.

RC.3 moves the host to Laravel Go v0.4.0, lets a failed form delivery be sent again, adds an optional version check to the remaining MCP write tools, makes the panel's menu, page tree and term editors check the version, and fixes several panel journeys. It also makes flat-file saves check the file on disk, keeps a read-only MCP server from writing content, keeps revision copies complete, and refuses NUL characters in content on every driver. The review fixes give console and MCP errors the same details, page exports and lists safely, add opt-in limits to the email and webhook connectors, and close gaps in term rewrites, revisions and public routes.

## What changed

### The host needs Laravel Go v0.4.0

Skriveri now requires `go.laravel.com v0.4.0`. Follow the framework's own upgrade guide for v0.3.0 and v0.4.0 (`docs/upgrade.md` in the installed module). Two of its changes reach every host:

- **Your user type implements `auth.Authenticatable`.** Add `AuthIdentifier`, `AuthPassword` and `AuthRememberToken` to the type you pass to `auth.Session`, `auth.ModelUsers` or `laravel.Users`, with value receivers. `AuthIdentifier` must return the same text as before (`strconv.FormatInt(u.ID, 10)` for an `int64` ID), or existing sessions and remember cookies stop matching their users. The starter's [`models/user.go`](../starter/models/user.go) shows the three methods.
- **A CSRF mismatch is a `403` with `X-CSRF-Error: token-mismatch`**, not a `419`. The control panel's own client reads the header and still tells the editor to reload. A script that calls the panel's JSON endpoints, or a host page that checked for `419`, must check the header instead, so that other `403` responses, such as a refused permission, are not treated as an expired page. See the [control panel contract](control-panel-contract.md#calling-the-json-endpoints-csrf-and-headers).

### Page trees

A page tree write that hides a published page, by placing it under a draft, scheduled or missing ancestor, or shows one again by moving it out, now also needs publish permission in the collection. Without it, the panel, `save_page_tree`, `move_page`, `skriveri:tree:save` and `skriveri:page:move` refuse with `forbidden`. An editor with only edit permission can still reorder pages whose visibility does not change. See [page trees](page-trees.md#arrange-and-publish).

A deleted page now keeps its place in the tree until the next save. Restoring it returns it with its deleted children, and restoring a child while its parent is still deleted puts the child where the parent was.

### Flat-file saves over unreadable files

The flat-file driver no longer writes over a file it could not read. Saving an entry with that file's slug, new or renamed onto it, fails with `slug_taken`. In Go it is a `*storage.SlugTakenError` whose `File` names the file and whose `ID` is empty. A restore over such a file answers `409 slug_taken` with `file` in the panel. A term save with that slug fails with an error naming the file. Fix or remove the file (`skriveri:doctor` says why it could not be read), or choose another slug.

### Flat-file writes check the file on disk

A versioned save or delete of an entry, term or global set reads the file first. A file that another process changed since the store last read it, or removed, is a `version_conflict` and is not overwritten. Unversioned writes are unchanged. The check is not a lock: a change made between the read and the write is still missed, so [one writer](working-copies.md) remains the rule. The watcher no longer rescans the directory after the store's own saves and deletes, so a save on a large flat-file site costs less.

On Linux, macOS and the BSDs, the next writer takes over a working-copy lock whose holder has died. The holder keeps an exclusive `flock` on a `held` file in the lock directory, which the system releases when the process ends, so nothing is taken over on a timer. On Windows, and for a lock left by an older version, a stale lock directory still needs the manual recovery in [working copies](working-copies.md). A working copy is synced to disk before it is renamed into place, and the directory is synced after the rename, so a power loss after a save keeps it.

### Read-only MCP servers leave content files alone

`skriveri:mcp --read-only` on the flat-file driver no longer writes to a content file that lacks an `id` or timestamps when it loads it. Such an entry gets an ID derived from its collection, site and slug, the same on every load, and its file keeps its text until a writing process saves it. That ID is held in memory only. A writing process gives the entry its own ID when it writes the file, so an ID an agent took from the read-only server before that does not carry over. The same read-only process also no longer answers `not found` for an ID after an edit to the file.

### Revision copies keep every revision

`skriveri:export --with-revisions` could drop a subject's older revisions without an error. A subject with more than 500 revisions lost them all when its page held an unreadable file, and a revision saved during the copy shifted older ones past the copy. The copy now pages to each subject's revision count and counts again while the subject grows, copying a revision seen twice once.

### Content values refuse NUL on every driver

A string at any depth, and a map key, in an entry's or global set's field values, a term's title or field values, or a form submission may not hold U+0000. Every driver refuses one with `nul_character`, naming the field, because PostgreSQL stores neither `text` nor `jsonb` with that character. Before, SQLite and flat files accepted such a value and PostgreSQL refused the save. A form definition is not checked on save.

A revision drops U+0000 from its actor and message, and cuts its actor's ID and name to 255 characters, the width of the database columns. A saved change therefore never loses its revision because of them.

### Re-registering the store

A second `Register` that changes the content path, driver, connection, supplied store, or watch or Git setting now closes the opened store, so the next call opens the new one. Before, the first store stayed open. A supplied store whose type cannot be compared no longer makes a second `Register` panic. `CreateCollection` and `CreateGlobal` delete the blueprint they saved when saving the definition fails, so a failed create leaves no half-made collection.

### Form redelivery

A stored submission whose connections could not be dispatched, because the queue refused a job or a connector could not be called, is now kept without a finalized time instead of being marked finalized. Its listeners wait. Send it again with any of these:

- `./site skriveri:submission:redeliver <form> <id>`
- the `redeliver_submission` MCP tool
- `CMS.RedeliverSubmission` in Go

`skriveri:doctor` and the dashboard list every stored submission that is not finalized, not spam, not fake and older than 15 minutes, with the exact command to run. They show 20 for each form and a count of the rest. The list is read from the submission store, so a run in any process sees it. Delivery failures are also kept in the application's cache, so a failure on a queue worker reaches `skriveri:doctor` in another process. Use a cache store the processes share.

`Submission.Dispatched` holds the IDs of the connections already sent. A redelivery sends only the others, and files already moved to the assets keep their paths. While a submission is delivered it is claimed, in the process and in the cache. A second redelivery, or marking it as spam or not spam, is refused with `form_delivery_failed` until the first is done. A spam, finalized or currently delivering submission is refused. The upload prune keeps the files of a submission that is not finalized until it is redelivered or deleted.

A connection can still be sent twice in three cases:

1. The process stops between sending a connection and recording it.
2. The submission cannot be saved after a connection was sent. The failure is reported.
3. A delivery takes longer than the claim's 15 minutes.

When the cache does not answer, the claim cannot be taken. The submission is then stored without dispatching anything, the files of `store: true` fields are moved to the assets as usual, and `skriveri:doctor` lists it for redelivery once the cache answers.

The database driver finds these submissions with `finalized_at is null`. That column has no index of its own. The query uses the existing form, site and status index and filters the rest, so its cost grows with the number of real submissions a form keeps. Prune old submissions with `retention_days` on busy forms.

### Version checks on the remaining MCP write tools

Ten write tools take an optional `if_version`: `delete_entry`, `restore_revision`, `save_term`, `rename_term`, `delete_term`, `save_navigation`, `save_page_tree`, `move_page`, `save_form` and `set_asset_metadata`. With it, the tool changes nothing when the content changed since that read and fails with `version_conflict`. Without it, the tool writes as before. The same check is available in Go through `WithExpectedVersion`.

The reads they pair with now return a `version`, and some write results carry one too:

| Tool | Result |
| --- | --- |
| `get_page_tree`, `save_page_tree` | `{tree, version}` |
| `move_page` | `{moved, version}` |
| `get_navigation`, `save_navigation` | `{navigation, version}` |
| `get_form`, `save_form` | `version` added to the result |
| `list_terms`, `save_term` | each term has `version` |
| `list_assets` | each asset has `version`, of its metadata |

The new `get_term` tool reads one term with its `version`, and stays in a read-only server.

Entries, global sets and terms are checked by the store at the moment it writes, on both drivers. Menus, page trees, forms and asset metadata are checked under a lock in the process that writes them. Two processes writing the same menu at once, such as an MCP server and the control panel, are not guarded against each other. See [version preconditions](agents.md#version-preconditions).

### Version checks on menu, page tree and term saves in the panel

The menu, page tree and term editors used to save without a version, so the latest save silently replaced a newer one. Their pages now carry `live_version`, and `PUT /navigation/{handle}`, `PUT /collections/{collection}/tree` and `PUT /taxonomies/{taxonomy}/{term}` take it back as `version`. A stale or missing version answers `409` with `version_conflict` (a redirect with that error for Inertia). The editor keeps its edits and shows the newer values in **Review newer changes**, as the entry and global editors do. A menu's links and a page tree's order are compared as a unit. In a page tree, pages deleted since are left out and new ones go last at the top level. Creating a menu or a term sends no version. See [Protecting live edits](control-panel-contract.md#protecting-live-edits).

### New console commands

- `skriveri:entry:create {collection}` creates an entry from `--data` JSON, as a draft unless `--status` is given.
- `skriveri:entry:update` takes an ID or a collection and slug. It requires `--if-version` from `skriveri:entry --json`, or `--force`.
- `skriveri:entry:delete` takes an ID or a collection and slug.
- `skriveri:submission:redeliver {form} {id}` sends a failed delivery again.
- `skriveri:entries:deleted {collection}` lists the entries deleted while the collection's revisions were on and not restored since.
- `skriveri:asset:folder:create` and `skriveri:asset:folder:delete` make and remove an asset folder. Only an empty folder can be deleted.
- `skriveri:asset:references {path}` lists what names an asset.

All take `--json`. See [agents](agents.md#creating-updating-and-deleting-entries-on-the-console).

### New MCP tools

`list_deleted_entries`, `list_asset_references`, `create_asset_folder` and `delete_asset_folder` bring the last four commands to agents. The two reads stay in a read-only server, and the two folder tools do not. They call the same service methods as the commands and the panel. A writable server now offers 57 tools and a read-only one 25. See [agents](agents.md#tools).

### Control panel

- Back and Forward in the browser now ask before leaving an entry, global, term, form or form builder page with unsaved edits.
- A working-copy save that conflicts no longer drops the form. When the copy itself changed, the editor compares the form with the newer copy and saves again. When the live entry changed under the copy, the form keeps its values, Save is disabled and the discard option appears.
- In the visual editor, Enter in a non-empty heading or quote splits it instead of turning it into a paragraph. Text such as `**Note:**text`, which the site shows literally, opens in the source editor instead of showing as bold.
- Subtle text and strong borders meet WCAG AA contrast in light and dark mode.
- The menu editor searches a collection's entries instead of loading every entry with the page.

### Flat-file submissions

A count or list of a form's submissions that filters on status, fake, dates or finalization used to parse every file of the form on each call, so the panel's list and each page of an export re-read everything. The flat-file driver now keeps what those queries filter on for each file, by its modification time and size. Such a query stats every file and parses only new or changed ones, and a list parses just its page. A file the system could not read, such as one hit by a transient `too many open files` or a permission fixed later, is read again by the next query. Only an error in a file's contents is remembered until the file changes. A form's submission limit counts from the same summaries, and an unreadable file now takes a place instead of refusing every submission to a limited form.

### Console and MCP output for agents

- **Console errors carry MCP details:** a console `--json` `validation_failed` error now carries the same details as the MCP error. Each failing field has its `path` and `params`, and the error names the `collection`, `entry` and `blueprint` (null when unknown), or the taxonomy, term, global set or form.
- **More MCP errors carry details:** `slug_taken` from `restore_revision`, `working_copy_conflict` and the structure errors now carry details. `save_form` errors add `field` and `rule` beside `path` and `message`.
- **Filter checks:** `list_entries` refuses a filter on a field the blueprint does not have, or with a value of the wrong type. A multiple-select field takes a list of values. The JSON Schema a blueprint exports agrees with validation.
- **Paging:** `skriveri:entries` and `skriveri:terms` take `--offset`, and `--with-total` prints a `pagination` object with the total. Without it, `--json` still prints a bare list. `list_assets` pages within a folder.
- **Forms JSON:** `skriveri:forms --json` adds the `submissions` object that `list_forms` returns, and keeps its flat counts.
- **`delete_asset`:** looks up references before it deletes, so it no longer reports an error for a delete that succeeded.
- **Console contract:** every console command's `--json` success and error output is pinned in the [wire contract](../scripts/compat-wire/README.md).

### Forms

- **Queued deliveries:** a queued delivery of a stored submission reads the submission again before it sends. One that was deleted or marked as spam since is skipped. [Forms](forms.md) explains how to keep payloads in `failed_jobs` within your retention period.
- **Exports:** an export pages by submission ID, so a save or delete while it runs no longer repeats or skips a row. A submission that arrives during the export is left out. `--include-removed`, or `include_removed=1` in the panel, adds columns for values under handles the form no longer has.
- **Webhooks:** a webhook that answers with a redirect (3xx) is not retried. Set `SKRIVERI_FORMS_WEBHOOK_SECRET` to sign every delivery.
- **Email connector:** optional allowlists limit the views, mailers and senders a connection may use: `SKRIVERI_FORMS_EMAIL_VIEWS`, `SKRIVERI_FORMS_EMAIL_MAILERS` and `SKRIVERI_FORMS_EMAIL_SENDERS`. `SKRIVERI_FORMS_EMAIL_FIXED_RECIPIENTS=true` refuses `field:` recipients, which visitors type in. All are off by default.
- **Uploads:** an upload field with `random_names: true` prefixes kept files with random characters, so their public URLs cannot be guessed.
- **Rate limits behind a proxy:** [Security](security.md) explains why the submission and MCP rate limits need the host's trusted proxies set behind a proxy.

### Revisions

- **Restore checks the version:** restoring a revision in the panel sends the version the editor saw, so an edit made since is a `version_conflict`.
- **Deleted entries:** the revisions of a deleted entry are no longer readable from another site.
- **Large integers:** the panel still shows an integer above 2^53 rounded, as the browser holds it. A save keeps the stored integer unless the editor changes it. See the [control panel contract](control-panel-contract.md).

### Public site and taxonomies

- **Future dates:** an entry in an undated collection can no longer be published with a future date, where it would be hidden. The save is refused with a `date` problem. An entry that was already live keeps working.
- **Term rename and delete:** renaming a term that entries use, or deleting it from them, needs the right to save each entry it rewrites. A working copy that was current with its entry gets the same change, so a scheduled one still publishes.
- **`Show` routes:** a `Show` route checks every parameter, such as `{category}` in `/blog/{category}/{slug}`, so a wrong value is a 404, not a duplicate page.
- **Term counts:** public counts leave out pages hidden by their place in the page tree. Listings count an entry once per term, as `save_term` does.
- **Redirects:** an invalid redirect rule still turns off all redirects, as before, and each affected request now logs a warning naming the rule.
- **Static cache:** the cache key normalizes the `Accept-Language` header, so equivalent headers share a page.
- **Page-tree lookups:** `CMS.EntryURLs` and `CMS.BreadcrumbTrails` read the page tree once for a whole list of entries.
- **Starter kit:** installing a kit copies `AGENTS.md`, `.mcp.json`, `.agents/` and a README.
- **Validation:** required text that is only whitespace is refused, and a grid's `max_rows` ignores empty rows.

### Other fixes

- Public listings of a collection with scheduled entries are paged in the store when it has at most 200 scheduled entries, instead of reading the whole collection.
- Image variants no longer share one lock. Cached variants never wait, and only cold transforms are limited.
- Deleting a form takes the same lock as saving one, so a versioned save cannot undo a delete.
- **Flat-file watcher:** the watcher keeps a record of the store's own writes for a few seconds, so an event that arrives late does not reload the whole tree.

### Documentation corrections

The known limits now say that the flat-file driver needs a single writer. The store watches its directory and reloads on external changes, but a write from another process can still be overwritten in the window before the reload. They also say that a save without an expected version replaces the stored value, that a protected save to a custom repository without `VersionedWrites` fails instead of going unchecked, that the static page cache is per process, and that live preview memory depends on the cache store. The README's Go requirement now matches `go.mod`, and it no longer lists S3 as supported: Skriveri's tests do not cover S3 disks. The `CreateAssetFolderJSON` comment now says a missing parent folder is created.

### Continuous integration

The test workflow also runs when a version tag is pushed, and its first test fails the run when the tag is not `v` plus `skriveri.Version`. The root package's tests run on PostgreSQL, MySQL and MariaDB as well as SQLite. The form browser test runs in CI and fails, instead of skipping, when Playwright is missing. The getting-started check builds the starter from the tag the guide names, or from HEAD with a warning when that tag does not exist yet, and the CI log says which.

The workflows pin their actions to commit SHAs, and test jobs have timeouts. A new job builds and tests the example application. The starter upgrade job covers RC.1 and RC.2 and runs the migrations. The dist check also fails on new files left by a build. The dependency review also runs weekly.

## Upgrade from RC.2

1. Pause writes, scheduled jobs and workers. Back up the [complete site](operations.md#back-up-the-site), including private drafts, submissions, uploads and the database. Rehearse a restore on a separate copy.
2. Apply the framework's v0.3.0 and v0.4.0 upgrade steps to the host. At minimum, add the `auth.Authenticatable` methods to your user type and replace any `419` check with the `X-CSRF-Error` header. Remove `down` and `up` from deploy scripts, because maintenance mode is gone.
3. From the application module, select the candidate using Go 1.27.5 or a later patched 1.27 release. Verify the resolved module has no local replacement. Skriveri requires Go 1.27.1 or later, and Go 1.27.0 refuses to build it; the application's own `go` directive must be 1.27.1 too, which `go get` raises when it needs to.

```sh
export GOWORK=off
go get github.com/caskstack/skriveri@v1.0.0-rc.4 go.laravel.com@v0.4.0
go mod tidy
go mod verify
go list -m github.com/caskstack/skriveri go.laravel.com
go test -race ./...
go build -o site .
```

4. For database storage, run `./site migrate --force` on the staged copy. The migration `2026_12_17_000000_add_dispatched_to_skriveri_submissions_table` adds the `dispatched` column. Upgrade all writers and queue workers together.
5. For an existing starter, port [`models/user.go`](../starter/models/user.go) and the starter's `go.mod`. Updating the Go module alone leaves copied starter code unchanged.
6. Update any script or host page that calls the panel's `PUT` endpoints for menus, page trees or terms to send the page's `live_version` as `version`. Without it the save is a `version_conflict`.
7. Review editor permissions on collections with a page tree. An editor who moves published pages under drafts now needs publish permission.
8. Find NUL bytes (U+0000) in stored content and remove them. The upgrade does not change stored values, so one that is already there stays until it is edited. Saving an entry, global set or term that holds one is refused with `nul_character` until every such value is removed, and a submission already stored is not saved again, so it keeps its NUL.
   - **Flat files, and the content directory on either driver** (`SKRIVERI_CONTENT_PATH`). A raw NUL byte: `find content -type f -exec perl -0777 -ne 'print "$ARGV\n" if /\0/' {} \;`. The escape Skriveri writes for one in a double-quoted YAML value, `\0`: `grep -rl -- '\\0' content`. The second also matches a literal backslash before a zero, so check each match. With the database driver the content directory holds only the collection, blueprint, form and global set definitions, so the values are searched in the tables below.
   - **Database storage** (SQLite). The JSON columns hold a NUL as the six characters `\u0000`, so run `select id from skriveri_entries where data like '%\u0000%';`, and the same query on the `data` column of `skriveri_globals`, `skriveri_terms` and `skriveri_submissions`. A term's title is a text column: `select taxonomy, slug from skriveri_terms where instr(cast(title as blob), x'00') > 0;`. The `like` also matches a literal backslash before `u0000`, so check each row. PostgreSQL cannot store one, so it has none. These queries are for SQLite; check MySQL and MariaDB with a row you know before you rely on them.
   - **Submissions** in the files under `SKRIVERI_SUBMISSIONS_PATH` are searched the same way as the content files. Delete a submission that holds one with `./site skriveri:submission:delete <form> <id>`, after keeping what you need.
   - **Revisions** keep the values they recorded. The upgrade does not change them and no save refuses them.
   - Remove the character from each value found, in the panel or with `update_entry`, `update_global` or `save_term`. A save is refused until no NUL is left in that entry, global set or term.
9. Run `./site skriveri:doctor --json` and resolve reported problems. Restart with the new binary and repeat the checks below. To roll back, stop all writers, restore the matching binary, files and database backup, and reconcile later edits before resuming.

Third-party code should review the [additive Go changes](../scripts/compat-go/README.md) and the [client differences](../scripts/compat-wire/README.md):

- A custom `mcp.FormService` must add `RedeliverSubmissionJSON`.
- A custom submission store must honor `storage.SubmissionQuery.Unfinalized`. One that ignores it lists every submission where only those not finalized were asked for, so the doctor reports finalized ones and the prune keeps their files.
- A custom submission store must save and return `Submission.Dispatched`, or a redelivery sends every connection again.
- A custom `storage.RevisionRepository` needs no change, but its `Count` must agree with its `List`. `storage.CopyRevisions` pages until the count is reached, so a `Count` below what `List` returns ends a copy early.
- `flatfile.WithoutBackfill` and `content.StableID` are additive. A host that opens a flat-file store read-only passes the first; nothing needs to change.
- A custom `TaxonomyService` needs no change. Implement the optional `mcp.TermReader` to offer `get_term`.
- A custom submission store must honor `storage.SubmissionQuery.BeforeID`, or an export reads its first page again.
- `Config` adds `FormsWebhookSecret`, `FormEmailViews`, `FormEmailMailers`, `FormEmailSenders` and `FormEmailFixedRecipients`, all off when empty. `ExportOptions` adds `IncludeRemoved`.
- `CMS.EntryURLs`, `CMS.BreadcrumbTrails`, `CMS.DeleteAssetReporting`, `RestoreConflictError.ErrorDetails` and `content.EntryQuery.CheckBlueprint` are additive.
- A script that renames or deletes terms through the service layer now needs entry rights for the entries it rewrites.
- A custom `RevisionService` or `AssetService` needs no change. Implement the optional `mcp.DeletedEntryReader`, `mcp.AssetReferenceReader` and `mcp.AssetFolderService` to offer `list_deleted_entries`, `list_asset_references` and the two folder tools.

## Verify the fixes

| Check | Expected result |
| --- | --- |
| Sign in to the panel, then send a panel request with a stale CSRF token | `403` with `X-CSRF-Error: token-mismatch`. The panel asks the editor to reload. Existing sessions stay signed in after the upgrade. |
| As an editor without publish permission, move a published page under a draft | The move is refused with `forbidden`. A reorder that hides nothing succeeds. |
| On a staged copy, make the queue refuse jobs, such as a `database` queue without its jobs table. Submit a form with a connection and run `./site skriveri:doctor --json` after 15 minutes | The submission is listed with its redeliver command. Restore the queue and run that command. The submission is finalized and each connection is sent once. |
| Call `save_navigation` with an old `if_version` after editing the menu in the panel | `version_conflict`, and the panel's change remains. |
| Open a menu in two tabs, save in one, then save in the other | `version_conflict`. The second tab keeps its edits and offers **Review newer changes**. |
| On a flat-file site with many submissions, open a form's submission list filtered by status twice | The second load parses no unchanged file. |
| Run `./site skriveri:asset:references <path> --json` and `./site skriveri:entries:deleted <collection> --json` | Each prints JSON. |
| Edit an entry, then press Back | The panel asks before leaving. |
| Save a term whose title contains a NUL byte | Refused with `nul_character` on the title. Nothing is saved. |
| Start `./site skriveri:mcp --read-only` on a flat-file site with an entry file that lacks an `id`, then compare the file | The file is unchanged after the server loads it. |

## Before stable

Restart pilot observation on this build because the fixes change form delivery, page tree permissions and the host framework. Record the exact module, commit and driver. Collect three first-time editor observations, a manual screen-reader walkthrough and two consenting site pilots, one per storage path. Repeat the affected journeys, including recovery and handoff. The [evidence checklist](rc1.md#record-the-decision) and [roadmap](plans/roadmap.md#run-the-release-candidate) describe the remaining sign-off. Keep pilot data private and share only redacted results.
