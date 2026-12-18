---
title: Evaluate Skriveri 1.0.0-rc.3
description: Upgrade an RC.2 installation to Laravel Go v0.4.0 and verify the delivery, write and panel fixes.
type: how-to
audience: developer
since: "1.0.0-rc.3"
---

# Evaluate Skriveri 1.0.0-rc.3

Use an isolated site for evaluation. The [GitHub prerelease](https://github.com/CaskStack/skriveri/releases/tag/v1.0.0-rc.3) records the commit and test runs. The feature freeze continues. See the [compatibility matrix](compatibility.md) for supported versions and the [RC.2 guide](rc2.md) for earlier upgrades.

RC.3 moves the host to Laravel Go v0.4.0, lets a failed form delivery be sent again, adds an optional version check to the remaining MCP write tools and fixes several panel journeys.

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

### New console commands

- `skriveri:entry:create {collection}` creates an entry from `--data` JSON, as a draft unless `--status` is given.
- `skriveri:entry:update` takes an ID or a collection and slug. It requires `--if-version` from `skriveri:entry --json`, or `--force`.
- `skriveri:entry:delete` takes an ID or a collection and slug.
- `skriveri:submission:redeliver {form} {id}` sends a failed delivery again.

All take `--json`. See [agents](agents.md#creating-updating-and-deleting-entries-on-the-console).

### Control panel

- Back and Forward in the browser now ask before leaving an entry, global, term, form or form builder page with unsaved edits.
- A working-copy save that conflicts no longer drops the form. When the copy itself changed, the editor compares the form with the newer copy and saves again. When the live entry changed under the copy, the form keeps its values, Save is disabled and the discard option appears.
- In the visual editor, Enter in a non-empty heading or quote splits it instead of turning it into a paragraph. Text such as `**Note:**text`, which the site shows literally, opens in the source editor instead of showing as bold.
- Subtle text and strong borders meet WCAG AA contrast in light and dark mode.
- The menu editor searches a collection's entries instead of loading every entry with the page.

### Other fixes

- Public listings of a collection with scheduled entries are paged in the store when it has at most 200 scheduled entries, instead of reading the whole collection.
- Image variants no longer share one lock. Cached variants never wait, and only cold transforms are limited.
- Deleting a form takes the same lock as saving one, so a versioned save cannot undo a delete.

### Continuous integration

The test workflow also runs when a version tag is pushed. The root package's tests run on PostgreSQL, MySQL and MariaDB as well as SQLite. The form browser test runs in CI and fails, instead of skipping, when Playwright is missing.

## Upgrade from RC.2

1. Pause writes, scheduled jobs and workers. Back up the [complete site](operations.md#back-up-the-site), including private drafts, submissions, uploads and the database. Rehearse a restore on a separate copy.
2. Apply the framework's v0.3.0 and v0.4.0 upgrade steps to the host. At minimum, add the `auth.Authenticatable` methods to your user type and replace any `419` check with the `X-CSRF-Error` header. Remove `down` and `up` from deploy scripts, because maintenance mode is gone.
3. From the application module, select the candidate using Go 1.27.5 or a later patched 1.27 release. Verify the resolved module has no local replacement.

```sh
export GOWORK=off
go get github.com/caskstack/skriveri@v1.0.0-rc.3 go.laravel.com@v0.4.0
go mod tidy
go mod verify
go list -m github.com/caskstack/skriveri go.laravel.com
go test -race ./...
go build -o site .
```

4. For database storage, run `./site migrate --force` on the staged copy. The migration `2026_12_17_000000_add_dispatched_to_skriveri_submissions_table` adds the `dispatched` column. Upgrade all writers and queue workers together.
5. For an existing starter, port [`models/user.go`](../starter/models/user.go) and the starter's `go.mod`. Updating the Go module alone leaves copied starter code unchanged.
6. Review editor permissions on collections with a page tree. An editor who moves published pages under drafts now needs publish permission.
7. Run `./site skriveri:doctor --json` and resolve reported problems. Restart with the new binary and repeat the checks below. To roll back, stop all writers, restore the matching binary, files and database backup, and reconcile later edits before resuming.

Third-party code should review the [additive Go changes](../scripts/compat-go/README.md) and the [client differences](../scripts/compat-wire/README.md):

- A custom `mcp.FormService` must add `RedeliverSubmissionJSON`.
- A custom submission store must honor `storage.SubmissionQuery.Unfinalized`. One that ignores it lists every submission where only those not finalized were asked for, so the doctor reports finalized ones and the prune keeps their files.
- A custom submission store must save and return `Submission.Dispatched`, or a redelivery sends every connection again.
- A custom `TaxonomyService` needs no change. Implement the optional `mcp.TermReader` to offer `get_term`.

## Verify the fixes

| Check | Expected result |
| --- | --- |
| Sign in to the panel, then send a panel request with a stale CSRF token | `403` with `X-CSRF-Error: token-mismatch`. The panel asks the editor to reload. Existing sessions stay signed in after the upgrade. |
| As an editor without publish permission, move a published page under a draft | The move is refused with `forbidden`. A reorder that hides nothing succeeds. |
| On a staged copy, make the queue refuse jobs, such as a `database` queue without its jobs table. Submit a form with a connection and run `./site skriveri:doctor --json` after 15 minutes | The submission is listed with its redeliver command. Restore the queue and run that command. The submission is finalized and each connection is sent once. |
| Call `save_navigation` with an old `if_version` after editing the menu in the panel | `version_conflict`, and the panel's change remains. |
| Edit an entry, then press Back | The panel asks before leaving. |

## Before stable

Restart pilot observation on this build because the fixes change form delivery, page tree permissions and the host framework. Record the exact module, commit and driver. Collect three first-time editor observations, a manual screen-reader walkthrough and two consenting site pilots, one per storage path. Repeat the affected journeys, including recovery and handoff. The [evidence checklist](rc1.md#record-the-decision) and [roadmap](plans/roadmap.md#run-the-release-candidate) describe the remaining sign-off. Keep pilot data private and share only redacted results.
