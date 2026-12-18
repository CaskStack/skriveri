---
title: Protect concurrent edits and review public fields
description: Upgrade from v0.12.0, reconcile competing edits and check exactly which fields a feed publishes.
type: how-to
audience: developer
since: "0.13.0"
---

# Protect concurrent edits and review public fields

## Upgrade from v0.12.0

Back up content, configuration and the current binary. Save representative list and detail responses from each public feed. In staging, update the module and rebuild your application.

```bash
go get github.com/caskstack/skriveri@v0.13.0
go test ./...
```

No storage migration or reindex is required. Before deploying, complete both checks below.

1. **Review feeds.** A compound field alone now selects no children. Follow the [Content API migration](content-api.md#upgrade-from-v0120) to compare existing and proposed selectors with `cms.ContentExposure`. Use paths like `seo.title`, `cast.name` and `blocks.text.body`. Review added, removed and unmatched paths, then compare anonymous list and detail responses. Adding a sibling to a blueprint should leave both responses unchanged.
2. **Update writers together.** Stop old writers, including background workers. Deploy the rebuilt application with the updated panel and clients. Preserve unsaved text before refreshing old tabs. Refresh MCP tool schemas and update scripts before resuming writes. Old clients missing a required version cannot save.

For rollback, pause writes and disable affected feeds before restoring the previous binary and configuration. Older selectors can expose newly added children. Audit the old output before reopening routes. Keep current content unless recovery requires a [tested backup](operations.md).

## Review a competing save

Open the same entry in two sessions. Change the title in one and save. Edit another field in the second session and save. Review the current and proposed values. Choose which value to keep for each overlapping change. Lists are reviewed as a whole, including redirect rules. Apply the changes to the form, check the combined result and save again. Applying alone leaves live content untouched. Repeat the review if someone else saves meanwhile.

Custom [panel clients](control-panel-contract.md) send `live_version` from the edit page as `version` on live entry and global PUTs. Handle HTTP 409 `version_conflict` by retaining the proposed edit and reading the current record. A stale scheduled working copy stays available for review. Resolve it against live content before publishing again.

## Reproduce a conflict from the console

Use a disposable site with a writable About page and jq. Run the commands with a built application so the shell sees its exit status.

```bash
go build -o app .
./app skriveri:entry pages about --json > before.json
version=$(jq -er .version before.json)
./app skriveri:entry:patch pages about --if-version "$version" --json \
  --op '{"op":"set","path":"title","value":"Our story"}'
proposal='{"op":"set","path":"title","value":"About our team"}'
./app skriveri:entry:patch pages about --if-version "$version" --json --op "$proposal"
```

The second write exits 1 with `version_conflict`. Read the page again and compare it with `before.json` and `$proposal`. Reconcile the title before submitting a new operation with the new version. Blindly retrying can overwrite the winning edit.

`skriveri:global:set` and `skriveri:global:patch` take the same flag using `.version` from `skriveri:global HANDLE --json`. Omitting the flag exits 2 unless you explicitly choose `--force` instead. That starts from the latest values and still checks for changes during the operation. Timestamp and patch tests are optional extra checks.

For [MCP](agents.md), pass `entry.version` from `get_entry` or `global.version` from `get_global` as `if_version` on updates and patches. Missing versions return `invalid_arguments`. Handle `version_conflict` as above. MCP has no force option. The other write tools, such as `delete_entry`, `restore_revision`, `save_term`, `save_navigation`, `move_page`, `save_form` and `set_asset_metadata`, take an optional `if_version` from the matching read; see [version preconditions](agents.md#version-preconditions).

## Protect Go writes

Capture the opaque version when reading, before changing the object. For example, given a loaded entry with a data map, use the following in your save handler.

```go
version := skriveri.EntryVersion(entry)
entry.Data["title"] = "Our story"
saved, err := cms.SaveEntry(skriveri.WithExpectedVersion(ctx, version), entry)
if errors.Is(err, skriveri.ErrVersionConflict) {
    // Retain the proposal and fetch the current entry for review.
    return nil, err
}
return saved, err
```

Use `skriveri.GlobalVersion(g)` for a global's own stored values in the active site. `DeleteEntry`, `RestoreRevision`, `SaveTerm`, `RenameTerm` and `DeleteTerm` honor the same context, with `TermSummary.Version` or `storage.TermVersion` for a term; `SaveNavigation`, `SavePageTree`, `MovePage`, `SaveForm` and `SetAssetMetadata` check it under their in-process lock against `storage.NavigationVersion`, `storage.PageTreeVersion` (of the tree `PageTree` returns), `storage.FormVersion` and `skriveri.AssetVersion`. Inherited values are outside that snapshot. Direct `SaveEntry` and `SaveGlobal` calls without an expected version allow unconditional replacement. Reserve those calls for intentional replacement under exclusive control. Patches and global updates protect their internal read and write interval. Supply the original version to cover earlier client edits too. A live edit token does not guard every operation, including revision restore and ordinary client deletes.

Both built-in stores compare versions at the write boundary. Flat files require one writer process. External file changes and multiple processes bypass its lock. A versioned flat-file write still reads the file first, so a change another process made since the store last read it is a conflict, not overwritten; a change in the moment between that read and the write is not detected. Database writes use transactions; on PostgreSQL, MySQL, and MariaDB the read that checks the version locks the row, and a save waiting for another transaction's lock gives up when its context ends. Custom repositories must implement `storage.VersionedWrites` and check `storage.ExpectedVersion` with `storage.CheckVersion` inside the write lock or transaction on saves and entry or term deletes. Unsupported repositories return `ErrVersioningUnavailable` on protected writes.

## Review interrupted reference changes

From RC.2, taxonomy renames and removals and asset moves check each affected entry, global or term at the point of writing. A competing save stops the rewrite with a version conflict. Earlier records may already have changed. Review the affected records and references before resuming. For a partially completed rename, compare the source and destination data first. A merge keeps the destination, so copy any changes you want to keep there before resuming. For an interrupted asset move, verify both paths and references if rollback reports a failure.

Custom term repositories must support versioned writes for these operations. Use `storage.TermVersion` on the result of `Find` before editing. For a new term, `storage.TermVersion(nil)` permits creation only if the destination is absent. Use the primary key or equivalent synchronization to protect that condition.
